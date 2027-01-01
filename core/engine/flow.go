package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	dnsPort = 53
	// How long to wait for a DNS server before trying the next one.
	dnsTimeout = 3 * time.Second
	// UDP has no end of connection, so silence ends it.
	udpIdleTimeout = 2 * time.Minute
	// Limit for connections where one side has already finished.
	halfClosedTimeout = 2 * time.Minute
)

var errNoDNS = errors.New("no DNS server available")

var buffers = sync.Pool{New: func() any { b := make([]byte, 64*1024); return &b }}

// destination is where the app wants to go. gVisor plays the remote side, so
// from its point of view that is the local address.
func destination(id stack.TransportEndpointID) netip.AddrPort {
	addr, _ := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	return netip.AddrPortFrom(addr.Unmap(), id.LocalPort)
}

// source is the app's side of a connection.
func source(id stack.TransportEndpointID) netip.AddrPort {
	addr, _ := netip.AddrFromSlice(id.RemoteAddress.AsSlice())
	return netip.AddrPortFrom(addr.Unmap(), id.RemotePort)
}

// record adds a connection to the log and finds out in the background which app
// it belongs to. That has to start while the connection exists. The protocol is
// for display, and the transport is TCP or UDP.
func (e *Engine) record(protocol, transport string, id stack.TransportEndpointID) *entry {
	src, dst := source(id), destination(id)
	entry := e.log.add(protocol, dst)
	if e.cfg.Owner == nil {
		close(entry.owned)
		return entry
	}
	go func() {
		defer close(entry.owned)
		entry.setOwner(e.cfg.Owner(transport, src, dst))
	}()
	return entry
}

// dial opens the remote side the way the rules say.
func (e *Engine) dial(entry *entry, network string, dst netip.AddrPort) (net.Conn, error) {
	entry.awaitOwner()
	c, _ := entry.snapshot()
	way, name := e.decide(c.Owner, dst.Addr())
	entry.setRoute(name)
	return way.DialContext(e.ctx, network, dst.String())
}

func (e *Engine) handleTCP(r *tcp.ForwarderRequest) {
	dst := destination(r.ID())
	if dst == netip.AddrPortFrom(e.cfg.VirtualDNS, dnsPort) {
		e.acceptTCPDNS(r)
		return
	}
	entry := e.record("TCP", "TCP", r.ID())

	// Connect outside first. If that fails, the app gets an honest refusal
	// instead of a connection that breaks right away.
	remote, err := e.dialTCP(entry, dst)
	if err != nil {
		entry.failed(err)
		r.Complete(true)
		return
	}
	var wq waiter.Queue
	ep, tcpErr := r.CreateEndpoint(&wq)
	if tcpErr != nil {
		entry.failed(errors.New(tcpErr.String()))
		r.Complete(true)
		remote.Close()
		return
	}
	r.Complete(false)
	ep.SocketOptions().SetKeepAlive(true)

	e.relay(entry, gonet.NewTCPConn(&wq, ep), remote, 0)
}

func (e *Engine) dialTCP(entry *entry, dst netip.AddrPort) (net.Conn, error) {
	if dst.Addr() != e.cfg.VirtualDNS {
		return e.dial(entry, "tcp", dst)
	}
	entry.awaitOwner()
	return nil, errors.New("the virtual DNS server only offers DNS")
}

func (e *Engine) acceptTCPDNS(r *tcp.ForwarderRequest) {
	id := r.ID() // gone after Complete
	var wq waiter.Queue
	ep, err := r.CreateEndpoint(&wq)
	r.Complete(err != nil)
	if err == nil {
		go e.serveDNS(gonet.NewTCPConn(&wq, ep), "tcp", id)
	}
}

