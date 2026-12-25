// Package auto opens the gamepad driver of the system.
package auto

import "github.com/kuronosu/tela/internal/gamepad"

// Open returns the driver, which tells sink, or nil on a system without one.
func Open(sink gamepad.Sink) gamepad.Driver { return open(sink) }
