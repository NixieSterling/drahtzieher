package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

// How long an app may take to finish what it has begun to send first.
const helloTimeout = 5 * time.Second

var (
	errNameNeeded = errors.New("the name of the server is needed")
	errUseTCP     = errors.New("refused, so that the app uses TCP, where the name of the server is visible")
)

func (e *Engine) usesDomains() bool {
	return e.cfg.UsesDomains != nil && e.cfg.UsesDomains()
}

// namedPort reports whether connections to dst begin with the name of the
// server, because they use TLS or HTTP.
func namedPort(dst netip.AddrPort) bool {
	return dst.Port() == 443 || dst.Port() == 80
}

// ambiguous reports whether the names of an address lead different ways.
func (e *Engine) ambiguous(c Connection, names []string) bool {
	if len(names) < 2 {
		return false
	}
	_, first := e.decide(c.Owner, c.Remote.Addr(), names[0])
	for _, name := range names[1:] {
		if _, way := e.decide(c.Owner, c.Remote.Addr(), name); way != first {
			return true
		}
	}
	return false
}

// redialByName reads the name of the server from the first data of the app. If
// it belongs to another way than the one of remote, it connects again, before
// any data has left the phone. remote is nil if the way was not clear so far.
//
// The returned local connection replays the data. After an error, both are closed.
func (e *Engine) redialByName(entry *entry, local, remote net.Conn, dst netip.AddrPort) (net.Conn, net.Conn, error) {
	fail := func(err error) (net.Conn, net.Conn, error) {
		local.Close()
		if remote != nil {
			remote.Close()
		}
		return nil, nil, err
	}
	entry.opened(func() { local.Close() })
	defer context.AfterFunc(e.ctx, func() { local.Close() })()

	var data []byte
	var name string
	buf := buffers.Get().(*[]byte)
	defer buffers.Put(buf)
	for more := true; more && len(data) < maxSniff; {
		n, err := local.Read(*buf)
		if len(data) == 0 && n > 0 {
			local.SetReadDeadline(time.Now().Add(helloTimeout))
		}
		data = append(data, (*buf)[:n]...)
		if len(data) == 0 && err != nil {
			return fail(err) // closed without having sent anything
		}
		name, more = serverName(data)
		if err != nil {
			break // the relay will see it again
		}
	}
	local.SetReadDeadline(time.Time{})

	if name != "" {
		entry.setDomain(name)
	}
	c, _ := entry.snapshot()
	way, route := e.decide(c.Owner, dst.Addr(), c.Domain)
	if remote == nil || route != c.Route {
		if remote != nil {
			remote.Close()
		}
		entry.setRoute(route)
		var err error
		if remote, err = way.DialContext(e.ctx, "tcp", dst.String()); err != nil {
			remote = nil
			return fail(err)
		}
	}
	return &replayConn{Conn: local, data: data}, remote, nil
}

// replayConn returns data before anything else that is read.
type replayConn struct {
	net.Conn
	data []byte
}

func (c *replayConn) Read(b []byte) (int, error) {
	if len(c.data) == 0 {
		return c.Conn.Read(b)
	}
	n := copy(b, c.data)
	c.data = c.data[n:]
	return n, nil
}

func (c *replayConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return c.Conn.Close()
}