// handleUDP runs on the packet loop, so everything slow moves to a goroutine.
func (e *Engine) handleUDP(r *udp.ForwarderRequest) {
	dst := destination(r.ID())
	isDNS := dst.Addr() == e.cfg.VirtualDNS
	if dst.Addr().IsMulticast() || dst.Addr() == netip.AddrFrom4([4]byte{255, 255, 255, 255}) || isDNS && dst.Port() != dnsPort {
		return
	}
	var wq waiter.Queue
	ep, err := r.CreateEndpoint(&wq)
	if err != nil {
		return
	}
	local := gonet.NewUDPConn(&wq, ep)
	if isDNS {
		go e.serveDNS(local, "udp", r.ID())
		return
	}
	entry := e.record("UDP", "UDP", r.ID())
	go func() {
		remote, err := e.dial(entry, "udp", dst)
		if err != nil {
			entry.failed(err)
			local.Close()
			return
		}
		e.relay(entry, local, remote, udpIdleTimeout)
	}()
}

// serveDNS answers the queries of one app socket.
func (e *Engine) serveDNS(local net.Conn, network string, id stack.TransportEndpointID) {
	defer e.track()()
	defer context.AfterFunc(e.ctx, func() { local.Close() })()
	defer local.Close()

	var writing sync.Mutex
	buf := make([]byte, 64*1024)
	for {
		local.SetReadDeadline(time.Now().Add(4 * dnsTimeout))
		n, err := readDNS(local, network, buf)
		if err != nil {
			return
		}
		query := append([]byte(nil), buf[:n]...)
		e.sent.Add(int64(n))
		entry := e.record("DNS", strings.ToUpper(network), id)
		entry.sent.Add(int64(n))
		go func() {
			if answer := e.answerDNS(entry, network, query); answer != nil {
				writing.Lock()
				defer writing.Unlock()
				writeDNS(local, network, answer)
			}
		}()
	}
}

// answerDNS answers a query and writes down the result. It returns nil if that fails.
func (e *Engine) answerDNS(entry *entry, network string, query []byte) []byte {
	name := queryName(query)
	entry.setDomain(name)
	answer, list, err := e.filterDNS(name, network, query)
	if err != nil {
		e.dnsFailed.Add(1)
		e.dnsError.Store(&err)
		entry.failed(err)
		return nil
	}
	e.received.Add(int64(len(answer)))
	entry.received.Add(int64(len(answer)))
	if list != "" {
		e.dnsBlocked.Add(1)
		entry.blocked(list)
		return answer
	}
	e.dnsAnswered.Add(1)
	entry.ended()
	if name != "" {
		e.log.learnNames(name, answerAddrs(answer))
	}
	return answer
}

// filterDNS answers a query, unless the filter blocks the name. In that case it
// returns the responsible list, and the answer says that the name does not exist.
func (e *Engine) filterDNS(name, network string, query []byte) (answer []byte, list string, err error) {
	filter := e.currentFilter()
	if filter == nil || name == "" {
		answer, err = e.exchangeDNS(name, network, query)
		return answer, "", err
	}
	if list = filter.Match(name); list == "" {
		answer, err = e.exchangeDNS(name, network, query)
		if err != nil || filter.Allows(name) {
			return answer, "", err
		}
		// Trackers hide behind names of the website that only lead to theirs.
		for _, alias := range answerAliases(answer) {
			if list = filter.Match(alias); list != "" {
				break
			}
		}
	}
	if list != "" {
		if refusal := noSuchName(query); refusal != nil {
			return refusal, list, nil
		}
		return nil, "", errors.New("the filter cannot answer this query")
	}
	return answer, "", nil
}

func (e *Engine) exchangeDNS(name, network string, query []byte) ([]byte, error) {
	if answer := emptyAnswer(query, e.hideIPv4.Load(), e.hideIPv6.Load()); answer != nil {
		return answer, nil
	}
	err := errNoDNS
	resolver := e.resolverFor(name)
	for _, server := range resolver.Servers {
		var answer []byte
		if answer, err = e.askDNS(resolver.Dialer, network, server, query); err == nil {
			return answer, nil
		}
	}
	return nil, err
}

