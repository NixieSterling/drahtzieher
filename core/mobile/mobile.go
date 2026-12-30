// Package mobile is the interface between the Android app and the Go core.
//
// gomobile generates Java classes from it, so only simple types are allowed
// here; the actual work belongs in separate packages.
package mobile

const version = "0.1.0"

// Version returns the version of the network core.
func Version() string {
	return version
}
