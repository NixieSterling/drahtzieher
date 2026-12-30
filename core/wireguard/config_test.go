package wireguard

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

// The example keys from the WireGuard documentation. No server uses them.
const (
	testPrivate = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	testPublic  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
)

func configText(allowed string) string {
	return fmt.Sprintf(`
[Interface]
PrivateKey = %s
Address = 10.9.0.2/24, fd00::2
DNS = 10.9.0.1, home.lan   # search domain
PostUp = iptables -A FORWARD
mtu=1380

[Peer]
PublicKey = %s
AllowedIPs = %s
Endpoint = vpn.example.com:51820
PersistentKeepalive = 25
`, testPrivate, testPublic, allowed)
}

func TestParseConfig(t *testing.T) {
	c, err := ParseConfig(configText("0.0.0.0/0, ::/0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Addresses) != 2 || c.Addresses[1].Bits() != 128 || c.MTU != 1380 || len(c.DNS) != 1 {
		t.Errorf("interface = %+v", c)
	}
	p := c.Peers[0]
	if p.Endpoint != "vpn.example.com:51820" || p.Keepalive != 25 || len(p.AllowedIPs) != 2 {
		t.Errorf("peer = %+v", p)
	}
}

func TestParseConfigRejects(t *testing.T) {
	valid := configText("0.0.0.0/0")
	for name, text := range map[string]string{
		"empty":            "",
		"other file":       "hello world",
		"broken key":       strings.Replace(valid, testPrivate, "SECRET", 1),
		"no private key":   strings.Replace(valid, "PrivateKey", "#", 1),
		"no endpoint":      strings.Replace(valid, "Endpoint", "#", 1),
		"bad port":         strings.Replace(valid, "51820", "99999", 1),
		"bad allowed IP":   configText("example.com"),
		"typo in setting":  strings.Replace(valid, "Endpoint", "Endpiont", 1),
		"setting up front": "PrivateKey = SECRET\n" + valid,
	} {
		_, err := ParseConfig(text)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: error reveals a value: %v", name, err)
		}
	}
}

func TestKeyIsHidden(t *testing.T) {
	c, _ := ParseConfig(configText("0.0.0.0/0"))
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		out := fmt.Sprintf(format, c)
		if strings.Contains(out, testPrivate) || !strings.Contains(out, "hidden") {
			t.Errorf("%s reveals the key: %s", format, out)
		}
	}
}

func TestRoute(t *testing.T) {
	// Everything except 10.0.0.0/8, abbreviated.
	exceptPrivate := "0.0.0.0/5, 8.0.0.0/7, 11.0.0.0/8, 12.0.0.0/6, 16.0.0.0/4, 32.0.0.0/3, 64.0.0.0/2, 128.0.0.0/1"
	for _, tc := range []struct {
		allowed, addr string
		want          Route
	}{
		{"0.0.0.0/0, ::/0", "192.0.2.1", RouteTunnel},
		{"0.0.0.0/0, ::/0", "2001:db8::1", RouteTunnel},
		{"0.0.0.0/0", "2001:db8::1", RouteBlock},
		{"0.0.0.0/1, 128.0.0.0/1", "2001:db8::1", RouteBlock},
		{"2000::/3", "192.0.2.1", RouteBlock},
		{exceptPrivate, "192.0.2.1", RouteTunnel},
		{exceptPrivate, "10.0.0.1", RouteDirect},
		{exceptPrivate, "2001:db8::1", RouteBlock},
		{"10.9.0.0/24", "10.9.0.7", RouteTunnel},
		{"10.9.0.0/24", "::ffff:10.9.0.7", RouteTunnel},
		{"10.9.0.0/24", "192.0.2.1", RouteDirect},
		{"10.9.0.0/24", "2001:db8::1", RouteDirect},
	} {
		c, err := ParseConfig(configText(tc.allowed))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Route(netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("AllowedIPs %s: route to %s = %v, want %v", tc.allowed, tc.addr, got, tc.want)
		}
	}
}

func TestTableOff(t *testing.T) {
	c, err := ParseConfig(strings.Replace(configText("0.0.0.0/0"), "[Interface]", "[Interface]\nTable = off", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"192.0.2.1", "2001:db8::1"} {
		if got := c.Route(netip.MustParseAddr(addr)); got != RouteDirect {
			t.Errorf("%s = %v", addr, got)
		}
	}
	if !c.Accepts(netip.MustParseAddr("192.0.2.1")) || c.Full() {
		t.Error("explicit rules cannot use the tunnel")
	}
}

func TestAllowNetwork(t *testing.T) {
	text := strings.Replace(configText("10.9.0.0/24"), "10.9.0.0/24", "10.9.0.0/24 # office", 1)
	got, err := AllowNetwork(text, netip.MustParsePrefix("192.168.1.0/24"))
	if err != nil || got != strings.Replace(text, "10.9.0.0/24 #", "10.9.0.0/24, 192.168.1.0/24 #", 1) {
		t.Errorf("%v:\n%s", err, got)
	}
	if c, err := ParseConfig(got); err != nil || !c.AcceptsNetwork(netip.MustParsePrefix("192.168.1.0/24")) {
		t.Errorf("result does not work: %v", err)
	}
	if again, err := AllowNetwork(got, netip.MustParsePrefix("10.9.0.7/32")); err != nil || again != got {
		t.Errorf("changed although nothing is missing: %v", err)
	}
	peer := text[strings.Index(text, "[Peer]"):]
	if _, err := AllowNetwork(text+"\n"+peer, netip.MustParsePrefix("192.168.1.0/24")); err == nil {
		t.Error("guessed the server")
	}
}

func TestDNSDomains(t *testing.T) {
	c, err := ParseConfig(strings.Replace(configText("10.0.0.0/8"), "[Interface]", "[Interface]\nDNS = 10.0.0.1, Home.lan, ~corp.example.", 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Domains, " "); got != "home.lan corp.example home.lan" { // the last one is from configText
		t.Errorf("domains = %q", got)
	}
}
