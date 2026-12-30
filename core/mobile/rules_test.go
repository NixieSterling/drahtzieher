package mobile

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/NixieSterling/drahtzieher/core/engine"
)

func TestDecide(t *testing.T) {
	const (
		tunnel = `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.9.0.2/32
[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
Endpoint = 127.0.0.1:9
AllowedIPs = `
		full, split = tunnel + "0.0.0.0/0", tunnel + "10.0.0.0/8"
		v4, v6      = "192.0.2.1", "2001:db8::1"
	)
	for _, tc := range []struct{ config, app, others, addr, want string }{
		{"", ActionDefault, ActionDefault, v4, RouteDirect},
		{full, ActionDefault, ActionDefault, v4, RouteTunnel},
		{full, ActionDefault, ActionDefault, v6, RouteBlocked},
		{split, ActionDefault, ActionDefault, v4, RouteDirect},

		{full, ActionDirect, ActionDefault, v4, RouteDirect},
		{full, ActionDirect, ActionDefault, v6, RouteDirect},
		{full, ActionBlock, ActionDefault, v4, RouteBlocked},
		{"", ActionBlock, ActionDefault, v4, RouteBlocked},

		// "Tunnel" must never go direct.
		{full, ActionTunnel, ActionDirect, v4, RouteTunnel},
		{full, ActionTunnel, ActionDirect, v6, RouteBlocked},
		{split, ActionTunnel, ActionDirect, v4, RouteBlocked},
		{split, ActionTunnel, ActionDirect, "10.1.2.3", RouteTunnel},
		{"", ActionTunnel, ActionDirect, v4, RouteBlocked},

		{full, ActionDefault, ActionDirect, v4, RouteDirect},
		{full, ActionDefault, ActionBlock, v4, RouteBlocked},
		{full, ActionDirect, ActionBlock, v4, RouteDirect},
	} {
		rules := NewRules()
		if err := rules.SetApp(10001, tc.app); err != nil {
			t.Fatal(err)
		}
		if err := rules.SetOthers(tc.others); err != nil {
			t.Fatal(err)
		}
		setup := NewSetup()
		if tc.config != "" {
			if err := setup.AddTunnel("Home", tc.config); err != nil {
				t.Fatal(err)
			}
			setup.Select("Home")
		}
		if got := setup.paths().decide(rules, 10001, netip.MustParseAddr(tc.addr), "").route; got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestBlockedProtocolsComeFirst(t *testing.T) {
	rules := NewRules()
	rules.BlockIPv6 = true
	rules.SetApp(10001, ActionDirect)
	e, err := start(idleDevice{make(chan struct{})}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	e.SetRules(rules)
	rules.BlockIPv4 = true // too late, the engine has its own copy
	for addr, want := range map[string]string{"192.0.2.1": RouteDirect, "2001:db8::1": RouteBlocked} {
		if _, got := e.decide(10001, netip.MustParseAddr(addr), ""); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
	if rules.SetApp(1, "x") == nil || rules.SetOthers(ActionTunnel) == nil {
		t.Error("accepted an unknown action")
	}
}

const testTunnel = `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.9.0.2/32
DNS = 10.9.0.1
TABLE
[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
Endpoint = 127.0.0.1:9
AllowedIPs = `

func twoTunnels(t *testing.T, table string) *Setup {
	t.Helper()
	setup := NewSetup()
	for name, allowed := range map[string]string{"Home": "0.0.0.0/0", "Office": "10.0.0.0/8"} {
		if err := setup.AddTunnel(name, strings.Replace(testTunnel, "TABLE", table, 1)+allowed); err != nil {
			t.Fatal(err)
		}
	}
	setup.Select("Home")
	return setup
}

func TestRoutesComeBeforeApps(t *testing.T) {
	setup := twoTunnels(t, "")
	rules := NewRules()
	for networks, target := range map[string]string{
		"10.0.0.0/8": "tunnel:Office", "10.1.0.0/16,198.51.100.7": ActionDirect, "203.0.113.0/24": ActionBlock,
		"192.168.0.0/16": "tunnel:Office", "172.16.0.0/12": "tunnel:Gone",
	} {
		if err := rules.AddRoute(networks, target); err != nil {
			t.Fatal(err)
		}
	}
	rules.SetApp(10001, ActionBlock)
	rules.SetApp(10002, "tunnel:Office")
	for _, tc := range []struct {
		app          int
		addr         string
		route, name  string
		decidedByNet string
	}{
		{0, "10.2.3.4", RouteTunnel, "Office", "10.0.0.0/8"},
		{0, "10.1.3.4", RouteDirect, "", "10.1.0.0/16"},
		{0, "203.0.113.9", RouteBlocked, "", "203.0.113.0/24"},
		{0, "192.0.2.1", RouteTunnel, "Home", ""},
		{0, "192.168.1.1", RouteBlocked, "", "192.168.0.0/16"}, // not in AllowedIPs
		{0, "172.16.0.1", RouteBlocked, "", "172.16.0.0/12"},   // no such tunnel
		{10001, "192.0.2.1", RouteBlocked, "", ""},
		{10001, "10.2.3.4", RouteTunnel, "Office", "10.0.0.0/8"}, // the route wins
		{10002, "192.0.2.1", RouteBlocked, "", ""},
	} {
		got := setup.paths().decide(rules, tc.app, netip.MustParseAddr(tc.addr), "")
		if got.route != tc.route || got.tunnel != tc.name || got.rule != tc.decidedByNet || (got.reason != "") != (tc.route == RouteBlocked) {
			t.Errorf("%+v: got %+v", tc, got)
		}
	}
	if got, err := setup.Explain(rules, "10.2.3.4"); err != nil || got.Tunnel != "Office" || got.Rule != "10.0.0.0/8" {
		t.Errorf("Explain = %+v, %v", got, err)
	}
	if rules.AddRoute("0.0.0.0/0", ActionDirect) == nil || rules.AddRoute("10.0.0.0/8", ActionDefault) == nil || rules.AddRoute("10.0.0.0/8", "tunnel:") == nil {
		t.Error("accepted a bad route")
	}
}

func TestTableOffOnlyFollowsRules(t *testing.T) {
	p := twoTunnels(t, "Table = off").paths()
	rules := NewRules()
	rules.AddRoute("198.51.100.0/24", ActionTunnel)
	for addr, want := range map[string]string{"192.0.2.1": RouteDirect, "198.51.100.1": RouteTunnel} {
		if got := p.decide(rules, 0, netip.MustParseAddr(addr), ""); got.route != want {
			t.Errorf("%s: %+v", addr, got)
		}
	}
	rules.SetOthers(ActionBlock)
	rules.BlockIPv4 = true
	if got := p.decideDNS(rules, "", netip.MustParseAddr("10.9.0.1")); got.route != RouteTunnel {
		t.Errorf("DNS: %+v", got)
	}
}

// The engine must notice that a connection belongs into another tunnel.
func TestDialersTellTunnelsApart(t *testing.T) {
	rules := NewRules()
	e, err := start(idleDevice{make(chan struct{})}, twoTunnels(t, ""), rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	addr := netip.MustParseAddr("10.2.3.4")
	_, before := e.decide(0, addr, "")
	rules.AddRoute("10.0.0.0/8", "tunnel:Office")
	e.SetRules(rules)
	way, after := e.decide(0, addr, "")
	if before != "tunnel:Home" || after != "tunnel:Office" || way != engine.Dialer(e.tunnels["Office"]) {
		t.Errorf("before %s, after %s", before, after)
	}
	if e.TunnelStatus("Office") == nil || e.TunnelStatus("Gone") != nil {
		t.Error("wrong status")
	}
}

func TestNetworksFromUser(t *testing.T) {
	list := ParseDestinations("10.0.0.0/8\n192.0.2.1 oops")
	if list.List != "10.0.0.0/8,192.0.2.1" || list.Count != 2 || list.BadCount != 1 || !strings.HasPrefix(list.FirstBad, "line 2: oops") {
		t.Errorf("%+v", list)
	}
	for bits, want := range map[int]string{24: "192.0.2.0/24", 32: "192.0.2.9"} {
		if got, err := ResizeNetwork("192.0.2.9/16", bits); err != nil || got != want {
			t.Errorf("%d: %s, %v", bits, got, err)
		}
	}
	info, err := ParseTunnel(strings.Replace(testTunnel, "TABLE", "", 1) + "10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Missing("10.1.0.0/16,192.0.2.0/24"); got != "192.0.2.0/24" || !info.Accepts("10.0.0.0/8") {
		t.Errorf("missing = %s", got)
	}
}

func TestDNSPerTunnel(t *testing.T) {
	config := func(dns, allowed string) string {
		return strings.Replace(strings.Replace(testTunnel, "TABLE", "", 1), "DNS = 10.9.0.1", "DNS = "+dns, 1) + allowed
	}
	for _, tc := range []struct{ selected, servers string }{
		{"", "192.0.2.53"}, {"Office", "192.0.2.53"}, {"Full", "10.8.0.1"}, {"Plain", "10.7.0.1"},
	} {
		setup := NewSetup()
		setup.AddTunnel("Full", config("10.8.0.1, full.lan", "0.0.0.0/0"))
		setup.AddTunnel("Office", config("10.9.0.1, corp.example", "10.9.0.0/16"))
		setup.AddTunnel("Plain", config("10.7.0.1", "10.7.0.0/16"))
		setup.Select(tc.selected)
		e, err := start(idleDevice{make(chan struct{})}, setup, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		e.SetNetworkDNS("192.0.2.53")
		status := e.DNSStatus()
		if status.Servers != tc.servers || !strings.Contains(status.Zones, "corp.example\t10.9.0.1\tOffice") || strings.Count(status.Zones, "\n") != 1 {
			t.Errorf("%q: %+v", tc.selected, status)
		}
		server := netip.MustParseAddr("10.9.0.1")
		if got := e.paths.decideDNS(NewRules(), "Office", server); got.tunnel != "Office" {
			t.Errorf("%q: way to the server is %+v", tc.selected, got)
		}
		if got := e.paths.decideDNS(NewRules(), "Plain", server); got.route != RouteBlocked {
			t.Errorf("%q: query leaves past the tunnel: %+v", tc.selected, got)
		}
		e.Stop()
	}
}

func TestOuterTunnels(t *testing.T) {
	addr := netip.MustParseAddr("10.2.3.4")
	for _, tc := range []struct {
		name          string
		home, office  string // what carries them
		works, others bool   // whether Home and Office work
	}{
		{"none", "", "", true, true},
		{"one", "Office", "", true, true},
		{"missing", "Gone", "", false, true},
		{"missing further out", "Office", "Gone", false, false},
		{"circle", "Office", "Home", false, false},
		{"itself", "Home", "", false, true},
		{"next to a circle", "Office", "Office", false, false},
	} {
		setup := twoTunnels(t, "")
		setup.SetOuter("Home", tc.home)
		setup.SetOuter("Office", tc.office)
		rules := NewRules()
		rules.SetApp(1, "tunnel:Office")
		e, err := start(idleDevice{make(chan struct{})}, setup, rules, nil)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		for owner, works := range map[int]bool{0: tc.works, 1: tc.others} {
			way, route := e.decide(owner, addr, "")
			_, isBlocked := way.(blocked)
			if (route != RouteBlocked) != works || isBlocked == works {
				t.Errorf("%s: app %d: %s", tc.name, owner, route)
			}
		}
		if s := e.TunnelStatus("Home"); (s != nil) != tc.works || s != nil && (s.Outer != tc.home || s.OuterWaiting != (tc.home != "")) {
			t.Errorf("%s: status %+v", tc.name, s)
		}
		e.Stop()
	}
}

func TestMissingSelectedTunnelBlocks(t *testing.T) {
	setup := twoTunnels(t, "")
	setup.Select("Gone")
	e, err := start(idleDevice{make(chan struct{})}, setup, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	if _, route := e.decide(0, netip.MustParseAddr("192.0.2.1"), ""); route != RouteBlocked {
		t.Errorf("route = %s", route)
	}
	e.SetNetworkDNS("192.0.2.53")
	if way, ok := e.chooseDNS().Dialer.(blocked); !ok {
		t.Errorf("DNS goes through %T", way)
	}
}

func TestDomainsComeFirst(t *testing.T) {
	setup := twoTunnels(t, "") // Office only accepts 10.0.0.0/8
	rules := NewRules()
	rules.AddRoute("example.com,192.0.2.0/24", ActionDirect)
	rules.AddRoute("ads.example.com", ActionBlock)
	rules.AddRoute("corp.example", "tunnel:Office")
	rules.SetApp(1, ActionBlock)
	for _, tc := range []struct {
		app                   int
		addr, domain          string
		route, tunnel, reason string
	}{
		{0, "198.51.100.1", "www.example.com", RouteDirect, "", "example.com"},
		{0, "192.0.2.1", "ads.example.com", RouteBlocked, "", "ads.example.com"}, // wins against the network
		{0, "10.1.1.1", "corp.example", RouteTunnel, "Office", "corp.example"},
		{0, "198.51.100.1", "corp.example", RouteBlocked, "", "corp.example"},
		{1, "198.51.100.1", "example.com", RouteDirect, "", "example.com"},
		{0, "198.51.100.1", "other.example", RouteTunnel, "Home", ""},
		{0, "192.0.2.1", "", RouteDirect, "", "192.0.2.0/24"},
	} {
		got := setup.paths().decide(rules.copy(), tc.app, netip.MustParseAddr(tc.addr), tc.domain)
		if got.route != tc.route || got.tunnel != tc.tunnel || got.rule != tc.reason {
			t.Errorf("%+v: got %+v", tc, got)
		}
	}
	for input, want := range map[string]Explanation{
		"www.example.com": {Route: RouteDirect, Rule: "example.com"},
		"corp.example":    {Route: RouteTunnel, Tunnel: "Office", Rule: "corp.example"},
		"other.example":   {},
	} {
		if got, err := setup.Explain(rules, input); err != nil || *got != want {
			t.Errorf("%s: %+v, %v", input, got, err)
		}
	}
	if _, err := setup.Explain(rules, "nonsense"); err == nil {
		t.Error("explained nonsense")
	}
	info, _ := ParseTunnel(strings.Replace(testTunnel, "TABLE", "", 1) + "10.0.0.0/8")
	full, _ := ParseTunnel(strings.Replace(testTunnel, "TABLE", "Table = off", 1) + "0.0.0.0/0")
	if !info.LimitsDomains("example.com") || info.LimitsDomains("10.0.0.0/8") || full.LimitsDomains("example.com") || info.Missing("example.com") != "" {
		t.Error("wrong advice about AllowedIPs")
	}
}
