//go:build darwin

package darwin

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

// From signal.h. The signals of faults are not held, for Go makes panics of them, and
// macOS lets nobody hold two.
const (
	sigBlock   = 1                                                // SIG_BLOCK
	sigSetmask = 3                                                // SIG_SETMASK
	faults     = 1<<3 | 1<<4 | 1<<5 | 1<<7 | 1<<9 | 1<<10 | 1<<11 // SIGILL, TRAP, ABRT, FPE, BUS, SEGV, SYS
	never      = 1<<8 | 1<<16                                     // SIGKILL, SIGSTOP
	held       = ^uint32(faults | never)
)

var threadSigmask struct {
	once sync.Once
	set  func(how int32, set, old *uint32) int32 // nil if it is missing
}

// WithoutSignals calls f on a thread that takes no signals until f returns. It is for what
// waits for another process of the system and gives up when a signal interrupts the wait:
// Go sends SIGURG to its threads to stop them, most of all to free memory, and it may come
// just after a callback goes back to C. The AudioConverter of iOS 27 is so: while
// Go freed memory all the time it broke at one packet in 120, and so at none of 80,000.
func WithoutSignals(f func()) {
	s := &threadSigmask
	s.once.Do(func() {
		lib, err := purego.Dlopen(libSystem, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if _, err := purego.Dlsym(lib, "pthread_sigmask"); err == nil {
			purego.RegisterLibFunc(&s.set, lib, "pthread_sigmask")
		}
	})
	if s.set != nil {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		block, old := held, uint32(0)
		if s.set(sigBlock, &block, &old) == 0 {
			defer s.set(sigSetmask, &old, nil)
		}
	}
	f()
}
