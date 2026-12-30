package engine

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestLogKeepsOpenConnections(t *testing.T) {
	l := newConnectionLog()
	open := l.add("TCP", netip.MustParseAddrPort("192.0.2.1:443"))
	open.opened(func() {})
	for range 3 * maxConnections {
		l.add("DNS", netip.MustParseAddrPort("192.0.2.2:53")).ended()
	}
	all := l.latest(10 * maxConnections)
	if len(all) > maxConnections || all[len(all)-1].State != Open {
		t.Errorf("%d entries, oldest %+v", len(all), all[len(all)-1])
	}
	if got := l.latest(5); len(got) != 5 || got[0].ID < got[4].ID {
		t.Errorf("latest = %+v", got)
	}
	for range 2 * maxConnections {
		l.add("TCP", netip.MustParseAddrPort("192.0.2.3:443")).opened(func() {})
	}
	if got := len(l.latest(10 * maxConnections)); got > maxConnections {
		t.Errorf("%d open entries", got)
	}
}

func TestRejectionWaitsForOwner(t *testing.T) {
	p := newPhone(t)
	e, err := New(Config{
		Device: p, MTU: testMTU, Dialer: internet{}, VirtualDNS: virtualDNS,
		Owner: func(string, netip.AddrPort, netip.AddrPort) int {
			time.Sleep(100 * time.Millisecond)
			return 10001
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if _, err := p.dial(t, "tcp", "192.0.2.1:81"); err == nil {
		t.Fatal("connected")
	}
	if got := e.Connections(1)[0]; got.Owner != 10001 {
		t.Errorf("rejected before the owner was known: %+v", got)
	}
}

func TestConnectionsShowOwnerNameAndResult(t *testing.T) {
	answer := dnsMessage(t, "example.com.", "192.0.2.1")
	far := internet{
		"tcp 192.0.2.1:80": echo,
		"udp 192.0.2.53:53": func(c net.Conn) {
			c.Read(make([]byte, 512))
			c.Write(answer)
		},
	}
	p := newPhone(t)
	e, err := New(Config{
		Device: p, MTU: testMTU, Dialer: far, VirtualDNS: virtualDNS,
		Owner: func(protocol string, local, remote netip.AddrPort) int {
			if local.Addr().String() != "198.18.53.1" || local.Port() == 0 {
				t.Errorf("%s from %v to %v", protocol, local, remote)
			}
			return 10001
		},
		Decide: func(int, netip.Addr, string) (Dialer, string) { return far, "direct" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	e.SetResolver(Resolver{Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53")}, Dialer: far})

	dns, _ := p.dial(t, "udp", "198.18.53.2:53")
	defer dns.Close()
	roundTrip(t, dns, string(dnsMessage(t, "example.com.")))
	waitFor(t, "name", func() bool {
		e.log.mu.Lock()
		defer e.log.mu.Unlock()
		return len(e.log.names) == 1
	})
	c, err := p.dial(t, "tcp", "192.0.2.1:80")
	if err != nil {
		t.Fatal(err)
	}
	// The app sees the connection a moment before the log does.
	waitFor(t, "open connection", func() bool { return e.Connections(1)[0].State == Open })
	if got := e.Connections(1)[0]; got.Domain != "example.com" {
		t.Errorf("name from DNS: %+v", got)
	}
	c.Write(clientHello(t, "shop.example.com"))
	waitFor(t, "name from TLS", func() bool { return e.Connections(1)[0].Domain == "shop.example.com" })
	c.Close()
	waitFor(t, "end", func() bool { return e.Connections(1)[0].State == Closed })
	p.dial(t, "tcp", "192.0.2.1:81")

	waitFor(t, "owners", func() bool {
		for _, c := range e.Connections(10) {
			if c.Owner != 10001 {
				return false
			}
		}
		return true
	})
	got := e.Connections(10)
	if len(got) != 3 || got[0].State != Failed || got[0].Err != "connection refused" ||
		got[1].Sent == 0 || got[1].Route != "direct" || got[2].Protocol != "DNS" || got[2].Domain != "example.com" {
		t.Errorf("connections = %+v", got)
	}
}

func TestRulesDecidePerAppAndApplyToOpenConnections(t *testing.T) {
	p := newPhone(t)
	var blocked atomic.Bool
	far := internet{"tcp 192.0.2.1:80": echo, "udp 192.0.2.1:80": echo}
	owner := map[string]int{"TCP": 10001, "UDP": 10002}
	e, err := New(Config{
		Device: p, MTU: testMTU, VirtualDNS: virtualDNS,
		Owner: func(protocol string, _, _ netip.AddrPort) int {
			time.Sleep(20 * time.Millisecond) // the decision has to wait for this
			return owner[protocol]
		},
		Decide: func(owner int, _ netip.Addr, _ string) (Dialer, string) {
			if owner == 10001 && blocked.Load() {
				return internet{}, "blocked"
			}
			return far, "direct"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	tcp, err := p.dial(t, "tcp", "192.0.2.1:80")
	if err != nil {
		t.Fatal(err)
	}
	udp, _ := p.dial(t, "udp", "192.0.2.1:80")
	roundTrip(t, tcp, "a")
	roundTrip(t, udp, "a")

	e.Reconsider()
	roundTrip(t, tcp, "nothing changed")
	blocked.Store(true)
	e.Reconsider()
	tcp.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := tcp.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("connection of the blocked app is still open: %v", err)
	}
	roundTrip(t, udp, "other app")
	if _, err := p.dial(t, "tcp", "192.0.2.1:80"); err == nil {
		t.Error("blocked app connected")
	}
	if got := e.Connections(1)[0]; got.Route != "blocked" || got.State != Failed {
		t.Errorf("%+v", got)
	}
}
