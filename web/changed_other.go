//go:build !js

package web

import "time"

// Only a browser has an HTTP cache that outlives the program (changed_js.go).
// Tests replace these.
var (
	noteChanged   = func(string) {}
	changedBefore = func() map[string]time.Duration { return nil }
)
