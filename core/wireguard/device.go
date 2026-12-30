package wireguard

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const nicID = 1

// netDevice is the network interface inside the tunnel. WireGuard sees it as a
// TUN device, and the rest of the core opens connections on it.
//
// wireguard-go has a similar type, but that one can panic when it is closed
// while connections are still sending.
type netDevice struct {
	stack     *stack.Stack
	link      *channel.Endpoint
	mtu       int
	ctx       context.Context
	cancel    context.CancelFunc
	events    chan tun.Event
	closeOnce sync.Once
}

func newNetDevice(addresses []netip.Prefix, mtu int) (*netDevice, error) {
	d := &netDevice{
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
		}),
		link:   channel.New(1024, uint32(mtu), ""),
		mtu:    mtu,
		events: make(chan tun.Event, 1),
	}
	d.ctx, d.cancel = context.WithCancel(context.Background())
	if err := d.configure(addresses); err != nil {
		d.Close()
		return nil, err
	}
	d.events <- tun.EventUp
	return d, nil
}

func (d *netDevice) configure(addresses []netip.Prefix) error {
	sack := tcpip.TCPSACKEnabled(true)
	if err := d.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sack); err != nil {
		return fmt.Errorf("enable TCP SACK: %v", err)
	}
	// With RACK, gVisor sometimes takes minutes to recover from a burst of lost
	// packets. Without it, SACK alone does the job.
	recovery := tcpip.TCPRecovery(0)
	if err := d.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil {
		return fmt.Errorf("disable TCP RACK: %v", err)
	}
	moderate := tcpip.TCPModerateReceiveBufferOption(true)
	if err := d.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &moderate); err != nil {
		return fmt.Errorf("enable TCP receive buffer tuning: %v", err)
	}
	if err := d.stack.CreateNIC(nicID, d.link); err != nil {
		return fmt.Errorf("create network interface: %v", err)
	}
	var routes []tcpip.Route
	for _, prefix := range addresses {
		addr := prefix.Addr()
		// Only route a family that has an address, so others fail right away.
		if addr.Is4() {
			routes = append(routes, tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: nicID})
		} else {
			routes = append(routes, tcpip.Route{Destination: header.IPv6EmptySubnet, NIC: nicID})
		}
		if err := d.stack.AddProtocolAddress(nicID, tcpip.ProtocolAddress{
			Protocol:          networkProtocol(addr),
			AddressWithPrefix: tcpip.AddrFromSlice(addr.AsSlice()).WithPrefix(),
		}, stack.AddressProperties{}); err != nil {
			return fmt.Errorf("add tunnel address: %v", err)
		}
	}
	d.stack.SetRouteTable(routes)
	return nil
}

func networkProtocol(addr netip.Addr) tcpip.NetworkProtocolNumber {
	if addr.Is4() {
		return ipv4.ProtocolNumber
	}
	return ipv6.ProtocolNumber
}

func (d *netDevice) dial(ctx context.Context, network string, dst netip.AddrPort) (net.Conn, error) {
	addr := dst.Addr().Unmap()
	remote := tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(addr.AsSlice()), Port: dst.Port()}
	switch network {
	case "tcp":
		// Return a plain nil on failure, not an interface holding a nil pointer.
		conn, err := gonet.DialContextTCP(ctx, d.stack, remote, networkProtocol(addr))
		if err != nil {
			return nil, err
		}
		return conn, nil
	case "udp":
		conn, err := gonet.DialUDP(d.stack, nil, &remote, networkProtocol(addr))
		if err != nil {
			return nil, err
		}
		return conn, nil
	}
	return nil, net.UnknownNetworkError(network)
}

// Read hands WireGuard one packet to encrypt.
func (d *netDevice) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	pkt := d.link.ReadContext(d.ctx)
	if pkt == nil {
		return 0, os.ErrClosed
	}
	view := pkt.ToView()
	sizes[0] = copy(bufs[0][offset:], view.AsSlice())
	view.Release()
	pkt.DecRef()
	return 1, nil
}

// Write takes packets that WireGuard has decrypted.
func (d *netDevice) Write(bufs [][]byte, offset int) (int, error) {
	for _, buf := range bufs {
		packet := buf[offset:]
		var protocol tcpip.NetworkProtocolNumber
		switch header.IPVersion(packet) {
		case header.IPv4Version:
			protocol = header.IPv4ProtocolNumber
		case header.IPv6Version:
			protocol = header.IPv6ProtocolNumber
		default:
			continue
		}
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		d.link.InjectInbound(protocol, pkt)
		pkt.DecRef()
	}
	return len(bufs), nil
}

func (d *netDevice) Close() error {
	d.closeOnce.Do(func() {
		d.cancel()
		d.stack.Close()
		d.link.Close()
		close(d.events)
	})
	return nil
}

func (d *netDevice) File() *os.File           { return nil }
func (d *netDevice) MTU() (int, error)        { return d.mtu, nil }
func (d *netDevice) Name() (string, error)    { return "tunnel", nil }
func (d *netDevice) Events() <-chan tun.Event { return d.events }
func (d *netDevice) BatchSize() int           { return 1 }
