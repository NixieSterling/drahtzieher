package capture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
)

type memoryFile struct {
	bytes.Buffer
	closed bool
	err    error
}

func (f *memoryFile) Write(b []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.Buffer.Write(b)
}
func (f *memoryFile) Close() error { f.closed = true; return nil }

var (
	packet4 = append([]byte{0x45}, make([]byte, 99)...)
	packet6 = append([]byte{0x60}, make([]byte, 199)...)
)

func start(t *testing.T, filter Filter, limit int64) (*Capture, *memoryFile) {
	t.Helper()
	f := &memoryFile{}
	c, err := Start(f, filter, limit)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

// lengths returns the length of each packet in a pcap file.
func lengths(t *testing.T, file []byte) []int {
	t.Helper()
	if binary.LittleEndian.Uint32(file) != 0xa1b2c3d4 || binary.LittleEndian.Uint32(file[20:]) != 101 {
		t.Fatalf("bad file header % x", file[:24])
	}
	var out []int
	for rest := file[24:]; len(rest) > 0; {
		n := int(binary.LittleEndian.Uint32(rest[8:]))
		out = append(out, n)
		rest = rest[16+n:]
	}
	return out
}

func TestFilter(t *testing.T) {
	for _, tc := range []struct {
		filter Filter
		want   []int
	}{{All, []int{100, 200}}, {IPv4, []int{100}}, {IPv6, []int{200}}} {
		c, f := start(t, tc.filter, 1<<20)
		for _, p := range [][]byte{packet4, packet6, nil, {0}} {
			c.Packet(p)
		}
		if err := c.Stop(); err != nil || !f.closed {
			t.Errorf("stop: %v, closed %v", err, f.closed)
		}
		got := lengths(t, f.Bytes())
		if len(got) != len(tc.want) || got[0] != tc.want[0] {
			t.Errorf("filter %d: got %v, want %v", tc.filter, got, tc.want)
		}
		if s := c.Status(); s.Size != int64(f.Len()) {
			t.Errorf("size = %d, file has %d", s.Size, f.Len())
		}
	}
}

func TestLimit(t *testing.T) {
	c, f := start(t, All, 24+2*116+50)
	for range 5 {
		c.Packet(packet4)
	}
	if s := c.Status(); s.IPv4 != 2 || !errors.Is(s.Err, ErrLimit) || !f.closed {
		t.Errorf("status = %+v, closed %v", s, f.closed)
	}
	if err := c.Stop(); err != nil {
		t.Error(err)
	}
	if got := lengths(t, f.Bytes()); len(got) != 2 {
		t.Errorf("packets = %v", got)
	}
}

func TestFullDiskEndsCapture(t *testing.T) {
	c, f := start(t, All, 1<<20)
	f.err = errors.New("no space")
	c.Packet(packet4)
	if s := c.Status(); s.Err == nil || !f.closed {
		t.Errorf("status = %+v", s)
	}
}

func TestConcurrentUse(t *testing.T) {
	c, f := start(t, All, 1<<20)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 200 {
				c.Packet(packet4)
				c.Packet(packet6)
			}
		})
	}
	wg.Wait()
	c.Stop()
	c.Packet(packet4)
	if got := lengths(t, f.Bytes()); len(got) != 1600 {
		t.Errorf("%d packets", len(got))
	}
}
