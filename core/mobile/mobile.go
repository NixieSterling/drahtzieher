// Package mobile is the interface between the Android app and the Go core.
//
// gomobile generates Java classes from it, so only simple types are allowed
// here; the actual work belongs in separate packages.
package mobile

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/outbound"
	"github.com/NixieSterling/drahtzieher/core/wireguard"
)

const version = "0.17.0"

// Addresses inside the VPN. 198.18.0.0/15 is reserved for benchmarks and
// therefore does not collide with home or company networks.
const (
	AddressV4  = "198.18.53.1"
	PrefixV4   = 30
	AddressV6  = "fd64:7a68::1"
	PrefixV6   = 126
	DNSAddress = "198.18.53.2"
	MTU        = 1500
)

// How long to wait for the first data before reporting a problem.
const noDataAfter = 15 * time.Second

// Version returns the version of the network core.
func Version() string {
	return version
}

// Stats counts connections and payload bytes since the start.
type Stats struct {
	Active   int64
	Total    int64
	Sent     int64
	Received int64
}

// TunnelInfo describes a WireGuard configuration without revealing its keys.
type TunnelInfo struct {
	// Endpoint is the server, or several separated by commas.
	Endpoint string
	// Full means the tunnel takes (nearly) all traffic. Otherwise it only
	// takes Routes and everything else goes direct.
	Full   bool
	Routes string
	// HasDNS means DNS queries go to the servers in the configuration.
	HasDNS bool
	// TableOff means that only routes and app rules use the tunnel.
	TableOff bool

	cfg *wireguard.Config
}

// ParseTunnel checks a WireGuard configuration.
func ParseTunnel(config string) (*TunnelInfo, error) {
	cfg, err := wireguard.ParseConfig(config)
	if err != nil {
		return nil, err
	}
	var endpoints, routes []string
	for _, p := range cfg.Peers {
		endpoints = append(endpoints, p.Endpoint)
		for _, prefix := range p.AllowedIPs {
			routes = append(routes, prefix.String())
		}
	}
	return &TunnelInfo{
		Endpoint: strings.Join(endpoints, ", "),
		Full:     cfg.Full(),
		Routes:   strings.Join(routes, ", "),
		HasDNS:   len(cfg.DNS) > 0,
		TableOff: cfg.TableOff,
		cfg:      cfg,
	}, nil
}

// TunnelStatus describes the contact with the server.
type TunnelStatus struct {
	// LastHandshake is in seconds since 1970, or 0 without any contact so far.
	LastHandshake int64
	Sent          int64
	Received      int64
	// Waiting means the server is not answering.
	Waiting bool
	// NotFound means the name of the server could not be looked up.
	NotFound bool
	// Refused means AllowedIPs of the outer tunnel do not contain the server.
	Refused bool
	// Outer is the tunnel that carries this one, if any.
	Outer string
	// OuterWaiting means that one of the tunnels that carry this one is the problem.
	OuterWaiting bool
	// NoData means the server answers, but nothing comes back from behind it.
	NoData bool
}

// Engine is a running network core.
type Engine struct {
	engine  *engine.Engine
	paths   paths
	tunnels map[string]*wireguard.Tunnel
	order   []*wireguard.Tunnel // as they were started
	started time.Time
	rules   atomic.Pointer[Rules]

	dnsMu      sync.Mutex
	customDNS  []netip.Addr // chosen by the user, comes first
	tunnelDNS  []netip.Addr // from the configuration of the tunnel
	networkDNS []netip.Addr // from the current network
}

// Start forwards the traffic of the VPN device with the given file descriptor.
// rules and owners may be nil. The core owns the descriptor from here on, even
// if Start fails.
func Start(fd int32, setup *Setup, rules *Rules, owners OwnerLookup) (*Engine, error) {
	// Only a non-blocking file can be closed while a read is waiting on it.
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		syscall.Close(int(fd))
		return nil, fmt.Errorf("prepare VPN device: %w", err)
	}
	return start(os.NewFile(uintptr(fd), "tun"), setup, rules, owners)
}

