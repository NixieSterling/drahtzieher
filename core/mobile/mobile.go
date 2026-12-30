// Package mobile is the interface between the Android app and the Go core.
//
// gomobile generates Java classes from it, so only simple types are allowed
// here; the actual work belongs in separate packages.
package mobile

import (
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/outbound"
	"github.com/NixieSterling/drahtzieher/core/wireguard"
)

const version = "0.3.1"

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
	ownDNS  bool              // the tunnel brings its own DNS servers
	started time.Time
}

// Start forwards the traffic of the VPN device with the given file descriptor.
// With a WireGuard configuration it goes through that tunnel, with an empty one
// it goes direct. The core owns the descriptor from here on, even if Start fails.
func Start(fd int32, config string) (*Engine, error) {
	// Only a non-blocking file can be closed while a read is waiting on it.
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		syscall.Close(int(fd))
		return nil, fmt.Errorf("prepare VPN device: %w", err)
	}
	return start(os.NewFile(uintptr(fd), "tun"), config)
}

func start(vpn io.ReadWriteCloser, config string) (*Engine, error) {
	e := &Engine{started: time.Now()}
	var dialer engine.Dialer = outbound.Direct{}
	var resolver engine.Resolver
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
		dialer = e.tunnel
		e.ownDNS = len(cfg.DNS) > 0
		resolver = engine.Resolver{Servers: cfg.DNS, Dialer: e.tunnel}
	}
	var err error
	e.engine, err = engine.New(engine.Config{
		Device:     vpn,
		MTU:        MTU,
		Dialer:     dialer,
		VirtualDNS: netip.MustParseAddr(DNSAddress),
	})
	if err != nil {
		if e.tunnel != nil {
			e.tunnel.Close()
		}
		return nil, err
	}
	if e.ownDNS {
		e.engine.SetResolver(resolver)
	}
	return e, nil
}

// SetNetworkDNS sets the DNS servers of the current network, separated by
// commas. They are only used if the tunnel does not bring its own.
func (e *Engine) SetNetworkDNS(servers string) error {
	addrs, err := parseAddrs(servers)
	if err != nil || e.ownDNS {
		return err
	}
	e.engine.SetResolver(engine.Resolver{Servers: addrs, Dialer: outbound.Direct{}})
	return nil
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
