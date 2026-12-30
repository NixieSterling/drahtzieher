package engine

import (
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// maxConnections limits the memory of the log. The oldest entries go first.
const maxConnections = 1000

// maxNames limits how many names are remembered for an address.
const maxNames = 16

// UnknownOwner means Android could not tell which app opened a connection.
const UnknownOwner = -1

// State is the phase a connection is in.
type State int

const (
	Connecting State = iota
	Open
	Closed
	Failed
)

// Connection is a snapshot of one connection for display.
type Connection struct {
	ID       int64
	Protocol string // TCP, UDP or DNS
	Owner    int    // UID of the app, or UnknownOwner
	Domain   string // empty if unknown
	Remote   netip.AddrPort
	Route    string
	State    State
	// Err is the reason if State is Failed.
	Err            string
	Started, Ended time.Time
	Sent, Received int64
}

// entry is a connection in the log. The log's mutex protects info.
type entry struct {
	log            *connectionLog
	info           Connection
	sent, received atomic.Int64
	owned          chan struct{} // closed once the owner has been looked up
	hangUp         func()        // ends the connection, nil unless it is open
}

// connectionLog remembers recent connections, in memory only.
type connectionLog struct {
	mu      sync.Mutex
	nextID  int64
	entries []*entry                // oldest first
	names   map[netip.Addr][]string // the latest first
}

func newConnectionLog() *connectionLog {
	return &connectionLog{names: map[netip.Addr][]string{}}
}

func (l *connectionLog) add(protocol string, remote netip.AddrPort) *entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= maxConnections {
		l.evict()
	}
	l.nextID++
	e := &entry{log: l, owned: make(chan struct{}), info: Connection{
		ID: l.nextID, Protocol: protocol, Owner: UnknownOwner, Remote: remote, Started: time.Now(),
	}}
	if names := l.names[remote.Addr()]; len(names) > 0 {
		e.info.Domain = names[0]
	}
	l.entries = append(l.entries, e)
	return e
}

// evict drops the oldest tenth, but keeps connections that are still in use.
func (l *connectionLog) evict() {
	drop := maxConnections / 10
	kept := l.entries[:0]
	for _, e := range l.entries {
		if drop > 0 && e.info.State >= Closed {
			drop--
			continue
		}
		kept = append(kept, e)
	}
	// With nothing but open connections, the oldest have to go anyway.
	if len(kept) >= maxConnections {
		kept = append(kept[:0], kept[drop:]...)
	}
	clear(l.entries[len(kept):])
	l.entries = kept
}

// latest returns up to limit connections, newest first.
func (l *connectionLog) latest(limit int) []Connection {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := min(limit, len(l.entries))
	out := make([]Connection, 0, n)
	for i := len(l.entries) - 1; len(out) < n; i-- {
		e := l.entries[i]
		c := e.info
		c.Sent, c.Received = e.sent.Load(), e.received.Load()
		out = append(out, c)
	}
	return out
}

// open returns the connections that are in use.
func (l *connectionLog) open() []*entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*entry
	for _, e := range l.entries {
		if e.hangUp != nil {
			out = append(out, e)
		}
	}
	return out
}

// learnNames remembers which name led to which address. Apps connect to
// addresses, so this is often the only hint at the name.
func (l *connectionLog) learnNames(name string, addrs []netip.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.names) > 4096 {
		clear(l.names)
	}
	for _, addr := range addrs {
		// Always a new slice, because namesOf hands them out.
		names := []string{name}
		for _, old := range l.names[addr] {
			if old != name && len(names) < maxNames {
				names = append(names, old)
			}
		}
		l.names[addr] = names
	}
}

// namesOf returns the names that led to addr, the latest first. Large providers
// serve many names from the same address.
func (l *connectionLog) namesOf(addr netip.Addr) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.names[addr]
}

func (e *entry) update(change func(*Connection)) {
	e.log.mu.Lock()
	defer e.log.mu.Unlock()
	change(&e.info)
}

func (e *entry) setOwner(uid int)      { e.update(func(c *Connection) { c.Owner = uid }) }
func (e *entry) setDomain(name string) { e.update(func(c *Connection) { c.Domain = name }) }
func (e *entry) setRoute(name string)  { e.update(func(c *Connection) { c.Route = name }) }

func (e *entry) snapshot() (Connection, func()) {
	e.log.mu.Lock()
	defer e.log.mu.Unlock()
	return e.info, e.hangUp
}

func (e *entry) opened(hangUp func()) {
	e.update(func(c *Connection) { c.State, e.hangUp = Open, hangUp })
}

func (e *entry) ended() {
	e.update(func(c *Connection) { c.State, c.Ended, e.hangUp = Closed, time.Now(), nil })
}

func (e *entry) failed(err error) {
	e.update(func(c *Connection) { c.State, c.Err, c.Ended, e.hangUp = Failed, reason(err), time.Now(), nil })
}

// awaitOwner waits for the owner. The rules need it, and Android only knows it
// while the connection exists.
func (e *entry) awaitOwner() {
	select {
	case <-e.owned:
	case <-time.After(time.Second):
	}
}

// reason shortens an error to its cause, such as "connection refused".
func reason(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno.Error()
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "no answer"
	}
	return err.Error()
}