func start(vpn io.ReadWriteCloser, setup *Setup, rules *Rules, owners OwnerLookup) (*Engine, error) {
	e := &Engine{started: time.Now(), paths: setup.paths(), tunnels: map[string]*wireguard.Tunnel{}}
	e.rules.Store(rules.copy())
	if cfg := e.paths.configs[e.paths.selected]; cfg != nil {
		// With domains, the servers of a split tunnel only answer for those. If the
		// tunnel takes everything, no query may leave past it.
		if len(cfg.Domains) == 0 || cfg.Full() {
			e.tunnelDNS = cfg.DNS
		}
	}
	for name := range e.paths.configs {
		if e.paths.problem(name) != "" {
			continue // its connections are blocked
		}
		if _, err := e.startTunnel(name); err != nil {
			vpn.Close()
			e.closeTunnels()
			return nil, err
		}
	}
	var err error
	e.engine, err = engine.New(engine.Config{
		Device:      vpn,
		MTU:         MTU,
		VirtualDNS:  netip.MustParseAddr(DNSAddress),
		AwaitFilter: setup != nil && setup.AwaitFilter,
		Owner:       ownerFunc(owners),
		Decide:      e.decide,
	})
	if err != nil {
		e.closeTunnels()
		return nil, err
	}
	e.SetRules(rules)
	e.applyDNS()
	return e, nil
}

// startTunnel starts a tunnel after those that carry it.
func (e *Engine) startTunnel(name string) (*wireguard.Tunnel, error) {
	if tunnel := e.tunnels[name]; tunnel != nil {
		return tunnel, nil
	}
	var outer *wireguard.Outer
	if outerName := e.paths.outers[name]; outerName != "" {
		tunnel, err := e.startTunnel(outerName)
		if err != nil {
			return nil, err
		}
		outer = &wireguard.Outer{Tunnel: tunnel, DNS: func() []netip.Addr { return e.dnsInside(outerName) }}
	}
	tunnel, err := wireguard.Start(e.paths.configs[name], outer)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	e.tunnels[name] = tunnel
	e.order = append(e.order, tunnel)
	return tunnel, nil
}

// dnsInside returns the servers that look up names for tunnels inside the
// tunnel name: those in its configuration, or else those chosen by the user.
func (e *Engine) dnsInside(name string) []netip.Addr {
	if servers := e.paths.configs[name].DNS; len(servers) > 0 {
		return servers
	}
	e.dnsMu.Lock()
	defer e.dnsMu.Unlock()
	return e.customDNS
}

func (e *Engine) closeTunnels() {
	// The inner ones first, because they use the outer ones.
	for _, tunnel := range slices.Backward(e.order) {
		tunnel.Close()
	}
}

// SetNetworkDNS sets the DNS servers of the current network, separated by
// commas. They are only used if neither the user nor the tunnel names others.
func (e *Engine) SetNetworkDNS(servers string) error {
	if strings.Contains(","+servers+",", ","+DNSAddress+",") {
		return errors.New("these are the servers of our own VPN")
	}
	return e.setDNS(&e.networkDNS, servers)
}

// SetCustomDNS sets the DNS servers the user has chosen, separated by commas.
// An empty list means automatic.
func (e *Engine) SetCustomDNS(servers string) error {
	return e.setDNS(&e.customDNS, servers)
}

func (e *Engine) setDNS(target *[]netip.Addr, servers string) error {
	addrs, err := parseAddrs(servers)
	if err != nil {
		return err
	}
	e.dnsMu.Lock()
	*target = addrs
	e.dnsMu.Unlock()
	e.applyDNS()
	return nil
}

func (e *Engine) applyDNS() {
	e.dnsMu.Lock()
	defer e.dnsMu.Unlock()
	e.engine.SetResolver(e.chooseDNS())
}

// chooseDNS picks the servers and the way to them. Queries to servers chosen by
// the user follow the routes. The servers of the network are often only
// reachable directly.
func (e *Engine) chooseDNS() engine.Resolver {
	r := engine.Resolver{Servers: e.networkDNS, Dialer: outbound.Direct{}}
	switch {
	case len(e.customDNS) > 0:
		r.Servers, r.Dialer = e.customDNS, dnsDialer{e, ""}
	case len(e.tunnelDNS) > 0:
		r.Servers, r.Dialer = e.tunnelDNS, dnsDialer{e, ""}
	case e.paths.selectedMissing():
		// Its DNS servers are unknown, and no query may leave past it.
		r.Dialer = blocked("the selected tunnel does not exist")
	}
	for _, name := range e.paths.names() {
		cfg := e.paths.configs[name]
		if len(cfg.DNS) == 0 {
			continue
		}
		for _, domain := range cfg.Domains {
			r.Zones = append(r.Zones, engine.Zone{Domain: domain, Servers: cfg.DNS, Dialer: dnsDialer{e, name}})
		}
	}
	return r
}

