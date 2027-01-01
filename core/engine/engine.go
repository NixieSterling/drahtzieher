// Package engine accepts the packets of all apps and turns them into
// individual connections, which it then forwards.
//
// The phone's kernel writes raw IP packets to the VPN device. A userspace
// network stack (gVisor) plays the remote side of every connection, so the
// engine sees ordinary byte streams and datagrams instead of packets.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NixieSterling/drahtzieher/core/blocklist"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const (
	nicID = 1
	// Connection attempts that may wait for the remote side at the same time.
	maxPendingTCP = 2048
	// Packets queued on their way to the phone.
	queueSize = 1024
	// How long a query waits for the first DNS servers.
	resolverWait = 2 * time.Second
	// How long a query waits for the first filter. Apps give up after 5 seconds.
	filterWait = 4 * time.Second
)

// Dialer opens the outgoing side of a connection.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Config describes the VPN device and where its traffic goes.
type Config struct {
	// Device exchanges one IP packet per Read and Write. The engine closes it.
	Device io.ReadWriteCloser
	MTU    int
	// Dialer opens all connections if Decide is nil.
	Dialer Dialer
	// VirtualDNS is the DNS server the phone sees. The engine forwards
	// queries to the resolver set with SetResolver.
	VirtualDNS netip.Addr
	// AwaitFilter makes queries wait a moment for the first call of SetFilter,
	// because loading large lists takes longer than starting.
	AwaitFilter bool
	// Owner returns the UID of the app that opened a TCP or UDP connection from
	// local to remote, or UnknownOwner. It may be nil and may be slow.
	Owner func(protocol string, local, remote netip.AddrPort) int
	// Decide picks the way for a connection of the app owner to remote. The name
	// is for display. Call Reconsider when it starts to decide differently.
	Decide func(owner int, remote netip.Addr) (way Dialer, name string)
}

// Resolver names the DNS servers that answer queries, and the way to them.
type Resolver struct {
	Servers []netip.Addr
	Dialer  Dialer
	// Zones have their own servers. The longest matching domain wins, and the
	// first one if there are several.
	Zones []Zone
}

// Zone names the DNS servers for a domain and everything below it.
type Zone struct {
	Domain  string
	Servers []netip.Addr
	Dialer  Dialer
}

// zone returns the zone name belongs to, or nil.
func (r *Resolver) zone(name string) *Zone {
	var best *Zone
	for i, z := range r.Zones {
		inside := name == z.Domain || strings.HasSuffix(name, "."+z.Domain)
		if inside && (best == nil || len(z.Domain) > len(best.Domain)) {
			best = &r.Zones[i]
		}
	}
	return best
}

// Stats counts connections and payload bytes since the engine started.
type Stats struct {
	Active, Total  int64
	Sent, Received int64
}

// DNSStats counts the queries sent to VirtualDNS.
type DNSStats struct {
	Answered, Failed, Blocked int64
	// LastError is the reason of the most recent failure.
	LastError error
}

// Engine forwards traffic until it is closed.
type Engine struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc
	stack  *stack.Stack
	link   *channel.Endpoint
	loops  sync.WaitGroup
	dns    atomic.Pointer[Resolver]
	tap    atomic.Pointer[func([]byte)]
	filter atomic.Pointer[blocklist.Filter]
	// filtered is closed once it is known what to filter.
	filtered     chan struct{}
	filteredOnce sync.Once
	log          *connectionLog

	active, total  atomic.Int64
	sent, received atomic.Int64

	dnsAnswered, dnsFailed, dnsBlocked atomic.Int64
	dnsError                           atomic.Pointer[error]
	hideIPv4, hideIPv6                 atomic.Bool
}

