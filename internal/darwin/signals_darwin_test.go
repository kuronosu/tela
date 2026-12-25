//go:build darwin

package darwin

import (
	"runtime"
	"testing"
)

// The signals are held within WithoutSignals, one within another too, and come back.
func TestWithoutSignals(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mask := func() (now uint32) {
		if code := threadSigmask.set(sigBlock, nil, &now); code != 0 {
			t.Fatalf("pthread_sigmask: %d", code)
		}
		return now
	}
	WithoutSignals(func() {}) // binds it
	before := mask()
	WithoutSignals(func() {
		if got := mask(); got&held != held {
			t.Errorf("the mask is %032b, want %032b", got, held)
		}
		WithoutSignals(func() {})
		if got := mask(); got&held != held {
			t.Errorf("after one within it the mask is %032b", got)
		}
	})
	if got := mask(); got != before {
		t.Errorf("after it the mask is %032b, it was %032b", got, before)
	}
}
