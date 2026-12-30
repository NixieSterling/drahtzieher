package mobile

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/NixieSterling/drahtzieher/core/routing"
	"github.com/NixieSterling/drahtzieher/core/wireguard"
)

// Setup names the tunnels an engine starts with.
type Setup struct {
	configs  map[string]*wireguard.Config
	outers   map[string]string
	selected string
}

// NewSetup returns a setup without tunnels, where everything goes direct.
func NewSetup() *Setup {
	return &Setup{configs: map[string]*wireguard.Config{}, outers: map[string]string{}}
}

// AddTunnel adds a tunnel with a WireGuard configuration.
func (s *Setup) AddTunnel(name, config string) error {
	if name == "" {
		return errors.New("the tunnel needs a name")
	}
	cfg, err := wireguard.ParseConfig(config)
	if err != nil {
		return err
	}
	s.configs[name] = cfg
	return nil
}

// SetOuter makes the tunnel name connect to its server through the tunnel outer.
// If that one is missing or the tunnels form a circle, name is blocked.
func (s *Setup) SetOuter(name, outer string) {
	s.outers[name] = outer
}

// Select chooses the tunnel for everything without a rule. Empty means direct.
func (s *Setup) Select(name string) {
	s.selected = name
}

func (s *Setup) paths() paths {
	if s == nil {
		return paths{}
	}
	return paths{configs: s.configs, outers: s.outers, selected: s.selected}
}

// Explanation tells which way an address or domain takes and why.
type Explanation struct {
	// Route is RouteDirect, RouteTunnel or RouteBlocked. It is empty for a domain
	// without a route, because then its addresses decide.
	Route  string
	Tunnel string // the name of the tunnel for RouteTunnel
	// Rule is the network or domain of the route that decided. If it is empty, the rules for apps can
	// still change the result.
	Rule   string
	Reason string // for RouteBlocked
}

// Explain tells which way an app without its own rule reaches an IP address or
// a domain.
func (s *Setup) Explain(rules *Rules, destination string) (*Explanation, error) {
	var p path
	if addr, err := netip.ParseAddr(destination); err == nil {
		p = s.paths().decide(rules.copy(), -1, addr.Unmap(), "")
	} else if domain, err := routing.ParseDomain(destination); err == nil {
		p, _ = s.paths().byDomain(rules.copy(), domain, netip.Addr{})
	} else {
		return nil, errors.New("not an IP address or domain")
	}
	return &Explanation{Route: p.route, Tunnel: p.tunnel, Rule: p.rule, Reason: p.reason}, nil
}

// paths knows where each tunnel can go.
type paths struct {
	configs  map[string]*wireguard.Config
	outers   map[string]string // the tunnel that carries another one
	selected string
}

// path is the way a connection takes.
type path struct {
	route  string
	tunnel string
	rule   string // the network or domain of the route that decided, if any
	reason string // why it is blocked
}

func blockedPath(format string, args ...any) path {
	return path{route: RouteBlocked, reason: fmt.Sprintf(format, args...)}
}

// decide applies the rules. The first match wins: blocked protocols, routes
// for domains, routes for networks, rules for apps, and finally the selected
// tunnel. The domain is empty if it is unknown.
func (p paths) decide(rules *Rules, owner int, remote netip.Addr, domain string) path {
	switch {
	case remote.Is4() && rules.BlockIPv4:
		return blockedPath("IPv4 is blocked")
	case remote.Is6() && rules.BlockIPv6:
		return blockedPath("IPv6 is blocked")
	}
	if found, ok := p.byDomain(rules, domain, remote); ok {
		return found
	}
	if found, ok := p.byRoute(rules, remote); ok {
		return found
	}
	if action, ok := rules.apps[int32(owner)]; ok {
		if action == ActionBlock {
			return blockedPath("a rule blocks this app")
		}
		return p.to(action, remote)
	}
	switch rules.others {
	case ActionBlock:
		return blockedPath("apps without their own rule are blocked")
	case ActionDirect:
		return path{route: RouteDirect}
	}
	return p.byDefault(remote)
}

// names returns the tunnels with the selected one first.
func (p paths) names() []string {
	names := slices.Sorted(maps.Keys(p.configs))
	if i := slices.Index(names, p.selected); i > 0 {
		names = slices.Insert(slices.Delete(names, i, i+1), 0, p.selected)
	}
	return names
}

// decideDNS finds the way to a DNS server. If the configuration of a tunnel
// names it for certain domains, only that tunnel will do.
func (p paths) decideDNS(rules *Rules, tunnel string, server netip.Addr) path {
	if found, ok := p.byRoute(rules, server); ok {
		return found
	}
	if tunnel != "" {
		return p.to(ActionTunnel+":"+tunnel, server)
	}
	// With Table = off, the servers in the configuration still belong to the
	// other side of the tunnel.
	if cfg := p.configs[p.selected]; cfg != nil && cfg.TableOff && cfg.Accepts(server) {
		return p.through(p.selected)
	}
	return p.byDefault(server)
}

func (p paths) byRoute(rules *Rules, remote netip.Addr) (path, bool) {
	network, target, ok := rules.routes.Lookup(remote)
	if !ok {
		return path{}, false
	}
	found := p.to(target, remote)
	if target == ActionBlock {
		found = blockedPath("the route %s blocks this address", network)
	}
	found.rule = network.String()
	return found, true
}

