package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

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

const testMTU = 1500

var virtualDNS = netip.MustParseAddr("198.18.53.2")

// phone is a second network stack that takes the role of the apps. It doubles
// as the VPN device of the engine.
type phone struct {
	stack  *stack.Stack
	link   *channel.Endpoint
	ctx    context.Context
	cancel context.CancelFunc
}

func newPhone(t *testing.T) *phone {
	t.Helper()
	p := &phone{
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
		}),
		link: channel.New(1024, testMTU, ""),
	}
	recovery := tcpip.TCPRecovery(0) // as in the engine, or uploads stall
	if err := p.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil {
		t.Fatal(err)
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	if err := p.stack.CreateNIC(1, p.link); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"198.18.53.1", "fd64:7a68::1"} {
		addr := tcpip.AddrFromSlice(netip.MustParseAddr(a).AsSlice())
		protocol := ipv4.ProtocolNumber
		if addr.Len() == 16 {
			protocol = ipv6.ProtocolNumber
		}
		if err := p.stack.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: protocol, AddressWithPrefix: addr.WithPrefix()}, stack.AddressProperties{}); err != nil {
			t.Fatal(err)
		}
	}
	p.stack.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}, {Destination: header.IPv6EmptySubnet, NIC: 1}})
	return p
}

func (p *phone) Read(b []byte) (int, error) {
	pkt := p.link.ReadContext(p.ctx)
	if pkt == nil {
		return 0, io.ErrClosedPipe
	}
	defer pkt.DecRef()
	return copy(b, pkt.ToView().AsSlice()), nil
}

func (p *phone) Write(b []byte) (int, error) {
	if p.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	protocol := header.IPv4ProtocolNumber
	if header.IPVersion(b) == header.IPv6Version {
		protocol = header.IPv6ProtocolNumber
	}
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(b)})
	p.link.InjectInbound(protocol, pkt)
	pkt.DecRef()
	return len(b), nil
}

func (p *phone) Close() error { p.cancel(); return nil }

func (p *phone) dial(t *testing.T, network, address string) (net.Conn, error) {
	t.Helper()
	ap := netip.MustParseAddrPort(address)
	full := tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(ap.Addr().AsSlice()), Port: ap.Port()}
	protocol := ipv4.ProtocolNumber
	if ap.Addr().Is6() {
		protocol = ipv6.ProtocolNumber
	}
	if network == "udp" {
		return gonet.DialUDP(p.stack, nil, &full, protocol)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return gonet.DialContextTCP(ctx, p.stack, full, protocol)
}

// internet maps "network address" to a handler for the far end.
type internet map[string]func(net.Conn)

func (i internet) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	handler, ok := i[network+" "+address]
	if !ok {
		return nil, errors.New("connection refused")
	}
	if network == "udp" {
		near, far := net.Pipe()
		go handler(far)
		return near, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer l.Close()
	near, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, err
	}
	far, err := l.Accept()
	if err != nil {
		return nil, err
	}
	go handler(far)
	return near, nil
}

func echo(c net.Conn) {
	defer c.Close()
	buf := make([]byte, 2048)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		c.Write(buf[:n])
	}
}

