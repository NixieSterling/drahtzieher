package mobile

import (
	"net/netip"
	"testing"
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
		e, err := start(idleDevice{make(chan struct{})}, tc.config, rules, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := e.decide(10001, netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
		e.Stop()
	}
}

func TestBlockedProtocolsComeFirst(t *testing.T) {
	rules := NewRules()
	rules.BlockIPv6 = true
	rules.SetApp(10001, ActionDirect)
	e, err := start(idleDevice{make(chan struct{})}, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	e.SetRules(rules)
	rules.BlockIPv4 = true // too late, the engine has its own copy
	for addr, want := range map[string]string{"192.0.2.1": RouteDirect, "2001:db8::1": RouteBlocked} {
		if _, got := e.decide(10001, netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
	if rules.SetApp(1, "x") == nil || rules.SetOthers(ActionTunnel) == nil {
		t.Error("accepted an unknown action")
	}
}
