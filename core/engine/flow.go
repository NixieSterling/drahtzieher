package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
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
// it belongs to. That has to start while the connection exists.
func (e *Engine) record(protocol string, id stack.TransportEndpointID) *entry {
	src, dst := source(id), destination(id)
	entry := e.log.add(protocol, dst)
	if e.cfg.Owner == nil {
		close(entry.owned)
		return entry
	}
	go func() {
		defer close(entry.owned)
		entry.setOwner(e.cfg.Owner(protocol, src, dst))
	}()
	return entry
}

// dial opens the remote side the way the rules say.
func (e *Engine) dial(entry *entry, network string, dst netip.AddrPort) (net.Conn, error) {
	entry.awaitOwner()
	c, _ := entry.snapshot()
	if e.usesDomains() {
		switch names := e.log.namesOf(dst.Addr()); {
		case network == "tcp" && namedPort(dst) && e.ambiguous(c, names):
			return nil, errNameNeeded
		case network == "udp" && dst.Port() == 443 && (len(names) == 0 || e.ambiguous(c, names)):
			return nil, errUseTCP
		}
	}
	way, name := e.decide(c.Owner, dst.Addr(), c.Domain)
	entry.setRoute(name)
	return way.DialContext(e.ctx, network, dst.String())
}

func (e *Engine) handleTCP(r *tcp.ForwarderRequest) {
	dst := destination(r.ID())
	entry := e.record("TCP", r.ID())

	// Connect outside first. If that fails, the app gets an honest refusal
	// instead of a connection that breaks right away.
	remote, err := e.dialTCP(entry, dst)
	if err != nil && err != errNameNeeded {
		entry.failed(err)
		r.Complete(true)
		return
	}
	var wq waiter.Queue
	ep, tcpErr := r.CreateEndpoint(&wq)
	if tcpErr != nil {
		entry.failed(errors.New(tcpErr.String()))
		r.Complete(true)
		if remote != nil {
			remote.Close()
		}
		return
	}
	r.Complete(false)
	ep.SocketOptions().SetKeepAlive(true)

	var local net.Conn = gonet.NewTCPConn(&wq, ep)
	if dst.Addr() != e.cfg.VirtualDNS && namedPort(dst) && e.usesDomains() {
		if local, remote, err = e.redialByName(entry, local, remote, dst); err != nil {
			if errors.Is(err, io.EOF) { // apps open spare connections and never use them
				entry.ended()
			} else {
				entry.failed(err)
			}
			return
		}
	}
	e.relay(entry, local, remote, 0)
}

func (e *Engine) dialTCP(entry *entry, dst netip.AddrPort) (net.Conn, error) {
	if dst.Addr() != e.cfg.VirtualDNS {
		return e.dial(entry, "tcp", dst)
	}
	entry.awaitOwner()
	if dst.Port() != dnsPort {
		return nil, errors.New("the virtual DNS server only offers DNS")
	}
	// The name is not known yet, so zones do not apply. Queries over TCP are rare.
	err := errNoDNS
	resolver := e.resolver()
	for _, server := range resolver.Servers {
		var conn net.Conn
		ctx, cancel := context.WithTimeout(e.ctx, dnsTimeout)
		conn, err = resolver.Dialer.DialContext(ctx, "tcp", netip.AddrPortFrom(server, dnsPort).String())
		cancel()
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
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
		go e.serveDNS(local, r.ID())
		return
	}
	entry := e.record("UDP", r.ID())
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
func (e *Engine) serveDNS(local net.Conn, id stack.TransportEndpointID) {
	defer e.track()()
	defer context.AfterFunc(e.ctx, func() { local.Close() })()
	defer local.Close()

	buf := make([]byte, 64*1024)
	for {
		local.SetReadDeadline(time.Now().Add(4 * dnsTimeout))
		n, err := local.Read(buf)
		if err != nil {
			return
		}
		query := append([]byte(nil), buf[:n]...)
		e.sent.Add(int64(n))
		entry := e.record("DNS", id)
		entry.sent.Add(int64(n))
		name := queryName(query)
		entry.setDomain(name)
		go func() {
			answer, err := e.exchangeDNS(name, query)
			if err != nil {
				e.dnsFailed.Add(1)
				e.dnsError.Store(&err)
				entry.failed(err)
				return
			}
			e.dnsAnswered.Add(1)
			e.received.Add(int64(len(answer)))
			entry.received.Add(int64(len(answer)))
			entry.ended()
			if name != "" {
				e.log.learnNames(name, answerAddrs(answer))
			}
			local.Write(answer)
		}()
	}
}

func (e *Engine) exchangeDNS(name string, query []byte) ([]byte, error) {
	if answer := emptyAnswer(query, e.hideIPv4.Load(), e.hideIPv6.Load()); answer != nil {
		return answer, nil
	}
	err := errNoDNS
	resolver := e.resolverFor(name)
	for _, server := range resolver.Servers {
		var answer []byte
		if answer, err = e.askDNS(resolver.Dialer, server, query); err == nil {
			return answer, nil
		}
	}
	return nil, err
}

func (e *Engine) askDNS(dialer Dialer, server netip.Addr, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(e.ctx, dnsTimeout)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "udp", netip.AddrPortFrom(server, dnsPort).String())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	defer context.AfterFunc(e.ctx, func() { conn.Close() })()
	conn.SetDeadline(time.Now().Add(dnsTimeout))
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	answer := make([]byte, 64*1024)
	n, err := conn.Read(answer)
	return answer[:n], err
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
