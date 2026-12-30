// Package outbound contains the ways a connection can leave the phone.
package outbound

import (
	"context"
	"net"
	"time"
)

// Direct sends connections straight to the current network.
//
// It relies on the VPN service excluding this app from the VPN. Otherwise its
// sockets would be routed back into the engine and loop forever.
type Direct struct{}

// DialContext connects to address, which must be an IP address with a port.
func (Direct) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second}
	return d.DialContext(ctx, network, address)
}