func start(t *testing.T, net internet) (*phone, *Engine) {
	t.Helper()
	p := newPhone(t)
	e, err := New(Config{Device: p, MTU: testMTU, Dialer: net, VirtualDNS: virtualDNS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return p, e
}

func roundTrip(t *testing.T, c net.Conn, msg string) string {
	t.Helper()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	return string(buf[:n])
}

func TestForwardsTCPAndUDP(t *testing.T) {
	for _, target := range []string{
		"tcp 192.0.2.1:80", "udp 192.0.2.1:9000",
		"tcp [2001:db8::1]:80", "udp [2001:db8::1]:9000",
	} {
		t.Run(target, func(t *testing.T) {
			p, _ := start(t, internet{target: echo})
			c, err := p.dial(t, target[:3], target[4:])
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if got := roundTrip(t, c, "hello"); got != "hello" {
				t.Errorf("got %q", got)
			}
		})
	}
}

// The server only answers once the client has finished sending, so this fails
// if the engine does not pass on the end of the stream.
func TestLargeTransferWithHalfClose(t *testing.T) {
	data := make([]byte, 4<<20)
	rand.Read(data)
	p, e := start(t, internet{"tcp 192.0.2.1:80": func(c net.Conn) {
		defer c.Close()
		all, _ := io.ReadAll(c)
		c.Write(all)
	}})
	c, err := p.dial(t, "tcp", "192.0.2.1:80")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.Write(data); err != nil {
		t.Fatal(err)
	}
	c.(*gonet.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, err %v", len(got), err)
	}
	if s := e.Stats(); s.Sent != int64(len(data)) || s.Received != int64(len(data)) || s.Total != 1 {
		t.Errorf("stats = %+v", s)
	}
	waitFor(t, "connection to end", func() bool { return e.Stats().Active == 0 })
}

func TestTapSeesBothDirections(t *testing.T) {
	p, e := start(t, internet{"udp 192.0.2.1:9000": echo})
	var out, in atomic.Int32
	e.SetTap(func(packet []byte) {
		switch h := header.IPv4(packet); h.DestinationAddress().String() {
		case "192.0.2.1":
			out.Add(1)
		case "198.18.53.1":
			in.Add(1)
		}
	})
	c, err := p.dial(t, "udp", "192.0.2.1:9000")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	roundTrip(t, c, "hello")
	e.SetTap(nil)
	roundTrip(t, c, "hello")
	if out.Load() != 1 || in.Load() != 1 {
		t.Errorf("saw %d packets out and %d in, want 1 each", out.Load(), in.Load())
	}
}

func TestRefusedConnection(t *testing.T) {
	p, _ := start(t, internet{})
	began := time.Now()
	if c, err := p.dial(t, "tcp", "192.0.2.1:81"); err == nil {
		c.Close()
		t.Fatal("connection succeeded")
	}
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("refusal took %v", d)
	}
}

func TestDNSFallsBackToNextServer(t *testing.T) {
	p, e := start(t, internet{})
	e.SetResolver(Resolver{
		Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53"), netip.MustParseAddr("192.0.2.54")},
		Dialer:  internet{"udp 192.0.2.54:53": echo, "tcp 192.0.2.54:53": echo},
	})
	for _, network := range []string{"udp", "tcp"} {
		c, err := p.dial(t, network, "198.18.53.2:53")
		if err != nil {
			t.Fatal(network, err)
		}
		defer c.Close()
		query := "query"
		if network == "tcp" {
			query = "\x00\x05query"
		}
		if got := roundTrip(t, c, query); got != query {
			t.Errorf("%s: got %q", network, got)
		}
	}
}

func TestEarlyQueryWaitsForServers(t *testing.T) {
	p, e := start(t, internet{})
	time.AfterFunc(200*time.Millisecond, func() {
		e.SetResolver(Resolver{Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53")}, Dialer: internet{"udp 192.0.2.53:53": echo}})
	})
	c, err := p.dial(t, "udp", "198.18.53.2:53")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "query"); got != "query" {
		t.Errorf("got %q", got)
	}
}

func TestDNSStatsExplainFailures(t *testing.T) {
	p, e := start(t, internet{})
	c, err := p.dial(t, "udp", "198.18.53.2:53")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("query"))
	waitFor(t, "failure", func() bool { return e.DNSStats().Failed == 1 })
	if s := e.DNSStats(); s.LastError != errNoDNS || s.Answered != 0 {
		t.Errorf("stats = %+v", s)
	}
}

// The app relies on recognizing this case, so the cause must survive.
func TestDNSStatsKeepPermissionError(t *testing.T) {
	p, e := start(t, internet{})
	e.SetResolver(Resolver{Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53")}, Dialer: forbidden{}})
	c, err := p.dial(t, "udp", "198.18.53.2:53")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("query"))
	waitFor(t, "failure", func() bool { return errors.Is(e.DNSStats().LastError, os.ErrPermission) })
}

type forbidden struct{}

func (forbidden) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("socket", syscall.EPERM)}
}

func TestVirtualDNSOffersOnlyDNS(t *testing.T) {
	net := internet{"tcp 198.18.53.2:853": echo}
	p, e := start(t, net)
	e.SetResolver(Resolver{Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53")}, Dialer: net})
	if c, err := p.dial(t, "tcp", "198.18.53.2:853"); err == nil {
		c.Close()
		t.Error("connection to port 853 succeeded")
	}
}

func TestCloseEndsConnections(t *testing.T) {
	p, e := start(t, internet{"tcp 192.0.2.1:80": echo, "udp 192.0.2.1:9000": echo})
	for _, target := range []string{"tcp 192.0.2.1:80", "udp 192.0.2.1:9000"} {
		c, err := p.dial(t, target[:3], target[4:])
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		roundTrip(t, c, "hello")
	}
	if got := e.Stats().Active; got != 2 {
		t.Errorf("active = %d, want 2", got)
	}
	e.Close()
	waitFor(t, "connections to end", func() bool { return e.Stats().Active == 0 })
}

func TestClassify(t *testing.T) {
	v4 := make([]byte, header.IPv4MinimumSize)
	v4[0] = 0x45
	v4[9] = byte(header.TCPProtocolNumber)
	ping := bytes.Clone(v4)
	ping[9] = byte(header.ICMPv4ProtocolNumber)
	for name, tc := range map[string]struct {
		packet []byte
		want   bool
	}{
		"tcp": {v4, true}, "ping": {ping, false}, "empty": {nil, false},
		"truncated": {v4[:10], false}, "garbage": {make([]byte, 40), false},
	} {
		if _, got := classify(tc.packet); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for ", what)
		}
	}
}
