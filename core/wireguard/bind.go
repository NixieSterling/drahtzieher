package wireguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	// overhead is what WireGuard adds to each packet, together with the headers
	// for UDP and IPv6.
	overhead = 80
	// IPv6 does not work with smaller packets. If a tunnel inside a tunnel would
	// need them, the outer one splits packets instead.
	minMTU = 1280
	// The default is so small that fast downloads would lose packets.
	bindBufferSize = 1 << 20
)

// Outer is a tunnel that carries another one.
type Outer struct {
	Tunnel *Tunnel
	// DNS returns servers inside the tunnel that look up the inner server.
	DNS func() []netip.Addr
}

// mtuInside returns the packet size for a tunnel with the given wish.
func (o *Outer) mtuInside(wish int) int {
	return min(wish, max(o.Tunnel.net.mtu-overhead, minMTU))
}

// lookup finds the addresses of a server without revealing its name outside of
// the tunnel. Only those that the tunnel can reach are returned.
func (o *Outer) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	addr, err := netip.ParseAddr(host)
	addrs := []netip.Addr{addr}
	if err != nil {
		var attempt atomic.Uint32
		resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			servers := o.DNS()
			if len(servers) == 0 {
				return nil, errors.New("no DNS server inside the outer tunnel")
			}
			server := servers[int(attempt.Add(1)-1)%len(servers)]
			return o.Tunnel.DialContext(ctx, network, netip.AddrPortFrom(server, 53).String())
		}}
		if addrs, err = resolver.LookupNetIP(ctx, "ip", host); err != nil {
			return nil, err
		}
	}
	var reachable []netip.Addr
	for _, addr := range addrs {
		if addr = addr.Unmap(); o.Tunnel.cfg.Accepts(addr) && o.Tunnel.cfg.hasFamily(addr) {
			reachable = append(reachable, addr)
		}
	}
	if len(reachable) == 0 {
		return nil, errNotAccepted
	}
	return reachable, nil
}

// hasFamily reports whether the tunnel has an address of the same kind as addr.
func (c *Config) hasFamily(addr netip.Addr) bool {
	for _, own := range c.Addresses {
		if own.Addr().Is4() == addr.Is4() {
			return true
		}
	}
	return false
}

// bind sends the encrypted packets of a tunnel through another tunnel. If that
// one does not work, the packets are lost. They never take another way.
type bind struct {
	outer *Tunnel
	open  atomic.Pointer[bindSockets]
}

type bindSockets struct {
	v4, v6 *gonet.UDPConn // nil if the outer tunnel has no such address
	closed chan struct{}
}

func (b *bind) Open(uint16) ([]conn.ReceiveFunc, uint16, error) {
	if b.open.Load() != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	s := &bindSockets{closed: make(chan struct{})}
	var receivers []conn.ReceiveFunc
	var port uint16
	for _, family := range []struct {
		example netip.Addr
		socket  **gonet.UDPConn
	}{{netip.IPv4Unspecified(), &s.v4}, {netip.IPv6Unspecified(), &s.v6}} {
		if !b.outer.cfg.hasFamily(family.example) {
			continue
		}
		socket, err := b.outer.net.listenUDP(networkProtocol(family.example), 0)
		if err != nil {
			s.close()
			return nil, 0, err
		}
		*family.socket = socket
		receivers = append(receivers, s.receiver(socket))
		if local, ok := socket.LocalAddr().(*net.UDPAddr); ok {
			port = uint16(local.Port)
		}
	}
	b.open.Store(s)
	return receivers, port, nil
}

func (s *bindSockets) receiver(socket *gonet.UDPConn) conn.ReceiveFunc {
	return func(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		for {
			n, from, err := socket.ReadFrom(packets[0])
			if err == nil {
				if from, ok := from.(*net.UDPAddr); ok {
					addr := from.AddrPort()
					sizes[0] = n
					eps[0] = &conn.StdNetEndpoint{AddrPort: netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())}
					return 1, nil
				}
				continue
			}
			// WireGuard would stop listening for good after any other error.
			select {
			case <-s.closed:
				return 0, net.ErrClosed
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

func (s *bindSockets) close() {
	close(s.closed)
	for _, socket := range []*gonet.UDPConn{s.v4, s.v6} {
		if socket != nil {
			socket.SetDeadline(time.Now())
			socket.Close()
		}
	}
}

func (b *bind) Close() error {
	if s := b.open.Swap(nil); s != nil {
		s.close()
	}
	return nil
}

func (b *bind) Send(bufs [][]byte, ep conn.Endpoint) error {
	s := b.open.Load()
	if s == nil {
		return net.ErrClosed
	}
	endpoint, ok := ep.(*conn.StdNetEndpoint)
	if !ok {
		return conn.ErrWrongEndpointType
	}
	socket := s.v4
	if endpoint.Addr().Is6() {
		socket = s.v6
	}
	if socket == nil || !b.outer.cfg.Accepts(endpoint.Addr()) {
		return errNotAccepted
	}
	to := net.UDPAddrFromAddrPort(endpoint.AddrPort)
	for _, buf := range bufs {
		if _, err := socket.WriteTo(buf, to); err != nil {
			return err
		}
	}
	return nil
}

func (b *bind) ParseEndpoint(s string) (conn.Endpoint, error) {
	addr, err := netip.ParseAddrPort(s)
	if err != nil {
		return nil, err
	}
	return &conn.StdNetEndpoint{AddrPort: addr}, nil
}

func (b *bind) SetMark(uint32) error { return nil }
func (b *bind) BatchSize() int       { return 1 }

// listenUDP opens a socket that exchanges packets with any address. Port 0
// means any free one.
func (d *netDevice) listenUDP(protocol tcpip.NetworkProtocolNumber, port uint16) (*gonet.UDPConn, error) {
	var queue waiter.Queue
	endpoint, err := d.stack.NewEndpoint(udp.ProtocolNumber, protocol, &queue)
	if err != nil {
		return nil, fmt.Errorf("open UDP socket: %v", err)
	}
	endpoint.SocketOptions().SetReceiveBufferSize(bindBufferSize, true)
	if err := endpoint.Bind(tcpip.FullAddress{NIC: nicID, Port: port}); err != nil {
		endpoint.Close()
		return nil, fmt.Errorf("open UDP socket: %v", err)
	}
	return gonet.NewUDPConn(&queue, endpoint), nil
}
