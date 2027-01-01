package engine

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/NixieSterling/drahtzieher/core/blocklist"
	"golang.org/x/net/dns/dnsmessage"
)

// nameServer answers every query, and those for alias.example with a CNAME.
func nameServer(t *testing.T, network string) func(net.Conn) {
	return func(c net.Conn) {
		defer c.Close()
		buf := make([]byte, 64*1024)
		n, err := readDNS(c, network, buf)
		if err != nil {
			return
		}
		answer := dnsMessage(t, "answer.example.", "192.0.2.1")
		if queryName(buf[:n]) == "alias.example" {
			m := dnsmessage.Message{Answers: []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("alias.example."), Class: dnsmessage.ClassINET},
				Body:   &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("x.Tracker.example.")},
			}}}
			if answer, err = m.Pack(); err != nil {
				t.Error(err)
			}
		}
		writeDNS(c, network, answer)
	}
}

func ask(t *testing.T, p *phone, network string, query []byte) dnsmessage.Message {
	t.Helper()
	c, err := p.dial(t, network, "198.18.53.2:53")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if err := writeDNS(c, network, query); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64*1024)
	n, err := readDNS(c, network, buf)
	if err != nil {
		t.Fatal(network, err)
	}
	var m dnsmessage.Message
	if err := m.Unpack(buf[:n]); err != nil {
		t.Fatal(err)
	}
	return m
}

func startWithDNS(t *testing.T, await bool) (*phone, *Engine) {
	t.Helper()
	p := newPhone(t)
	e, err := New(Config{Device: p, MTU: testMTU, Dialer: internet{}, VirtualDNS: virtualDNS, AwaitFilter: await})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	e.SetResolver(Resolver{Servers: []netip.Addr{netip.MustParseAddr("192.0.2.53")}, Dialer: internet{
		"udp 192.0.2.53:53": nameServer(t, "udp"), "tcp 192.0.2.53:53": nameServer(t, "tcp"),
	}})
	return p, e
}

func TestFilter(t *testing.T) {
	p, e := startWithDNS(t, false)
	lists := []*blocklist.List{blocklist.New("trackers", []string{"tracker.example"})}
	for _, network := range []string{"udp", "tcp"} {
		blocked := func(name string) bool {
			m := ask(t, p, network, dnsMessage(t, name))
			if m.RCode == dnsmessage.RCodeNameError && (!m.Response || len(m.Questions) != 1 || len(m.Authorities) != 1) {
				t.Errorf("refusal = %+v", m)
			}
			return m.RCode == dnsmessage.RCodeNameError
		}
		e.SetFilter(&blocklist.Filter{Lists: lists})
		for name, want := range map[string]bool{
			"tracker.example.": true, "A.Tracker.Example.": true, "nottracker.example.": false, "alias.example.": true,
		} {
			if blocked(name) != want {
				t.Errorf("%s: blocked(%s) = %v", network, name, !want)
			}
		}
		e.SetFilter(&blocklist.Filter{Lists: lists, Allowed: []string{"alias.example", "a.tracker.example"}})
		if blocked("alias.example.") || blocked("a.tracker.example.") || !blocked("b.tracker.example.") {
			t.Errorf("%s: exceptions do not work", network)
		}
		if got := e.Connections(1)[0]; got.BlockedBy != "trackers" || got.State != Failed || got.Protocol != "DNS" || got.Domain != "b.tracker.example" {
			t.Errorf("%s: %+v", network, got)
		}
		e.SetFilter(nil)
		if blocked("tracker.example.") {
			t.Errorf("%s: blocked without a filter", network)
		}
	}
	if s := e.DNSStats(); s.Blocked != 8 || s.Answered != 8 || s.Failed != 0 {
		t.Errorf("stats = %+v", s)
	}
}

// Browsers also ask for HTTPS records, which contain addresses.
func TestFilterBlocksAllTypes(t *testing.T) {
	p, e := startWithDNS(t, false)
	e.SetFilter(&blocklist.Filter{Lists: []*blocklist.List{blocklist.New("trackers", []string{"tracker.example"})}})
	query := dnsmessage.Message{Questions: []dnsmessage.Question{{
		Name: dnsmessage.MustNewName("tracker.example."), Type: 65, Class: dnsmessage.ClassINET,
	}}}
	packed, err := query.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if m := ask(t, p, "udp", packed); m.RCode != dnsmessage.RCodeNameError {
		t.Errorf("answer = %+v", m)
	}
}

func TestEarlyQueryWaitsForFilter(t *testing.T) {
	p, e := startWithDNS(t, true)
	time.AfterFunc(200*time.Millisecond, func() {
		e.SetFilter(&blocklist.Filter{Lists: []*blocklist.List{blocklist.New("trackers", []string{"tracker.example"})}})
	})
	if m := ask(t, p, "udp", dnsMessage(t, "tracker.example.")); m.RCode != dnsmessage.RCodeNameError {
		t.Errorf("answer = %+v", m)
	}
}

func TestZonesApplyToTCP(t *testing.T) {
	p, e := startWithDNS(t, false)
	server := netip.MustParseAddr("192.0.2.54")
	e.SetResolver(Resolver{Zones: []Zone{{"lan", []netip.Addr{server}, internet{"tcp 192.0.2.54:53": nameServer(t, "tcp")}}}})
	if m := ask(t, p, "tcp", dnsMessage(t, "nas.lan.")); len(m.Answers) != 1 {
		t.Errorf("answer = %+v", m)
	}
}
