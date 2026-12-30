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

var errNotAccepted = errors.New("AllowedIPs do not contain the address")

// Accepts reports whether AllowedIPs contain addr. WireGuard drops the rest.
func (c *Config) Accepts(addr netip.Addr) bool {
	return c.AcceptsNetwork(netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
}

// AcceptsNetwork reports whether AllowedIPs contain all of network.
func (c *Config) AcceptsNetwork(network netip.Prefix) bool {
	for _, p := range c.Peers {
		for _, allowed := range p.AllowedIPs {
			if allowed.Bits() <= network.Bits() && allowed.Contains(network.Addr()) {
				return true
			}
		}
	}
	return false
}

// Route is the way a destination takes if no rule says otherwise. AllowedIPs
// decide, like on other systems. With Table = off, the tunnel takes nothing.
//
// The exception: if the tunnel takes most of the internet, but says nothing
// about IPv6 (or IPv4), then that traffic is blocked. Sending it directly would
// reveal the real address without the user noticing.
func (c *Config) Route(addr netip.Addr) Route {
	addr = addr.Unmap()
	if c.TableOff {
		return RouteDirect
	}
	if c.Accepts(addr) {
		return RouteTunnel
	}
	familyMentioned := false
	for _, p := range c.Peers {
		for _, prefix := range p.AllowedIPs {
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
	if c.TableOff {
		return false
	}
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