func (e *Engine) askDNS(dialer Dialer, network string, server netip.Addr, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(e.ctx, dnsTimeout)
	defer cancel()
	conn, err := dialer.DialContext(ctx, network, netip.AddrPortFrom(server, dnsPort).String())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	defer context.AfterFunc(e.ctx, func() { conn.Close() })()
	conn.SetDeadline(time.Now().Add(dnsTimeout))
	if err := writeDNS(conn, network, query); err != nil {
		return nil, err
	}
	answer := make([]byte, 64*1024)
	n, err := readDNS(conn, network, answer)
	return answer[:n], err
}

// readDNS reads a message into buf, which must have room for 64 KB. Over TCP,
// its length comes first.
func readDNS(c net.Conn, network string, buf []byte) (int, error) {
	if network == "udp" {
		return c.Read(buf)
	}
	if _, err := io.ReadFull(c, buf[:2]); err != nil {
		return 0, err
	}
	return io.ReadFull(c, buf[:binary.BigEndian.Uint16(buf)])
}

func writeDNS(c net.Conn, network string, message []byte) error {
	if network != "udp" {
		message = append(binary.BigEndian.AppendUint16(nil, uint16(len(message))), message...)
	}
	_, err := c.Write(message)
	return err
}

// track counts a connection as active until the returned function is called.
func (e *Engine) track() func() {
	e.total.Add(1)
	e.active.Add(1)
	return func() { e.active.Add(-1) }
}

// relay copies data both ways until both sides are done. With idle > 0 it also
// ends once neither side has sent anything for that long.
func (e *Engine) relay(entry *entry, local, remote net.Conn, idle time.Duration) {
	defer e.track()()
	closeBoth := func() { local.Close(); remote.Close() }
	defer closeBoth()
	entry.opened(closeBoth)
	defer entry.ended()
	// The rules may have changed while the connection was being opened.
	e.endIfRerouted(entry)
	defer context.AfterFunc(e.ctx, closeBoth)()

	r := &relayState{idle: idle}
	r.touch(local, remote)
	var wg sync.WaitGroup
	var sniff sniffer
	sniff.done = entry.info.Protocol != "TCP"
	wg.Go(func() {
		r.copy(remote, local, func(data []byte) {
			e.sent.Add(int64(len(data)))
			entry.sent.Add(int64(len(data)))
			if name := sniff.feed(data); name != "" {
				entry.setDomain(name)
			}
		})
	})
	wg.Go(func() {
		r.copy(local, remote, func(data []byte) {
			e.received.Add(int64(len(data)))
			entry.received.Add(int64(len(data)))
		})
	})
	wg.Wait()
}

type relayState struct {
	idle       time.Duration
	halfClosed atomic.Bool
}

// touch postpones the deadline of the given connections, if there is one.
func (r *relayState) touch(conns ...net.Conn) {
	timeout := r.idle
	if timeout == 0 && r.halfClosed.Load() {
		timeout = halfClosedTimeout
	}
	if timeout == 0 {
		return
	}
	for _, c := range conns {
		c.SetReadDeadline(time.Now().Add(timeout))
	}
}

func (r *relayState) copy(dst, src net.Conn, seen func(data []byte)) {
	buf := buffers.Get().(*[]byte)
	defer buffers.Put(buf)
	for {
		n, err := src.Read(*buf)
		if n > 0 {
			seen((*buf)[:n])
			if _, werr := dst.Write((*buf)[:n]); werr != nil {
				src.Close()
				dst.Close()
				return
			}
			r.touch(src, dst)
		}
		if err != nil {
			r.finish(dst, src, err)
			return
		}
	}
}

// finish passes a regular end of stream on and lets the other direction
// continue. Anything else ends the whole connection.
func (r *relayState) finish(dst, src net.Conn, err error) {
	half, ok := dst.(interface{ CloseWrite() error })
	if !ok || !errors.Is(err, io.EOF) {
		src.Close()
		dst.Close()
		return
	}
	r.halfClosed.Store(true)
	half.CloseWrite()
	r.touch(dst)
}
