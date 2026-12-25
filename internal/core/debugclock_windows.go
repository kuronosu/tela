package core

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Go's monotonic clock moves in ticks of 0.5 to 15.6 ms on Windows, so the
// frame meter and the profiler read QueryPerformanceCounter, whose ticks are
// of 100 ns.

var (
	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procQueryPerfCount  = kernel32.NewProc("QueryPerformanceCounter")
	procQueryPerfFreq   = kernel32.NewProc("QueryPerformanceFrequency")
	perfFrequency       = queryPerf(procQueryPerfFreq)
	debugEpochPerfCount = queryPerf(procQueryPerfCount)
)

// queryPerf returns what p writes. Neither function fails since Windows XP.
func queryPerf(p *windows.LazyProc) int64 {
	var v int64
	_, _, _ = p.Call(uintptr(unsafe.Pointer(&v)))
	return v
}

// defaultDebugClock is the time since the program started.
func defaultDebugClock() time.Duration {
	n := queryPerf(procQueryPerfCount) - debugEpochPerfCount
	// Whole seconds apart, so that the product does not overflow.
	return time.Duration(n/perfFrequency)*time.Second + time.Duration(n%perfFrequency)*time.Second/time.Duration(perfFrequency)
}
