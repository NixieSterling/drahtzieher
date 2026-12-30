// Package mobile is the interface between the Android app and the Go core.
//
// gomobile generates Java classes from it, so only simple types are allowed
// here; the actual work belongs in separate packages.
package mobile

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"syscall"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/outbound"
)

const version = "0.2.0"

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

// Engine is a running network core.
type Engine struct {
	engine *engine.Engine
}

// Start forwards the traffic of the VPN device with the given file descriptor.
// The core owns the descriptor from here on, even if Start fails.
func Start(fd int32) (*Engine, error) {
	// Only a non-blocking file can be closed while a read is waiting on it.
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		syscall.Close(int(fd))
		return nil, fmt.Errorf("prepare VPN device: %w", err)
	}
	e, err := engine.New(engine.Config{
		Device:     os.NewFile(uintptr(fd), "tun"),
		MTU:        MTU,
		Dialer:     outbound.Direct{},
		VirtualDNS: netip.MustParseAddr(DNSAddress),
	})
	if err != nil {
		return nil, err
	}
	return &Engine{engine: e}, nil
}

// SetDNS sets the DNS servers of the current network, separated by commas.
func (e *Engine) SetDNS(servers string) error {
	addrs, err := parseAddrs(servers)
	if err != nil {
		return err
	}
	e.engine.SetDNS(addrs)
	return nil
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

// Stop ends all connections and closes the VPN device.
func (e *Engine) Stop() {
	e.engine.Close()
}
