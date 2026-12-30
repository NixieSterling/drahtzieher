package mobile

import (
	"os"

	"github.com/NixieSterling/drahtzieher/core/capture"
)

// Capture records packets in a pcap file.
type Capture struct {
	capture *capture.Capture
}

// CaptureStatus describes a capture.
type CaptureStatus struct {
	// PacketsV4 and PacketsV6 count the recorded packets.
	PacketsV4 int64
	PacketsV6 int64
	// Size is the size of the file in bytes.
	Size int64
	// Full means the capture ended because the file reached its limit.
	Full bool
	// Error is set if the capture ended because of a problem.
	Error string
}

// StartCapture creates a pcap file. ipVersion is 4, 6, or 0 for both. Nothing is
// recorded until the capture is passed to Engine.SetCapture.
func StartCapture(path string, ipVersion int32, limit int64) (*Capture, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	c, err := capture.Start(file, capture.Filter(ipVersion), limit)
	if err != nil {
		return nil, err
	}
	return &Capture{capture: c}, nil
}

// Status returns the current state.
func (c *Capture) Status() *CaptureStatus {
	s := c.capture.Status()
	status := &CaptureStatus{PacketsV4: s.IPv4, PacketsV6: s.IPv6, Size: s.Size}
	if s.Err == capture.ErrLimit {
		status.Full = true
	} else if s.Err != nil {
		status.Error = s.Err.Error()
	}
	return status
}

// Stop completes the file.
func (c *Capture) Stop() error {
	return c.capture.Stop()
}

// SetCapture records all packets from now on, or none if c is nil. The same
// capture can continue in another engine.
func (e *Engine) SetCapture(c *Capture) {
	if c == nil {
		e.engine.SetTap(nil)
		return
	}
	e.engine.SetTap(c.capture.Packet)
}
