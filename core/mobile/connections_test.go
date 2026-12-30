package mobile

import (
	"net/netip"
	"testing"
)

func TestRouteName(t *testing.T) {
	const tunnel = `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.9.0.2/32
[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
AllowedIPs = `
	for _, tc := range []struct{ config, addr, want string }{
		{"", "192.0.2.1", RouteDirect},
		{tunnel + "0.0.0.0/0", "192.0.2.1", RouteTunnel},
		{tunnel + "0.0.0.0/0", "2001:db8::1", RouteBlocked},
		{tunnel + "10.0.0.0/8", "192.0.2.1", RouteDirect},
	} {
		config := tc.config
		if config != "" {
			config += "\nEndpoint = 127.0.0.1:9"
		}
		e, err := start(idleDevice{make(chan struct{})}, config, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.routeName(netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.addr, got, tc.want)
		}
		e.Stop()
	}
}
