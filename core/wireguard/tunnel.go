package wireguard

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
)

const (
	dialTimeout = 15 * time.Second
	// How often to check whether a server has to be looked up again.
	checkInterval = 20 * time.Second
	// The same while a server is unknown or has never answered. The pause
	// doubles each time to save power.
	minRetry = 5 * time.Second
	maxRetry = time.Minute
	// WireGuard renews its keys every two minutes while data flows, so an
	// older handshake means the server does not answer.
	staleHandshake = 3 * time.Minute
)

// Status describes the contact with the servers.
type Status struct {
	// LastHandshake is zero if there has not been any contact yet.
	LastHandshake  time.Time
	Sent, Received int64
	// Waiting means a server has not answered yet, or has stopped answering.
	Waiting bool
	// NotFound means the name of a server could not be looked up.
	NotFound bool
	// Refused means the outer tunnel does not accept the address of the server.
	Refused bool
}

// Tunnel is a running WireGuard tunnel.
type Tunnel struct {
	cfg   *Config
	outer *Outer // nil if the server is reached directly
	net   *netDevice
	dev   *device.Device

	ctx              context.Context
	cancel           context.CancelFunc
	wake             chan struct{}
	loop             sync.WaitGroup
	silent, notFound atomic.Bool
	refused          atomic.Bool
	found            chan struct{} // closed once the address of a server is known
}