// New starts forwarding. The engine owns cfg.Device, even if New fails.
func New(cfg Config) (*Engine, error) {
	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	e := &Engine{cfg: cfg, stack: s, link: channel.New(queueSize, uint32(cfg.MTU), ""), log: newConnectionLog(), filtered: make(chan struct{})}
	if !cfg.AwaitFilter {
		e.SetFilter(nil)
	}
	e.ctx, e.cancel = context.WithCancel(context.Background())
	if err := e.configureStack(); err != nil {
		e.cancel()
		s.Close()
		cfg.Device.Close()
		return nil, err
	}

	e.loops.Add(2)
	go e.readDevice()
	go e.writeDevice()
	return e, nil
}

func (e *Engine) configureStack() error {
	sack := tcpip.TCPSACKEnabled(true)
	if err := e.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sack); err != nil {
		return fmt.Errorf("enable TCP SACK: %v", err)
	}
	// With RACK, gVisor sometimes takes minutes to recover from a burst of lost
	// packets. Without it, SACK alone does the job.
	recovery := tcpip.TCPRecovery(0)
	if err := e.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil {
		return fmt.Errorf("disable TCP RACK: %v", err)
	}
	moderate := tcpip.TCPModerateReceiveBufferOption(true)
	if err := e.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &moderate); err != nil {
		return fmt.Errorf("enable TCP receive buffer tuning: %v", err)
	}

	e.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, tcp.NewForwarder(e.stack, 0, maxPendingTCP, e.handleTCP).HandlePacket)
	e.stack.SetTransportProtocolHandler(udp.ProtocolNumber, udp.NewForwarder(e.stack, e.handleUDP).HandlePacket)

	if err := e.stack.CreateNIC(nicID, e.link); err != nil {
		return fmt.Errorf("create network interface: %v", err)
	}
	// Accept packets for any destination and answer in its name.
	if err := e.stack.SetPromiscuousMode(nicID, true); err != nil {
		return fmt.Errorf("enable promiscuous mode: %v", err)
	}
	if err := e.stack.SetSpoofing(nicID, true); err != nil {
		return fmt.Errorf("enable spoofing: %v", err)
	}
	e.stack.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: nicID},
		{Destination: header.IPv6EmptySubnet, NIC: nicID},
	})
	return nil
}

// SetResolver replaces the servers that answer queries sent to VirtualDNS.
func (e *Engine) SetResolver(r Resolver) {
	e.dns.Store(&r)
}

// SetFilter replaces the filter for names. Without one, all are allowed.
func (e *Engine) SetFilter(f *blocklist.Filter) {
	e.filter.Store(f)
	e.filteredOnce.Do(func() { close(e.filtered) })
}

// currentFilter returns the filter, or nil. It waits a moment for the first one.
func (e *Engine) currentFilter() *blocklist.Filter {
	select {
	case <-e.filtered:
	case <-e.ctx.Done():
	case <-time.After(filterWait):
	}
	return e.filter.Load()
}

// resolverFor returns the resolver for a name.
func (e *Engine) resolverFor(name string) Resolver {
	if r := e.dns.Load(); r != nil && name != "" {
		if z := r.zone(name); z != nil {
			return Resolver{Servers: z.Servers, Dialer: z.Dialer}
		}
	}
	return e.resolver()
}

