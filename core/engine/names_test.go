package engine

import (
	"crypto/tls"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// clientHello returns what a real TLS client sends first.
func clientHello(t testing.TB, name string) []byte {
	t.Helper()
	client, server := net.Pipe()
	go tls.Client(client, &tls.Config{ServerName: name, InsecureSkipVerify: true}).Handshake()
	defer client.Close()
	buf := make([]byte, 16*1024)
	n, err := server.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf[:n]
}

func TestSniffer(t *testing.T) {
	hello := clientHello(t, "www.Example.com")
	http := []byte("GET / HTTP/1.1\r\nAccept: */*\r\nhost: Example.org:8080\r\n\r\n")
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"tls": {hello, "www.example.com"}, "http": {http, "example.org"},
		"tls without name": {clientHello(t, ""), ""}, "ssh": {[]byte("SSH-2.0-OpenSSH\r\n"), ""},
		"binary": {[]byte{0, 1, 2, 3}, ""}, "host with markup": {[]byte("GET / HTTP/1.1\r\nHost: <b>\r\n\r\n"), ""},
	} {
		// The result must not depend on how the data is split up.
		for _, size := range []int{len(tc.data), 100, 1} {
			var s sniffer
			got := ""
			for rest := tc.data; len(rest) > 0; {
				n := min(size, len(rest))
				if found := s.feed(rest[:n]); found != "" {
					got = found
				}
				rest = rest[n:]
			}
			if got != tc.want {
				t.Errorf("%s in pieces of %d: got %q, want %q", name, size, got, tc.want)
			}
		}
	}
}

func FuzzServerName(f *testing.F) {
	f.Add(clientHello(f, "example.com"))
	f.Add([]byte("GET / HTTP/1.1\r\nHost: a\r\n\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		name, _ := serverName(data)
		if strings.ContainsAny(name, " <>\n\x00") {
			t.Errorf("unclean name %q", name)
		}
		queryName(data)
		answerAddrs(data)
		answerAliases(data)
		noSuchName(data)
	})
}

func dnsMessage(t *testing.T, name string, addrs ...string) []byte {
	t.Helper()
	n := dnsmessage.MustNewName(name)
	m := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: n, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	for _, a := range addrs {
		addr := netip.MustParseAddr(a)
		h := dnsmessage.ResourceHeader{Name: n, Class: dnsmessage.ClassINET}
		if addr.Is4() {
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AResource{A: addr.As4()}})
		} else {
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AAAAResource{AAAA: addr.As16()}})
		}
	}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDNSNames(t *testing.T) {
	if got := queryName(dnsMessage(t, "Example.com.")); got != "example.com" {
		t.Errorf("name = %q", got)
	}
	got := answerAddrs(dnsMessage(t, "example.com.", "192.0.2.1", "2001:db8::1"))
	if len(got) != 2 || got[0].String() != "192.0.2.1" || got[1].String() != "2001:db8::1" {
		t.Errorf("addresses = %v", got)
	}
}

func TestEmptyAnswer(t *testing.T) {
	query := dnsMessage(t, "example.com.") // type A
	if emptyAnswer(query, false, true) != nil || emptyAnswer(query, false, false) != nil || emptyAnswer([]byte("x"), true, true) != nil {
		t.Error("answered a query that should be passed on")
	}
	var m dnsmessage.Message
	if err := m.Unpack(emptyAnswer(query, true, false)); err != nil {
		t.Fatal(err)
	}
	if !m.Response || m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 0 || len(m.Questions) != 1 {
		t.Errorf("answer = %+v", m)
	}
}

func TestZonesHaveTheirOwnServers(t *testing.T) {
	p, e := start(t, internet{})
	answer := func(ip string) internet {
		return internet{"udp 192.0.2.53:53": func(c net.Conn) {
			c.Read(make([]byte, 512))
			c.Write(dnsMessage(t, "answer.example.", ip))
		}}
	}
	server := []netip.Addr{netip.MustParseAddr("192.0.2.53")}
	e.SetResolver(Resolver{Servers: server, Dialer: answer("192.0.2.1"), Zones: []Zone{
		{"lan", server, answer("192.0.2.2")}, {"home.lan", server, answer("192.0.2.3")}, {"home.lan", server, answer("192.0.2.4")},
	}})
	for name, want := range map[string]string{
		"example.com.": "192.0.2.1", "nas.lan.": "192.0.2.2", "NAS.Home.LAN.": "192.0.2.3", "home.lan.": "192.0.2.3", "nothome.lan.": "192.0.2.2", "wlan.": "192.0.2.1",
	} {
		c, err := p.dial(t, "udp", "198.18.53.2:53")
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		c.Write(dnsMessage(t, name))
		buf := make([]byte, 512)
		n, err := c.Read(buf)
		if got := answerAddrs(buf[:n]); err != nil || len(got) != 1 || got[0].String() != want {
			t.Errorf("%s: %v, %v, want %s", name, got, err, want)
		}
		c.Close()
	}
}