// Start sets up the tunnel. It does not wait for the servers: until they
// answer, connections through the tunnel fail.
//
// With outer, the servers are only contacted through that tunnel. It must be
// closed after this one.
func Start(cfg *Config, outer *Outer) (*Tunnel, error) {
	mtu, transport := cfg.MTU, conn.Bind(nil)
	if outer == nil {
		transport = conn.NewDefaultBind()
	} else {
		mtu, transport = outer.mtuInside(cfg.MTU), &bind{outer: outer.Tunnel}
	}
	netDev, err := newNetDevice(cfg.Addresses, mtu)
	if err != nil {
		return nil, err
	}
	logger := &device.Logger{
		Verbosef: device.DiscardLogf,
		Errorf:   func(format string, args ...any) { log.Printf("wireguard: "+format, args...) },
	}
	t := &Tunnel{
		cfg:   cfg,
		outer: outer,
		net:   netDev,
		dev:   device.NewDevice(netDev, transport, logger),
		wake:  make(chan struct{}, 1),
		found: make(chan struct{}),
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	if err := t.dev.IpcSet(cfg.deviceSettings()); err != nil {
		t.Close()
		return nil, fmt.Errorf("configure WireGuard: %w", err)
	}
	if err := t.dev.Up(); err != nil {
		t.Close()
		return nil, fmt.Errorf("start WireGuard: %w", err)
	}
	t.loop.Go(t.followServers)
	return t, nil
}

// deviceSettings translates the configuration for wireguard-go. Endpoints are
// missing, because host names have to be looked up first.
func (c *Config) deviceSettings() string {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", c.PrivateKey.hex())
	for _, p := range c.Peers {
		fmt.Fprintf(&b, "public_key=%s\n", p.PublicKey.hex())
		if p.PresharedKey != (Key{}) {
			fmt.Fprintf(&b, "preshared_key=%s\n", p.PresharedKey.hex())
		}
		fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", p.Keepalive)
		for _, prefix := range p.AllowedIPs {
			fmt.Fprintf(&b, "allowed_ip=%s\n", prefix)
		}
	}
	return b.String()
}

// DialContext connects to address through the tunnel. It refuses addresses that
// WireGuard would not send to any server.
func (t *Tunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dst, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	if !t.cfg.Accepts(dst.Addr()) {
		return nil, errNotAccepted
	}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	// Data for a server without an address would make WireGuard try a handshake
	// in vain, and it only tries again five seconds later.
	select {
	case <-t.found:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.ctx.Done():
		return nil, net.ErrClosed
	}
	return t.net.dial(ctx, network, dst)
}

// NetworkChanged makes the tunnel reconnect over the new network.
func (t *Tunnel) NetworkChanged() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Status returns the most recent handshake and the total traffic.
func (t *Tunnel) Status() Status {
	var s Status
	for _, p := range t.peerStatus() {
		if p.LastHandshake.After(s.LastHandshake) {
			s.LastHandshake = p.LastHandshake
		}
		s.Sent += p.Sent
		s.Received += p.Received
	}
	s.Waiting = s.LastHandshake.IsZero() || t.silent.Load() && time.Since(s.LastHandshake) > staleHandshake
	s.Refused = t.refused.Load()
	s.NotFound = t.notFound.Load() && !s.Refused
	return s
}

// Close ends the tunnel and all connections in it.
func (t *Tunnel) Close() {
	t.cancel()
	t.loop.Wait()
	t.net.Close()
	t.dev.Close()
}

// followServers looks up the servers and keeps their addresses current. That
// matters for servers at home, whose address may change every day.
func (t *Tunnel) followServers() {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	attempts := make([]int, len(t.cfg.Peers))
	found := make([]bool, len(t.cfg.Peers))
	announce := sync.OnceFunc(func() { close(t.found) })
	sentBefore := make([]int64, len(t.cfg.Peers))
	networkChanged := false
	pause := minRetry
	for {
		status := t.peerStatus()
		missing, anySilent, unanswered := false, false, false
		for i, p := range t.cfg.Peers {
			s := status[p.PublicKey]
			// Before the first answer, always try the next address: packets to
			// an unreachable one, such as IPv6 in an IPv4 network, do not even
			// count as sent.
			never := s.LastHandshake.IsZero()
			silent := never || s.Sent > sentBefore[i] && time.Since(s.LastHandshake) > staleHandshake
			unanswered = unanswered || never
			sentBefore[i] = s.Sent
			anySilent = anySilent || silent
			if !found[i] || silent || networkChanged {
				if t.updateEndpoint(p, attempts[i]) {
					found[i] = true
					announce()
					t.contact(p)
				}
				attempts[i]++
			}
			missing = missing || !found[i]
		}
		networkChanged = false
		t.silent.Store(anySilent)
		t.notFound.Store(missing)

		var retry <-chan time.Time
		if unanswered {
			retry = time.After(pause)
			pause = min(2*pause, maxRetry)
		}
		select {
		case <-t.ctx.Done():
			return
		case <-t.wake:
			networkChanged = true
			pause = minRetry
			if err := t.dev.BindUpdate(); err != nil {
				log.Printf("wireguard: reopen socket: %v", err)
			}
		case <-retry:
		case <-ticker.C:
		}
		if networkChanged {
			t.dev.SendKeepalivesToPeersWithCurrentKeypair()
		}
	}
}

// contact makes WireGuard greet the server. It would otherwise wait for the
// first data, and until then nobody could tell whether the tunnel works.
func (t *Tunnel) contact(p Peer) {
	if peer := t.dev.LookupPeer(device.NoisePublicKey(p.PublicKey)); peer != nil {
		peer.SendKeepalive()
	}
}

func (t *Tunnel) updateEndpoint(p Peer, attempt int) bool {
	endpoint, err := t.resolve(p.Endpoint, attempt)
	t.refused.Store(errors.Is(err, errNotAccepted))
	if err != nil {
		return false
	}
	return t.dev.IpcSet(fmt.Sprintf("public_key=%s\nupdate_only=true\nendpoint=%s\n", p.PublicKey.hex(), endpoint)) == nil
}

// resolve looks up a server. If it has several addresses, for example IPv4 and
// IPv6, each attempt picks the next one.
func (t *Tunnel) resolve(endpoint string, attempt int) (netip.AddrPort, error) {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return netip.AddrPort{}, err
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, err
	}
	ctx, cancel := context.WithTimeout(t.ctx, 10*time.Second)
	defer cancel()
	var addrs []netip.Addr
	if t.outer != nil {
		addrs, err = t.outer.lookup(ctx, host)
	} else {
		addrs, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	if err != nil {
		return netip.AddrPort{}, err
	}
	if len(addrs) == 0 {
		return netip.AddrPort{}, fmt.Errorf("no address for server")
	}
	return netip.AddrPortFrom(addrs[attempt%len(addrs)].Unmap(), uint16(number)), nil
}

func (t *Tunnel) peerStatus() map[Key]Status {
	settings, err := t.dev.IpcGet()
	if err != nil {
		return nil
	}
	return parseStatus(settings)
}

func parseStatus(settings string) map[Key]Status {
	peers := map[Key]Status{}
	var current Key
	for line := range strings.Lines(settings) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if name == "public_key" {
			hex.Decode(current[:], []byte(value))
			peers[current] = Status{}
			continue
		}
		s := peers[current]
		number, _ := strconv.ParseInt(value, 10, 64)
		switch name {
		case "last_handshake_time_sec":
			if number > 0 {
				s.LastHandshake = time.Unix(number, 0)
			}
		case "tx_bytes":
			s.Sent = number
		case "rx_bytes":
			s.Received = number
		default:
			continue
		}
		peers[current] = s
	}
	return peers
}
