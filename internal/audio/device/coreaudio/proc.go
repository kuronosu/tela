//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

// The AURenderCallbacks of the units (AUComponent.h), in proc_*.s:
//
//	OSStatus proc(void *inRefCon, AudioUnitRenderActionFlags *ioActionFlags,
//	              const AudioTimeStamp *inTimeStamp, UInt32 inBusNumber,
//	              UInt32 inNumberFrames, AudioBufferList *ioData)
//
// inRefCon is the *ring. They follow the C calling convention, which is the
// same on Linux, where the tests run them too (call).
var (
	outputProcAddr uintptr
	inputProcAddr  uintptr
)

// Offsets in an AudioTimeStamp (CoreAudioBaseTypes.h): mSampleTime 0,
// mHostTime 8, mRateScalar 16, mWordClockTime 24, mSMPTETime 32 (24 bytes),
// mFlags 56, mReserved 60.
type timeStamp struct {
	sampleTime float64
	hostTime   uint64
	rateScalar float64
	wordClock  uint64
	smpte      [24]byte
	flags      uint32
	_          uint32
}

// For the tests, in call_*.s: call calls a C function of six arguments, and
// the others are the addresses of C functions that stand for the system's.
// fakeSignal adds 1 to the uint64 of its argument. fakeRender, the unit of
// which is a *fakeInput, gives the numbers that follow next.
func call(fn uintptr, args *[6]uintptr) uintptr

var fakeSignalAddr, fakeRenderAddr uintptr

type fakeInput struct {
	next   uint64 // the last value given
	status uint64 // what to return; nothing is given unless it is 0
	calls  uint64
	bus    uint64
}
