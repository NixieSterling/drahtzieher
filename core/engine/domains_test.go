package engine

import (
	"bytes"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// marked answers with the name of the way and what it has received.
func marked(way string, dials, used *atomic.Int32) internet {
	return internet{
		"tcp 192.0.2.1:443": func(c net.Conn) {
			dials.Add(1)
			defer c.Close()
			data, _ := io.ReadAll(c)
			if len(data) > 0 {
				used.Add(1)
			}
			c.Write(append([]byte(way+" "), data...))
		},
		"udp 192.0.2.1:443":  func(c net.Conn) { c.Read(make([]byte, 100)); c.Write([]byte(way)) },
		"udp 192.0.2.1:9000": func(c net.Conn) { c.Read(make([]byte, 100)); c.Write([]byte(way)) },
	}
}

func TestDomainsDecide(t *testing.T) {
	addr := []netip.Addr{netip.MustParseAddr("192.0.2.1")}
	var enabled atomic.Bool
	var used atomic.Int32 // connections that received data
	newEngine := func(t *testing.T, names ...string) (*phone, *Engine, *atomic.Int32, *atomic.Int32) {
		var usual, special atomic.Int32
		p := newPhone(t)
		e, err := New(Config{Device: p, MTU: testMTU, VirtualDNS: virtualDNS, UsesDomains: enabled.Load,
			Decide: func(_ int, _ netip.Addr, domain string) (Dialer, string) {
				switch domain {
				case "special.example":
					return marked("special", &special, &used), "special"
				case "blocked.example":
					return internet{}, "blocked"
				}
				return marked("usual", &usual, &used), "usual"
			}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(e.Close)
		for _, name := range names {
			e.log.learnNames(name, addr)
		}
		return p, e, &usual, &special
	}
	enabled.Store(true)

	for _, tc := range []struct {
		title          string
		known          []string // from DNS, the latest last
		sni            string
		want           string // empty if the connection must fail
		usual, special int32
	}{
		{"nothing known", nil, "special.example", "special", 1, 1},
		{"DNS is right", []string{"special.example"}, "special.example", "special", 0, 1},
		{"DNS is wrong", []string{"special.example"}, "other.example", "usual", 1, 1},
		{"shared address", []string{"special.example", "other.example"}, "special.example", "special", 0, 1},
		{"shared with a blocked name", []string{"other.example", "blocked.example"}, "other.example", "usual", 1, 0},
		{"blocked name on a shared address", []string{"blocked.example", "other.example"}, "blocked.example", "", 0, 0},
		{"blocked name, nothing known", nil, "blocked.example", "", 1, 0},
		{"encrypted name", []string{"special.example"}, encryptedName, "special", 0, 1},
	} {
		t.Run(tc.title, func(t *testing.T) {
			used.Store(0)
			p, e, usual, special := newEngine(t, tc.known...)
			c, err := p.dial(t, "tcp", "192.0.2.1:443")
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(10 * time.Second))
			hello := append(clientHello(t, tc.sni), "more"...)
			// In two parts, as with large keys.
			c.Write(hello[:50])
			time.Sleep(20 * time.Millisecond)
			c.Write(hello[50:])
			c.(interface{ CloseWrite() error }).CloseWrite()
			got, _ := io.ReadAll(c)
			if want := append([]byte(tc.want+" "), hello...); tc.want != "" && !bytes.Equal(got, want) || tc.want == "" && len(got) > 0 {
				t.Errorf("got %d bytes: %.10q", len(got), got)
			}
			if usual.Load() != tc.usual || special.Load() != tc.special {
				t.Errorf("%d usual and %d special connections", usual.Load(), special.Load())
			}
			if want := int32(min(len(tc.want), 1)); used.Load() != want {
				t.Errorf("%d connections received data, want %d", used.Load(), want)
			}
			route := tc.want
			if route == "" {
				route = "blocked"
			}
			waitFor(t, "end", func() bool { return e.Connections(1)[0].State >= Closed })
			if got := e.Connections(1)[0]; got.Route != route || (got.State == Failed) != (tc.want == "") {
				t.Errorf("%+v", got)
			}
		})
	}

	t.Run("QUIC", func(t *testing.T) {
		for _, tc := range []struct {
			known   []string
			address string
			want    string
		}{
			{nil, "192.0.2.1:443", ""},
			{nil, "192.0.2.1:9000", "usual"},
			{[]string{"special.example"}, "192.0.2.1:443", "special"},
			{[]string{"special.example", "other.example"}, "192.0.2.1:443", ""},
			{[]string{"other.example", "third.example"}, "192.0.2.1:443", "usual"},
		} {
			p, _, _, _ := newEngine(t, tc.known...)
			c, _ := p.dial(t, "udp", tc.address)
			c.SetDeadline(time.Now().Add(300 * time.Millisecond))
			c.Write([]byte("hello"))
			buf := make([]byte, 100)
			if n, _ := c.Read(buf); string(buf[:n]) != tc.want {
				t.Errorf("%v %s: got %q, want %q", tc.known, tc.address, buf[:n], tc.want)
			}
			c.Close()
		}
	})

	t.Run("without rules for domains", func(t *testing.T) {
		enabled.Store(false)
		p, _, usual, special := newEngine(t)
		c, err := p.dial(t, "tcp", "192.0.2.1:443")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "connection", func() bool { return usual.Load() == 1 })
		c.Close()
		if special.Load() != 0 {
			t.Error("connected twice")
		}
	})

	t.Run("spare connection", func(t *testing.T) {
		enabled.Store(true)
		p, e, _, _ := newEngine(t)
		c, err := p.dial(t, "tcp", "192.0.2.1:443")
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		waitFor(t, "end", func() bool { return e.Connections(1)[0].State == Closed })
	})

	t.Run("hanging up while waiting for the name", func(t *testing.T) {
		enabled.Store(true)
		p, e, _, _ := newEngine(t, "special.example", "other.example")
		c, err := p.dial(t, "tcp", "192.0.2.1:443")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		waitFor(t, "open connection", func() bool { return len(e.log.open()) == 1 })
		e.log.open()[0].hangUp()
		waitFor(t, "end", func() bool { return e.Connections(1)[0].State == Closed && len(e.log.open()) == 0 })
	})
}