// resolver waits a moment if there are no servers. Apps send queries as soon as
// the VPN starts, but Android reports the servers of the network a bit later.
func (e *Engine) resolver() Resolver {
	for deadline := time.Now().Add(resolverWait); ; {
		if r := e.dns.Load(); r != nil && len(r.Servers) > 0 {
			return *r
		}
		if time.Now().After(deadline) || e.ctx.Err() != nil {
			return Resolver{}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// SetTap calls tap with every packet to and from the phone, or stops doing so if
// tap is nil. It may be called at any time. The packet is only valid during the call.
func (e *Engine) SetTap(tap func(packet []byte)) {
	if tap == nil {
		e.tap.Store(nil)
		return
	}
	e.tap.Store(&tap)
}

func (e *Engine) tapped(packet []byte) {
	if tap := e.tap.Load(); tap != nil {
		(*tap)(packet)
	}
}

// Stats returns the current counters.
func (e *Engine) Stats() Stats {
	return Stats{
		Active:   e.active.Load(),
		Total:    e.total.Load(),
		Sent:     e.sent.Load(),
		Received: e.received.Load(),
	}
}

// Connections returns up to limit recent connections, newest first.
func (e *Engine) Connections(limit int) []Connection {
	return e.log.latest(limit)
}

// HideAddresses makes DNS answers claim that names have no IPv4 or no IPv6
// address, so apps do not even try to use a blocked protocol.
func (e *Engine) HideAddresses(ipv4, ipv6 bool) {
	e.hideIPv4.Store(ipv4)
	e.hideIPv6.Store(ipv6)
}

// Reconsider ends all connections that would take another way by now. Apps
// usually connect again right away, and then the new way applies.
func (e *Engine) Reconsider() {
	for _, entry := range e.log.open() {
		e.endIfRerouted(entry)
	}
}

func (e *Engine) endIfRerouted(entry *entry) {
	c, hangUp := entry.snapshot()
	if hangUp == nil || c.Remote.Addr() == e.cfg.VirtualDNS {
		return
	}
	if _, name := e.decide(c.Owner, c.Remote.Addr()); name != c.Route {
		hangUp()
	}
}

func (e *Engine) decide(owner int, remote netip.Addr) (Dialer, string) {
	if e.cfg.Decide == nil {
		return e.cfg.Dialer, ""
	}
	return e.cfg.Decide(owner, remote)
}

// DNSStats returns the current DNS counters.
func (e *Engine) DNSStats() DNSStats {
	s := DNSStats{Answered: e.dnsAnswered.Load(), Failed: e.dnsFailed.Load(), Blocked: e.dnsBlocked.Load()}
	if err := e.dnsError.Load(); err != nil {
		s.LastError = *err
	}
	return s
}

// Done is closed when the engine stops, including when the device fails.
func (e *Engine) Done() <-chan struct{} {
	return e.ctx.Done()
}

// Close stops forwarding and closes the device and all connections.
func (e *Engine) Close() {
	e.cancel()
	e.cfg.Device.Close()
	e.loops.Wait()
	e.stack.Close()
	e.link.Close()
}

// readDevice passes packets from the phone to the network stack.
func (e *Engine) readDevice() {
	defer e.loops.Done()
	defer e.cancel()
	buf := make([]byte, 65535)
	for {
		n, err := e.cfg.Device.Read(buf)
		if err != nil {
			return
		}
		packet := buf[:n]
		e.tapped(packet)
		protocol, ok := classify(packet)
		if !ok {
			continue
		}
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		e.link.InjectInbound(protocol, pkt)
		pkt.DecRef()
	}
}

// writeDevice passes packets from the network stack to the phone.
func (e *Engine) writeDevice() {
	defer e.loops.Done()
	for {
		pkt := e.link.ReadContext(e.ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		e.tapped(view.AsSlice())
		_, err := e.cfg.Device.Write(view.AsSlice())
		view.Release()
		pkt.DecRef()
		if errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) {
			return
		}
	}
}

// classify returns the IP version of a packet, or false if it must be dropped.
//
// Only TCP and UDP are forwarded. ICMP in particular must not reach the network
// stack, because it would answer pings itself and make every host look alive.
func classify(packet []byte) (tcpip.NetworkProtocolNumber, bool) {
	switch header.IPVersion(packet) {
	case header.IPv4Version:
		if len(packet) < header.IPv4MinimumSize {
			return 0, false
		}
		return header.IPv4ProtocolNumber, header.IPv4(packet).TransportProtocol() != header.ICMPv4ProtocolNumber
	case header.IPv6Version:
		if len(packet) < header.IPv6MinimumSize {
			return 0, false
		}
		return header.IPv6ProtocolNumber, header.IPv6(packet).TransportProtocol() != header.ICMPv6ProtocolNumber
	}
	return 0, false
}
