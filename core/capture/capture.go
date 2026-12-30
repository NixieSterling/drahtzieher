// Package capture records packets in the pcap format, which Wireshark and
// tcpdump can read.
package capture

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"
)

const (
	fileHeaderSize   = 24
	packetHeaderSize = 16
	maxPacketSize    = 65535
	linkTypeRaw      = 101 // packets start with the IP header
	// At most this much is lost if the app gets killed.
	flushInterval = time.Second
)

// ErrLimit means the capture ended because the file reached its maximum size.
var ErrLimit = errors.New("size limit reached")

// Filter selects packets by IP version.
type Filter int

const (
	All  Filter = 0
	IPv4 Filter = 4
	IPv6 Filter = 6
)

// Status describes a capture.
type Status struct {
	IPv4, IPv6 int64 // recorded packets
	Size       int64 // bytes in the file
	// Err is set if the capture ended by itself.
	Err error
}

// Capture writes packets to a file until it is stopped or full.
type Capture struct {
	filter Filter
	limit  int64

	mu      sync.Mutex
	file    io.WriteCloser
	out     *bufio.Writer
	flushed time.Time
	closed  bool
	status  Status
}

// Start begins a capture. It owns file and closes it at the end. The file never
// grows beyond limit bytes.
func Start(file io.WriteCloser, filter Filter, limit int64) (*Capture, error) {
	c := &Capture{filter: filter, limit: limit, file: file, out: bufio.NewWriterSize(file, 64*1024)}
	var h [fileHeaderSize]byte
	binary.LittleEndian.PutUint32(h[0:], 0xa1b2c3d4) // times in microseconds
	binary.LittleEndian.PutUint16(h[4:], 2)          // format version 2.4
	binary.LittleEndian.PutUint16(h[6:], 4)
	binary.LittleEndian.PutUint32(h[16:], maxPacketSize)
	binary.LittleEndian.PutUint32(h[20:], linkTypeRaw)
	c.out.Write(h[:])
	if err := c.out.Flush(); err != nil {
		file.Close()
		return nil, err
	}
	c.status.Size = fileHeaderSize
	return c, nil
}

// Packet records one IP packet. It may be called from several goroutines.
func (c *Capture) Packet(packet []byte) {
	if len(packet) == 0 || len(packet) > maxPacketSize {
		return
	}
	version := Filter(packet[0] >> 4)
	if version != IPv4 && version != IPv6 || c.filter != All && c.filter != version {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	size := int64(packetHeaderSize + len(packet))
	if c.status.Size+size > c.limit {
		c.close(ErrLimit)
		return
	}
	now := time.Now()
	var h [packetHeaderSize]byte
	binary.LittleEndian.PutUint32(h[0:], uint32(now.Unix()))
	binary.LittleEndian.PutUint32(h[4:], uint32(now.Nanosecond()/1000))
	binary.LittleEndian.PutUint32(h[8:], uint32(len(packet)))
	binary.LittleEndian.PutUint32(h[12:], uint32(len(packet)))
	c.out.Write(h[:])
	// The writer remembers its first error, so checking the last call is enough.
	_, err := c.out.Write(packet)
	if err == nil && now.Sub(c.flushed) > flushInterval {
		c.flushed = now
		err = c.out.Flush()
	}
	if err != nil {
		c.close(err)
		return
	}
	c.status.Size += size
	if version == IPv4 {
		c.status.IPv4++
	} else {
		c.status.IPv6++
	}
}

// Status returns the current state.
func (c *Capture) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Stop ends the capture and completes the file.
func (c *Capture) Stop() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.close(nil)
	}
	if errors.Is(c.status.Err, ErrLimit) {
		return nil
	}
	return c.status.Err
}

func (c *Capture) close(reason error) {
	c.closed = true
	flushErr := c.out.Flush()
	closeErr := c.file.Close()
	if reason == nil {
		reason = errors.Join(flushErr, closeErr)
	}
	c.status.Err = reason
}
