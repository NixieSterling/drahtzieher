package wireguard

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func newKey(t *testing.T) (private, public Key) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Key(k.Bytes()), Key(k.PublicKey().Bytes())
}

// startServer runs a WireGuard server at 10.9.0.1 that echoes TCP port 80.
func startServer(t *testing.T, private, client Key) (port int, stop func()) {
	t.Helper()
	_, port, stop = startServerDevice(t, private, client)
	return port, stop
}

func startServerDevice(t *testing.T, private, client Key) (inside *netDevice, port int, stop func()) {
	t.Helper()
	nd, err := newNetDevice([]netip.Prefix{netip.MustParsePrefix("10.9.0.1/24")}, 1420)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port = l.LocalAddr().(*net.UDPAddr).Port
	l.Close()
	dev := device.NewDevice(nd, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	if err := dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\npublic_key=%s\nallowed_ip=10.9.0.2/32\n", private.hex(), port, client.hex())); err != nil {
		t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	web, err := gonet.ListenTCP(nd.stack, tcpip.FullAddress{Port: 80}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := web.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return nd, port, func() { web.Close(); nd.Close(); dev.Close() }
}

func startTunnel(t *testing.T, private, server Key, endpoint string) *Tunnel {
	t.Helper()
	return startTunnelInside(t, nil, private, server, endpoint)
}

func startTunnelInside(t *testing.T, outer *Outer, private, server Key, endpoint string) *Tunnel {
	t.Helper()
	tun, err := Start(&Config{
		PrivateKey: private,
		Addresses:  []netip.Prefix{netip.MustParsePrefix("10.9.0.2/32")},
		MTU:        1420,
		Peers: []Peer{{
			PublicKey: server, Endpoint: endpoint,
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
		}},
	}, outer)
	if err != nil {
		t.Fatal(err)
	}
	return tun
}

func TestTunnelCarriesTraffic(t *testing.T) {
	serverPrivate, serverPublic := newKey(t)
	clientPrivate, clientPublic := newKey(t)
	port, stop := startServer(t, serverPrivate, clientPublic)
	defer stop()
	tun := startTunnel(t, clientPrivate, serverPublic, fmt.Sprintf("localhost:%d", port))
	defer tun.Close()

	check := func() {
		t.Helper()
		c, err := tun.DialContext(context.Background(), "tcp", "10.9.0.1:80")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(20 * time.Second))
		data := strings.Repeat("0123456789", 100_000)
		go func() { io.WriteString(c, data); c.(*gonet.TCPConn).CloseWrite() }()
		got, err := io.ReadAll(c)
		if err != nil || string(got) != data {
			t.Fatalf("got %d bytes, err %v", len(got), err)
		}
	}
	check()
	if s := tun.Status(); time.Since(s.LastHandshake) > time.Minute || s.Waiting || s.Sent < 1e6 || s.Received < 1e6 {
		t.Errorf("status = %+v", s)
	}
	tun.NetworkChanged()
	check()
}

func TestContactsServerWithoutTraffic(t *testing.T) {
	serverPrivate, serverPublic := newKey(t)
	clientPrivate, clientPublic := newKey(t)
	port, stop := startServer(t, serverPrivate, clientPublic)
	defer stop()
	tun := startTunnel(t, clientPrivate, serverPublic, fmt.Sprintf("127.0.0.1:%d", port))
	defer tun.Close()
	for deadline := time.Now().Add(5 * time.Second); tun.Status().Waiting; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no contact")
		}
	}
}

func TestSilentServerDoesNotLeak(t *testing.T) {
	_, serverPublic := newKey(t)
	clientPrivate, _ := newKey(t)
	tun := startTunnel(t, clientPrivate, serverPublic, "127.0.0.1:9")
	defer tun.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if c, err := tun.DialContext(ctx, "tcp", "192.0.2.1:80"); err == nil {
		c.Close()
		t.Error("connection succeeded")
	}
	if c, err := tun.DialContext(ctx, "udp", "[2001:db8::1]:53"); err == nil {
		c.Close()
		t.Error("IPv6 was not blocked")
	}
	if s := tun.Status(); !s.LastHandshake.IsZero() || !s.Waiting {
		t.Errorf("status = %+v", s)
	}
}

func TestUnknownServerNameIsReported(t *testing.T) {
	_, serverPublic := newKey(t)
	clientPrivate, _ := newKey(t)
	tun := startTunnel(t, clientPrivate, serverPublic, "server.invalid:51820")
	defer tun.Close()
	for deadline := time.Now().Add(10 * time.Second); !tun.Status().NotFound; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not reported")
		}
	}
}

// Closing must neither hang nor panic while connections are sending.
func TestCloseUnderLoad(t *testing.T) {
	serverPrivate, serverPublic := newKey(t)
	clientPrivate, clientPublic := newKey(t)
	port, stop := startServer(t, serverPrivate, clientPublic)
	defer stop()
	for range 5 {
		tun := startTunnel(t, clientPrivate, serverPublic, fmt.Sprintf("127.0.0.1:%d", port))
		for range 4 {
			c, err := tun.DialContext(context.Background(), "tcp", "10.9.0.1:80")
			if err != nil {
				t.Fatal(err)
			}
			go io.Copy(io.Discard, c)
			go func() {
				buf := make([]byte, 32*1024)
				for {
					if _, err := c.Write(buf); err != nil {
						return
					}
				}
			}()
		}
		time.Sleep(50 * time.Millisecond)
		done := make(chan struct{})
		go func() { tun.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("Close hangs")
		}
	}
}