// byDomain follows the route for a domain. If remote is not valid, it does not
// check whether the tunnel accepts it.
func (p paths) byDomain(rules *Rules, name string, remote netip.Addr) (path, bool) {
	domain, target, ok := rules.routes.LookupDomain(name)
	if !ok {
		return path{}, false
	}
	found := p.to(target, remote)
	if target == ActionBlock {
		found = blockedPath("the route %s blocks this name", domain)
	}
	found.rule = domain
	return found, true
}

// to follows a rule. A tunnel that cannot be used never turns into a direct
// connection, because that would be a silent leak.
func (p paths) to(target string, remote netip.Addr) path {
	switch target {
	case ActionDirect:
		return path{route: RouteDirect}
	case ActionBlock:
		return blockedPath("a rule blocks this")
	}
	name, ok := tunnelName(target)
	if !ok {
		name = p.selected
	}
	if name == "" {
		return blockedPath("only allowed through a tunnel, but none is selected")
	}
	cfg := p.configs[name]
	if cfg == nil {
		return blockedPath("only allowed through the tunnel %s, which does not exist", name)
	}
	if remote.IsValid() && !cfg.Accepts(remote) {
		return blockedPath("the AllowedIPs of %s do not contain this address", name)
	}
	return p.through(name)
}

// through uses a tunnel, unless one of those that carry it is missing.
func (p paths) through(name string) path {
	if problem := p.problem(name); problem != "" {
		return blockedPath("%s", problem)
	}
	return path{route: RouteTunnel, tunnel: name}
}

// problem tells why a tunnel cannot start, or returns nothing if it can.
func (p paths) problem(name string) string {
	seen := map[string]bool{name: true}
	for inner, outer := name, p.outers[name]; outer != ""; inner, outer = outer, p.outers[outer] {
		if p.configs[outer] == nil {
			return fmt.Sprintf("%s connects through the tunnel %s, which does not exist", inner, outer)
		}
		if seen[outer] {
			return fmt.Sprintf("%s connects through itself", outer)
		}
		seen[outer] = true
	}
	return ""
}

// selectedMissing reports whether the user wants a tunnel that is not there.
func (p paths) selectedMissing() bool {
	return p.selected != "" && p.configs[p.selected] == nil
}

func (p paths) byDefault(remote netip.Addr) path {
	if p.selectedMissing() {
		return blockedPath("the selected tunnel %s does not exist", p.selected)
	}
	cfg := p.configs[p.selected]
	if cfg == nil {
		return path{route: RouteDirect}
	}
	switch cfg.Route(remote) {
	case wireguard.RouteTunnel:
		return p.through(p.selected)
	case wireguard.RouteBlock:
		return blockedPath("the tunnel %s does not carry this protocol", p.selected)
	}
	return path{route: RouteDirect}
}

// Accepts reports whether AllowedIPs contain all networks in a list separated
// by commas. Domains do not matter.
func (t *TunnelInfo) Accepts(networks string) bool {
	return t.Missing(networks) == ""
}

// Missing returns the networks that AllowedIPs do not contain, separated by
// commas.
func (t *TunnelInfo) Missing(networks string) string {
	var missing routing.List
	for _, network := range routing.ParseList(networks).Networks {
		if !t.cfg.AcceptsNetwork(network) {
			missing.Networks = append(missing.Networks, network)
		}
	}
	return missing.String()
}

// LimitsDomains reports whether a list contains domains, but AllowedIPs do not
// contain all of IPv4. Domains can have any address, so some may be blocked.
func (t *TunnelInfo) LimitsDomains(destinations string) bool {
	return len(routing.ParseList(destinations).Domains) > 0 && !t.Accepts("0.0.0.0/1,128.0.0.0/1")
}

// AllowNetworks adds networks, separated by commas, to AllowedIPs in a
// WireGuard configuration.
func AllowNetworks(config, networks string) (string, error) {
	for _, network := range routing.ParseList(networks).Networks {
		var err error
		if config, err = wireguard.AllowNetwork(config, network); err != nil {
			return "", err
		}
	}
	return config, nil
}

// Destinations is the result of reading networks and domains typed or pasted by
// the user.
type Destinations struct {
	List     string // separated by commas
	Count    int
	Domains  int // how many of them are domains
	BadCount int
	// FirstBad describes the first part that could not be read.
	FirstBad string
}

// ParseDestinations reads a list of IP addresses, networks and domains.
func ParseDestinations(text string) *Destinations {
	list := routing.ParseList(text)
	result := &Destinations{List: list.String(), Count: list.Len(), Domains: len(list.Domains), BadCount: len(list.Bad)}
	if bad := list.Bad; len(bad) > 0 {
		text := []rune(bad[0].Text)
		result.FirstBad = fmt.Sprintf("line %d: %s: %v", bad[0].Line, string(text[:min(len(text), 40)]), bad[0].Err)
	}
	return result
}

// ResizeNetwork returns the network with the given number of bits that contains
// the given address or network.
func ResizeNetwork(network string, bits int) (string, error) {
	address, _, _ := strings.Cut(strings.TrimSpace(network), "/")
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return "", errors.New("not an IP address")
	}
	if bits == addr.BitLen() {
		return addr.String(), nil
	}
	resized, err := addr.Prefix(bits)
	if err != nil {
		return "", err
	}
	return resized.String(), nil
}
