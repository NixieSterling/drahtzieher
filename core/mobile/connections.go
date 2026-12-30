package mobile

import (
	"net/netip"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/wireguard"
)

// Protocol numbers as Android expects them.
const (
	protocolTCP = 6
	protocolUDP = 17
)

// OwnerLookup asks Android which app a connection belongs to.
type OwnerLookup interface {
	// Owner returns the UID of the app, or -1 if it is unknown.
	Owner(protocol int32, localIP string, localPort int32, remoteIP string, remotePort int32) int32
}

func ownerFunc(owners OwnerLookup) func(string, netip.AddrPort, netip.AddrPort) int {
	if owners == nil {
		return nil
	}
	return func(protocol string, local, remote netip.AddrPort) int {
		number := int32(protocolUDP) // DNS, too
		if protocol == "TCP" {
			number = protocolTCP
		}
		return int(owners.Owner(number, local.Addr().String(), int32(local.Port()), remote.Addr().String(), int32(remote.Port())))
	}
}

// Values of Connection.Route.
const (
	RouteDirect  = "direct"
	RouteTunnel  = "tunnel"
	RouteBlocked = "blocked"
)

func (e *Engine) routeName(addr netip.Addr) string {
	if e.tunnel == nil {
		return RouteDirect
	}
	switch e.tunnel.Route(addr) {
	case wireguard.RouteTunnel:
		return RouteTunnel
	case wireguard.RouteBlock:
		return RouteBlocked
	}
	return RouteDirect
}

// Values of Connection.State.
const (
	StateConnecting = int(engine.Connecting)
	StateOpen       = int(engine.Open)
	StateClosed     = int(engine.Closed)
	StateFailed     = int(engine.Failed)
)

// Connection describes a connection of an app.
type Connection struct {
	ID       int64
	Protocol string // TCP, UDP or DNS
	UID      int32  // the app, or -1 if unknown
	Domain   string // empty if unknown
	IP       string
	Port     int32
	Route    string // empty for DNS
	State    int
	// Error is the reason if the connection failed.
	Error string
	// Started and Ended are in milliseconds since 1970. Ended is 0 until then.
	Started  int64
	Ended    int64
	Sent     int64
	Received int64
}

// Connections is a list, because gomobile does not support slices of structs.
type Connections struct {
	items []engine.Connection
}

// Connections returns up to limit recent connections, newest first.
func (e *Engine) Connections(limit int) *Connections {
	return &Connections{items: e.engine.Connections(limit)}
}

// Size returns the number of connections.
func (c *Connections) Size() int {
	return len(c.items)
}

// Get returns the connection at index i.
func (c *Connections) Get(i int) *Connection {
	item := c.items[i]
	connection := &Connection{
		ID: item.ID, Protocol: item.Protocol, UID: int32(item.Owner), Domain: item.Domain,
		IP: item.Remote.Addr().String(), Port: int32(item.Remote.Port()), Route: item.Route,
		State: int(item.State), Error: item.Err, Started: item.Started.UnixMilli(),
		Sent: item.Sent, Received: item.Received,
	}
	if !item.Ended.IsZero() {
		connection.Ended = item.Ended.UnixMilli()
	}
	return connection
}
