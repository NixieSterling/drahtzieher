// Package routing finds the way that belongs to a destination address.
package routing

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
)

// MaxNetworks limits how many networks ParseList accepts.
const MaxNetworks = 20_000

var (
	errNotANetwork = errors.New("not an IP address or network")
	errEverything  = errors.New("a route cannot cover all addresses")
	errTooMany     = errors.New("too many networks")
)

// ParseNetwork reads a network such as 10.0.0.0/8. A single address is a
// network with one device. Bits behind the network part are cut off.
func ParseNetwork(s string) (netip.Prefix, error) {
	var prefix netip.Prefix
	if strings.Contains(s, "/") {
		var err error
		if prefix, err = netip.ParsePrefix(s); err != nil || prefix.Addr().Is4In6() {
			return netip.Prefix{}, errNotANetwork
		}
	} else {
		addr, err := netip.ParseAddr(s)
		if err != nil || addr.Zone() != "" {
			return netip.Prefix{}, errNotANetwork
		}
		addr = addr.Unmap()
		prefix = netip.PrefixFrom(addr, addr.BitLen())
	}
	if prefix.Bits() == 0 {
		return netip.Prefix{}, errEverything
	}
	return prefix.Masked(), nil
}

// BadLine is a part of a list that could not be read.
type BadLine struct {
	Line int
	Text string
	Err  error
}

// ParseList reads networks separated by lines, commas, semicolons or spaces.
// Text after # is ignored. Duplicates are dropped.
func ParseList(text string) (networks []netip.Prefix, bad []BadLine) {
	seen := map[netip.Prefix]bool{}
	number := 0
	for line := range strings.Lines(text) {
		number++
		line, _, _ = strings.Cut(line, "#")
		for _, s := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(",; \t\r\n\ufeff", r) }) {
			network, err := ParseNetwork(s)
			if err == nil && len(networks) >= MaxNetworks {
				return networks, append(bad, BadLine{number, s, errTooMany})
			}
			if err != nil {
				bad = append(bad, BadLine{number, s, err})
			} else if !seen[network] {
				seen[network] = true
				networks = append(networks, network)
			}
		}
	}
	return networks, bad
}

// Table maps networks to targets.
type Table struct {
	targets map[netip.Prefix]string
	// The sizes of all networks, the most specific first.
	bits []int
}

// Add sends network to target. If the network is already there, the first
// target stays.
func (t *Table) Add(network netip.Prefix, target string) {
	if t.targets == nil {
		t.targets = map[netip.Prefix]string{}
	}
	if _, ok := t.targets[network]; ok {
		return
	}
	t.targets[network] = target
	if i, ok := slices.BinarySearchFunc(t.bits, network.Bits(), func(a, b int) int { return b - a }); !ok {
		t.bits = slices.Insert(t.bits, i, network.Bits())
	}
}

// Lookup returns the most specific network containing addr, and its target.
func (t *Table) Lookup(addr netip.Addr) (network netip.Prefix, target string, ok bool) {
	addr = addr.Unmap().WithZone("")
	for _, bits := range t.bits {
		if bits > addr.BitLen() {
			continue
		}
		network, _ = addr.Prefix(bits)
		if target, ok = t.targets[network]; ok {
			return network, target, true
		}
	}
	return netip.Prefix{}, "", false
}

// Clone returns an independent copy.
func (t *Table) Clone() Table {
	var c Table
	for network, target := range t.targets {
		c.Add(network, target)
	}
	return c
}
