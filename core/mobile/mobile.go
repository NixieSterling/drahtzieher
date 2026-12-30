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

const version = "0.8.0"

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
	// NoData means the server answers, but nothing comes back from behind it.
	NoData bool
}

// Engine is a running network core.
type Engine struct {
	engine  *engine.Engine
	tunnel  *wireguard.Tunnel // nil if everything goes direct
	dialer  engine.Dialer
	started time.Time
	rules   atomic.Pointer[Rules]

	dnsMu      sync.Mutex
	customDNS  []netip.Addr // chosen by the user, comes first
	tunnelDNS  []netip.Addr // from the configuration of the tunnel
	networkDNS []netip.Addr // from the current network
}

// Start forwards the traffic of the VPN device with the given file descriptor.
// With a WireGuard configuration it goes through that tunnel, with an empty one
// it goes direct. rules and owners may be nil. The core owns the descriptor from
// here on, even if Start fails.
func Start(fd int32, config string, rules *Rules, owners OwnerLookup) (*Engine, error) {
	// Only a non-blocking file can be closed while a read is waiting on it.
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		syscall.Close(int(fd))
		return nil, fmt.Errorf("prepare VPN device: %w", err)
	}
	return start(os.NewFile(uintptr(fd), "tun"), config, rules, owners)
}

func start(vpn io.ReadWriteCloser, config string, rules *Rules, owners OwnerLookup) (*Engine, error) {
	e := &Engine{started: time.Now(), dialer: outbound.Direct{}}
	e.rules.Store(rules.copy())
	if config != "" {
		cfg, err := wireguard.ParseConfig(config)
		if err != nil {
			vpn.Close()
			return nil, err
		}
		if e.tunnel, err = wireguard.Start(cfg, outbound.Direct{}); err != nil {
			vpn.Close()
			return nil, err
		}
		e.dialer = e.tunnel
		e.tunnelDNS = cfg.DNS
	}
	var err error
	e.engine, err = engine.New(engine.Config{
		Device:     vpn,
		MTU:        MTU,
		VirtualDNS: netip.MustParseAddr(DNSAddress),
		Owner:      ownerFunc(owners),
		Decide:     e.decide,
	})
	if err != nil {
		if e.tunnel != nil {
			e.tunnel.Close()
		}
		return nil, err
	}
	e.SetRules(rules)
	e.applyDNS()
	return e, nil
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
// the user take the same way as all other traffic. The servers of the network
// are often only reachable directly.
func (e *Engine) chooseDNS() engine.Resolver {
	switch {
	case len(e.customDNS) > 0:
		return engine.Resolver{Servers: e.customDNS, Dialer: e.dialer}
	case len(e.tunnelDNS) > 0:
		return engine.Resolver{Servers: e.tunnelDNS, Dialer: e.dialer}
	}
	return engine.Resolver{Servers: e.networkDNS, Dialer: outbound.Direct{}}
}

// DNSStatus describes how name lookups are going.
type DNSStatus struct {
	// Servers are the servers in use, separated by commas.
	Servers  string
	Answered int64
	Failed   int64
	// LastError is the reason of the most recent failure.
	LastError string
	// Forbidden means Android does not let this app use the network.
	Forbidden bool
}

// DNSStatus returns the current state.
func (e *Engine) DNSStatus() *DNSStatus {
	e.dnsMu.Lock()
	servers := e.chooseDNS().Servers
	e.dnsMu.Unlock()
	s := e.engine.DNSStats()
	status := &DNSStatus{Servers: joinAddrs(servers), Answered: s.Answered, Failed: s.Failed}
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
	if e.tunnel != nil {
		e.tunnel.NetworkChanged()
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

// TunnelStatus returns nil if there is no tunnel.
func (e *Engine) TunnelStatus() *TunnelStatus {
	if e.tunnel == nil {
		return nil
	}
	s := e.tunnel.Status()
	status := &TunnelStatus{Sent: s.Sent, Received: s.Received, Waiting: s.Waiting, NotFound: s.NotFound}
	if !s.LastHandshake.IsZero() {
		status.LastHandshake = s.LastHandshake.Unix()
	}
	payload := e.engine.Stats()
	status.NoData = !s.Waiting && time.Since(e.started) > noDataAfter && payload.Sent > 0 && payload.Received == 0
	return status
}

// Stop ends all connections and closes the VPN device.
func (e *Engine) Stop() {
	e.engine.Close()
	if e.tunnel != nil {
		e.tunnel.Close()
	}
}
