//go:build !windows

package core

import "time"

// debugEpoch is the zero of the default overlay work clock.
var debugEpoch = time.Now()

// defaultDebugClock is the time since the program started.
func defaultDebugClock() time.Duration { return time.Since(debugEpoch) }
