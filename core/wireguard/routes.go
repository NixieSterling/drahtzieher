package wireguard

import (
	"errors"
	"math"
	"net/netip"
)

// Route is the way a destination takes.
type Route int

const (
	RouteTunnel Route = iota
	RouteDirect
	RouteBlock
)

var errBlocked = errors.New("the tunnel does not carry this address family")

// Route decides by AllowedIPs, like WireGuard on other systems does.
//
// The exception: if the tunnel takes most of the internet, but says nothing
// about IPv6 (or IPv4), then that traffic is blocked. Sending it directly would
// reveal the real address without the user noticing.
func (c *Config) Route(addr netip.Addr) Route {
	addr = addr.Unmap()
	familyMentioned := false
	for _, p := range c.Peers {
		for _, prefix := range p.AllowedIPs {
			if prefix.Contains(addr) {
				return RouteTunnel
			}
			familyMentioned = familyMentioned || prefix.Addr().Is4() == addr.Is4()
		}
	}
	if c.Full() && !familyMentioned {
		return RouteBlock
	}
	return RouteDirect
}

// Full reports whether the tunnel takes at least half of all addresses. That
// also covers lists that spell out everything except private networks.
func (c *Config) Full() bool {
	var v4, v6 float64
	for _, p := range c.Peers {
		for _, prefix := range p.AllowedIPs {
			share := math.Pow(2, -float64(prefix.Bits()))
			if prefix.Addr().Is4() {
				v4 += share
			} else {
				// 2000::/3 is the whole public IPv6 internet.
				v6 += share * 4
			}
		}
	}
	return v4 >= 0.5 || v6 >= 0.5
}