// DNSStatus describes how name lookups are going.
type DNSStatus struct {
	// Servers are the servers in use, separated by commas.
	Servers string
	// Zones lists domains with their own servers, one per line: domain, servers
	// and tunnel, separated by tabs.
	Zones    string
	Answered int64
	Failed   int64
	Blocked  int64
	// LastError is the reason of the most recent failure.
	LastError string
	// Forbidden means Android does not let this app use the network.
	Forbidden bool
}

// DNSStatus returns the current state.
func (e *Engine) DNSStatus() *DNSStatus {
	e.dnsMu.Lock()
	resolver := e.chooseDNS()
	e.dnsMu.Unlock()
	s := e.engine.DNSStats()
	status := &DNSStatus{Servers: joinAddrs(resolver.Servers), Answered: s.Answered, Failed: s.Failed, Blocked: s.Blocked}
	var zones []string
	for _, z := range resolver.Zones {
		zones = append(zones, z.Domain+"\t"+joinAddrs(z.Servers)+"\t"+z.Dialer.(dnsDialer).tunnel)
	}
	status.Zones = strings.Join(zones, "\n")
	if s.LastError != nil {
		status.LastError = s.LastError.Error()
		status.Forbidden = errors.Is(s.LastError, os.ErrPermission)
	}
	return status
}

// NormalizeDNS checks a list of DNS servers typed by the user. They may be
// separated by commas or spaces.
func NormalizeDNS(input string) (string, error) {
	fields := strings.FieldsFunc(input, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
	addrs, err := parseAddrs(strings.Join(fields, ","))
	if err != nil {
		return "", errors.New("only IP addresses are allowed, such as 9.9.9.9")
	}
	for _, addr := range addrs {
		if addr.IsUnspecified() || addr.IsMulticast() || addr.IsLoopback() || addr.String() == DNSAddress {
			return "", fmt.Errorf("%s cannot be a DNS server", addr)
		}
	}
	return joinAddrs(addrs), nil
}

func joinAddrs(addrs []netip.Addr) string {
	list := make([]string, len(addrs))
	for i, addr := range addrs {
		list[i] = addr.String()
	}
	return strings.Join(list, ",")
}

// NetworkChanged must be called when the phone switches networks.
func (e *Engine) NetworkChanged() {
	for _, tunnel := range e.tunnels {
		tunnel.NetworkChanged()
	}
}

func parseAddrs(list string) ([]netip.Addr, error) {
	var addrs []netip.Addr
	for s := range strings.SplitSeq(list, ",") {
		if s == "" {
			continue
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, addr)
	}
	return addrs, nil
}

// Stats returns the current counters.
func (e *Engine) Stats() *Stats {
	s := e.engine.Stats()
	return &Stats{Active: s.Active, Total: s.Total, Sent: s.Sent, Received: s.Received}
}

// TunnelStatus returns nil if there is no such tunnel.
func (e *Engine) TunnelStatus(name string) *TunnelStatus {
	tunnel := e.tunnels[name]
	if tunnel == nil {
		return nil
	}
	s := tunnel.Status()
	status := &TunnelStatus{Sent: s.Sent, Received: s.Received, Waiting: s.Waiting, NotFound: s.NotFound, Refused: s.Refused}
	status.Outer = e.paths.outers[name]
	for outer := status.Outer; outer != "" && !status.OuterWaiting; outer = e.paths.outers[outer] {
		status.OuterWaiting = e.tunnels[outer].Status().Waiting
	}
	if !s.LastHandshake.IsZero() {
		status.LastHandshake = s.LastHandshake.Unix()
	}
	payload := e.engine.Stats()
	// The counters cover all ways, so this only works for the selected tunnel.
	status.NoData = name == e.paths.selected && !s.Waiting && time.Since(e.started) > noDataAfter && payload.Sent > 0 && payload.Received == 0
	return status
}

// Stop ends all connections and closes the VPN device.
func (e *Engine) Stop() {
	e.engine.Close()
	e.closeTunnels()
}
