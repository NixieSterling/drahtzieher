package mobile

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"strings"

	"github.com/NixieSterling/drahtzieher/core/engine"
	"github.com/NixieSterling/drahtzieher/core/outbound"
	"github.com/NixieSterling/drahtzieher/core/routing"
)

// What a rule does with the connections of an app.
const (
	// ActionDefault treats the app like all others.
	ActionDefault = "default"
	// ActionTunnel only allows connections through the selected tunnel. With a
	// name behind it, as in "tunnel:Home", it means that tunnel.
	ActionTunnel = "tunnel"
	// ActionDirect goes past the tunnel.
	ActionDirect = "direct"
	// ActionBlock allows nothing.
	ActionBlock = "block"
)

// Values of Connection.Route.
const (
	RouteDirect  = "direct"
	RouteTunnel  = "tunnel" // see Connection.Tunnel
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
	routes routing.Table
}

// NewRules returns rules that change nothing.
func NewRules() *Rules {
	return &Rules{others: ActionDefault, apps: map[int32]string{}}
}

// SetApp sets the action for the app with the given UID.
func (r *Rules) SetApp(uid int32, action string) error {
	if action == ActionDefault {
		delete(r.apps, uid)
		return nil
	}
	if !knownTarget(action) {
		return errUnknownAction
	}
	r.apps[uid] = action
	return nil
}

// AddRoute sends networks and domains, separated by commas, to a target:
// ActionDirect, ActionBlock or a tunnel. Domains win against networks, more
// specific ones against others, and routes against the rules of apps. For the
// same network or domain, the first route counts.
func (r *Rules) AddRoute(destinations, target string) error {
	if !knownTarget(target) {
		return errUnknownAction
	}
	list := routing.ParseList(destinations)
	if len(list.Bad) > 0 {
		return list.Bad[0].Err
	}
	for _, network := range list.Networks {
		r.routes.Add(network, target)
	}
	for _, domain := range list.Domains {
		r.routes.AddDomain(domain, target)
	}
	return nil
}

var errUnknownAction = errors.New("unknown action")

func knownTarget(target string) bool {
	switch target {
	case ActionDirect, ActionBlock, ActionTunnel:
		return true
	}
	_, ok := tunnelName(target)
	return ok
}

func tunnelName(target string) (string, bool) {
	name, ok := strings.CutPrefix(target, ActionTunnel+":")
	return name, ok && name != ""
}

// SetOthers sets the action for all apps without their own. The default is to
// use the selected tunnel, or to go direct without one.
func (r *Rules) SetOthers(action string) error {
	switch action {
	case ActionDefault, ActionDirect, ActionBlock:
		r.others = action
		return nil
	}
	return errUnknownAction
}

func (r *Rules) copy() *Rules {
	if r == nil {
		return NewRules()
	}
	c := *r
	c.apps = maps.Clone(r.apps)
	c.routes = r.routes.Clone()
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

func (e *Engine) decide(owner int, remote netip.Addr, domain string) (engine.Dialer, string) {
	return e.dialer(e.paths.decide(e.rules.Load(), owner, remote, domain))
}

// dialer turns a decision into action. The name tells tunnels apart, so that
// the engine notices when a connection should move to another one.
func (e *Engine) dialer(p path) (engine.Dialer, string) {
	switch p.route {
	case RouteDirect:
		return outbound.Direct{}, RouteDirect
	case RouteTunnel:
		if tunnel := e.tunnels[p.tunnel]; tunnel != nil {
			return tunnel, ActionTunnel + ":" + p.tunnel
		}
	}
	return blocked(p.reason), RouteBlocked
}

// dnsDialer reaches DNS servers. Rules for apps and protocols are about the
// traffic of apps, so they do not apply here.
type dnsDialer struct {
	e *Engine
	// tunnel is the one whose configuration names the server, if it is for a zone.
	tunnel string
}

func (d dnsDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	server, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	way, _ := d.e.dialer(d.e.paths.decideDNS(d.e.rules.Load(), d.tunnel, server.Addr()))
	return way.DialContext(ctx, network, address)
}
