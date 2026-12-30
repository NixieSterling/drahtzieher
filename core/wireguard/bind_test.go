package wireguard

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// serveUDP answers packets to 10.9.0.1 behind a server.
func serveUDP(t *testing.T, inside *netDevice, port uint16, handle func(packet []byte, reply func([]byte))) {
	t.Helper()
	l, err := inside.listenUDP(ipv4.ProtocolNumber, port)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := l.ReadFrom(buf)
			if err != nil {
				return
			}
			handle(append([]byte(nil), buf[:n]...), func(b []byte) { l.WriteTo(b, from) })
		}
	}()
}

// relay passes packets on to a port on this computer, like a router would.
func relay(t *testing.T, port int) func([]byte, func([]byte)) {
	t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	c.(*net.UDPConn).SetReadBuffer(4 << 20)
	t.Cleanup(func() { c.Close() })
	var once sync.Once
	var latest atomic.Pointer[func([]byte)] // the client may change its port
	return func(packet []byte, reply func([]byte)) {
		latest.Store(&reply)
		once.Do(func() {
			go func() {
				buf := make([]byte, 65535)
				for {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					(*latest.Load())(buf[:n])
				}
			}()
		})
		c.Write(packet)
	}
}

func answerDNS(packet []byte, reply func([]byte)) {
	var m dnsmessage.Message
	if m.Unpack(packet) != nil {
		return
	}
	m.Response = true
	m.Additionals = nil
	if q := m.Questions[0]; q.Name.String() == "inner.example." && q.Type == dnsmessage.TypeA {
		m.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60},
			Body:   &dnsmessage.AResource{A: [4]byte{10, 9, 0, 1}},
		}}
	}
	if b, err := m.Pack(); err == nil {
		reply(b)
	}
}

func TestTunnelThroughTunnel(t *testing.T) {
	outerServer, outerServerPublic := newKey(t)
	innerServer, innerServerPublic := newKey(t)
	outerClient, outerClientPublic := newKey(t)
	innerClient, innerClientPublic := newKey(t)
	innerPort, stopInner := startServer(t, innerServer, innerClientPublic)
	defer stopInner()
	inside, outerPort, stopOuter := startServerDevice(t, outerServer, outerClientPublic)
	defer stopOuter()
	serveUDP(t, inside, 51820, relay(t, innerPort))
	serveUDP(t, inside, 53, answerDNS)

	outer := startTunnel(t, outerClient, outerServerPublic, fmt.Sprintf("127.0.0.1:%d", outerPort))
	defer outer.Close()
	// The name only exists inside the outer tunnel.
	inner := startTunnelInside(t, &Outer{outer, func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("10.9.0.1")} }},
		innerClient, innerServerPublic, "inner.example:51820")
	defer inner.Close()
	if inner.net.mtu != 1340 {
		t.Errorf("MTU = %d", inner.net.mtu)
	}

	check := func() {
		t.Helper()
		c, err := inner.DialContext(context.Background(), "tcp", "10.9.0.1:80")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(20 * time.Second))
		data := strings.Repeat("0123456789", 30_000)
		go func() { io.WriteString(c, data); c.(*gonet.TCPConn).CloseWrite() }()
		if got, err := io.ReadAll(c); err != nil || string(got) != data {
			t.Fatalf("got %d bytes, err %v", len(got), err)
		}
	}
	check()
	if in, out := inner.Status(), outer.Status(); in.Waiting || in.Sent < 3e5 || out.Sent < in.Sent || out.Received < in.Received {
		t.Errorf("inner %+v, outer %+v", in, out)
	}
	outer.NetworkChanged()
	inner.NetworkChanged()
	check()

	// Without the outer server, nothing may get through.
	stopOuter()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if c, err := inner.DialContext(ctx, "tcp", "10.9.0.1:80"); err == nil {
		c.Close()
		t.Error("connection past the outer tunnel")
	}
}

func TestOuterTunnelRefusesServer(t *testing.T) {
	_, server := newKey(t)
	client, _ := newKey(t)
	outer := startTunnel(t, client, server, "127.0.0.1:9")
	defer outer.Close()
	// The outer tunnel has no IPv6 address.
	inner := startTunnelInside(t, &Outer{outer, nil}, client, server, "[2001:db8::1]:51820")
	defer inner.Close()
	for deadline := time.Now().Add(5 * time.Second); !inner.Status().Refused; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not reported")
		}
	}
	if inner.Status().NotFound {
		t.Error("reported as not found, too")
	}
}

func TestMTUInside(t *testing.T) {
	for _, tc := range []struct{ outer, wish, want int }{{1420, 1420, 1340}, {1420, 1300, 1300}, {1340, 1420, 1280}, {1280, 1420, 1280}} {
		o := Outer{Tunnel: &Tunnel{net: &netDevice{mtu: tc.outer}}}
		if got := o.mtuInside(tc.wish); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}
