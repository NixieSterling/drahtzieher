package mobile

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/outbound"
	"github.com/NixieSterling/drahtzieher/core/wireguard"
)

// What a rule does with the connections of an app.
const (
	// ActionDefault treats the app like all others.
	ActionDefault = "default"
	// ActionTunnel only allows connections through the tunnel.
	ActionTunnel = "tunnel"
	// ActionDirect goes past the tunnel.
	ActionDirect = "direct"
	// ActionBlock allows nothing.
	ActionBlock = "block"
)

// Values of Connection.Route.
const (
	RouteDirect  = "direct"
	RouteTunnel  = "tunnel"
	RouteBlocked = "blocked"
)

// Rules decide which way connections take. Changes have no effect on a running
// engine until they are passed to Engine.SetRules.
type Rules struct {
	// BlockIPv4 and BlockIPv6 apply to all apps and come first.
	BlockIPv4 bool
	BlockIPv6 bool

	others string
	apps   map[int32]string // by UID
}

// NewRules returns rules that change nothing.
func NewRules() *Rules {
	return &Rules{others: ActionDefault, apps: map[int32]string{}}
}

// SetApp sets the action for the app with the given UID.
func (r *Rules) SetApp(uid int32, action string) error {
	switch action {
	case ActionDefault:
		delete(r.apps, uid)
	case ActionTunnel, ActionDirect, ActionBlock:
		r.apps[uid] = action
	default:
		return errors.New("unknown action")
	}
	return nil
}

// SetOthers sets the action for all apps without their own. The default is to
// use the selected tunnel, or to go direct without one.
func (r *Rules) SetOthers(action string) error {
	switch action {
	case ActionDefault, ActionDirect, ActionBlock:
		r.others = action
		return nil
	}
	return errors.New("unknown action")
}

func (r *Rules) copy() *Rules {
	if r == nil {
		return NewRules()
	}
	c := *r
	c.apps = maps.Clone(r.apps)
	return &c
}

// SetRules replaces the rules. Connections that would now take another way end.
func (e *Engine) SetRules(rules *Rules) {
	r := rules.copy()
	e.rules.Store(r)
	e.engine.HideAddresses(r.BlockIPv4, r.BlockIPv6)
	e.engine.Reconsider()
}

// blocked refuses all connections and says why.
type blocked string

func (b blocked) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New(string(b))
}

func (e *Engine) decide(owner int, remote netip.Addr) (engine.Dialer, string) {
	rules := e.rules.Load()
	switch {
	case remote.Is4() && rules.BlockIPv4:
		return blocked("IPv4 is blocked"), RouteBlocked
	case remote.Is6() && rules.BlockIPv6:
		return blocked("IPv6 is blocked"), RouteBlocked
	}
	action, own := rules.apps[int32(owner)]
	if !own {
		action = rules.others
	}
	switch action {
	case ActionDirect:
		return outbound.Direct{}, RouteDirect
	case ActionBlock:
		if own {
			return blocked("a rule blocks this app"), RouteBlocked
		}
		return blocked("apps without their own rule are blocked"), RouteBlocked
	case ActionTunnel:
		// Never fall back to a direct connection, that would be a silent leak.
		if e.tunnel == nil {
			return blocked("this app may only use a tunnel, but none is selected"), RouteBlocked
		}
		if e.tunnel.Route(remote) != wireguard.RouteTunnel {
			return blocked("this app may only use the tunnel, but its AllowedIPs do not contain the address"), RouteBlocked
		}
		return e.tunnel, RouteTunnel
	}
	if e.tunnel == nil {
		return outbound.Direct{}, RouteDirect
	}
	switch e.tunnel.Route(remote) {
	case wireguard.RouteTunnel:
		return e.tunnel, RouteTunnel
	case wireguard.RouteBlock:
		return e.tunnel, RouteBlocked
	}
	return e.tunnel, RouteDirect
}
