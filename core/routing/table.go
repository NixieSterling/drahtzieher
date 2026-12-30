// Package routing finds the way that belongs to a destination.
package routing

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
)

// MaxEntries limits how many networks and domains ParseList accepts.
const MaxEntries = 20_000

var (
	errNotANetwork = errors.New("not an IP address or network")
	errEverything  = errors.New("a route cannot cover all addresses")
	errTooMany     = errors.New("too many entries")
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

// List is what ParseList has read.
type List struct {
	Networks []netip.Prefix
	Domains  []string
	Bad      []BadLine
}

// Len returns the number of networks and domains.
func (l *List) Len() int {
	return len(l.Networks) + len(l.Domains)
}

func (l *List) String() string {
	parts := make([]string, 0, l.Len())
	for _, network := range l.Networks {
		if network.IsSingleIP() {
			parts = append(parts, network.Addr().String())
		} else {
			parts = append(parts, network.String())
		}
	}
	for _, domain := range l.Domains {
		parts = append(parts, FormatDomain(domain))
	}
	return strings.Join(parts, ",")
}

// ParseList reads networks and domains separated by lines, commas, semicolons
// or spaces. Text after # is ignored. Duplicates are dropped.
func ParseList(text string) List {
	var list List
	seenNetworks, seenDomains := map[netip.Prefix]bool{}, map[string]bool{}
	number := 0
	for line := range strings.Lines(text) {
		number++
		line, _, _ = strings.Cut(line, "#")
		for _, s := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(",; \t\r\n\ufeff", r) }) {
			network, err := ParseNetwork(s)
			var domain string
			if err == errNotANetwork {
				domain, err = ParseDomain(s)
			}
			switch {
			case err != nil:
				list.Bad = append(list.Bad, BadLine{number, s, err})
			case domain != "" && seenDomains[domain] || domain == "" && seenNetworks[network]:
			case list.Len() >= MaxEntries:
				list.Bad = append(list.Bad, BadLine{number, s, errTooMany})
				return list
			case domain != "":
				seenDomains[domain] = true
				list.Domains = append(list.Domains, domain)
			default:
				seenNetworks[network] = true
				list.Networks = append(list.Networks, network)
			}
		}
	}
	return list
}

// Table maps networks and domains to targets.
type Table struct {
	targets map[netip.Prefix]string
	// The sizes of all networks, the most specific first.
	bits    []int
	domains map[string]string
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
	c.domains = maps.Clone(t.domains)
	return c
}
