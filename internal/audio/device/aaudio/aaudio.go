//go:build android && cgobindings

// Package aaudio binds Android's AAudio (aaudio/AAudio.h, API 31) by name, for
// the driver (coreaudio/system_android.go). It is apart because a package with
// cgo bindings cannot have an assembly file.
package aaudio

import "C"

import (
	"fmt"
	"runtime"
	"unsafe"
)

//cgo:func createStreamBuilder C.AAudio_createStreamBuilder "libaaudio.so"
//cgo:func builderDirection C.AAudioStreamBuilder_setDirection "libaaudio.so"
//cgo:func builderFormat C.AAudioStreamBuilder_setFormat "libaaudio.so"
//cgo:func builderRate C.AAudioStreamBuilder_setSampleRate "libaaudio.so"
//cgo:func builderChannels C.AAudioStreamBuilder_setChannelCount "libaaudio.so"
//cgo:func builderMode C.AAudioStreamBuilder_setPerformanceMode "libaaudio.so"
//cgo:func builderOpen C.AAudioStreamBuilder_openStream "libaaudio.so"
//cgo:func builderDelete C.AAudioStreamBuilder_delete "libaaudio.so"
//cgo:func streamClose C.AAudioStream_close "libaaudio.so"
//cgo:func streamStart C.AAudioStream_requestStart "libaaudio.so"
//cgo:func streamStop C.AAudioStream_requestStop "libaaudio.so"
//cgo:func streamPause C.AAudioStream_requestPause "libaaudio.so"
//cgo:func streamWrite C.AAudioStream_write "libaaudio.so"
//cgo:func streamRead C.AAudioStream_read "libaaudio.so"
//cgo:func streamTimestamp C.AAudioStream_getTimestamp "libaaudio.so"
//cgo:func streamXRuns C.AAudioStream_getXRunCount "libaaudio.so"
//cgo:func streamSetBuffer C.AAudioStream_setBufferSizeInFrames "libaaudio.so"
//cgo:func streamBurst C.AAudioStream_getFramesPerBurst "libaaudio.so"
//cgo:func streamRate C.AAudioStream_getSampleRate "libaaudio.so"
//cgo:func streamChannels C.AAudioStream_getChannelCount "libaaudio.so"

func createStreamBuilder(b unsafe.Pointer) int32
func builderDirection(b unsafe.Pointer, v int32)
func builderFormat(b unsafe.Pointer, v int32)
func builderRate(b unsafe.Pointer, v int32)
func builderChannels(b unsafe.Pointer, v int32)
func builderMode(b unsafe.Pointer, v int32)
func builderOpen(b, s unsafe.Pointer) int32
func builderDelete(b unsafe.Pointer) int32
func streamClose(s unsafe.Pointer) int32
func streamStart(s unsafe.Pointer) int32
func streamStop(s unsafe.Pointer) int32
func streamPause(s unsafe.Pointer) int32
func streamWrite(s, samples unsafe.Pointer, frames int32, timeout int64) int32
func streamRead(s, samples unsafe.Pointer, frames int32, timeout int64) int32
func streamTimestamp(s unsafe.Pointer, clock int32, frame, at unsafe.Pointer) int32
func streamXRuns(s unsafe.Pointer) int32
func streamSetBuffer(s unsafe.Pointer, frames int32) int32
func streamBurst(s unsafe.Pointer) int32
func streamRate(s unsafe.Pointer) int32
func streamChannels(s unsafe.Pointer) int32

const (
	formatFloat    = 2  // AAUDIO_FORMAT_PCM_FLOAT
	modeLowLatency = 12 // AAUDIO_PERFORMANCE_MODE_LOW_LATENCY
	clockMonotonic = 1  // CLOCK_MONOTONIC
)

// Error is a negative aaudio_result_t.
type Error int32

const (
	Disconnected Error = -899 // the sound goes to another device now
	noService    Error = -881
)

func (e Error) Error() string {
	switch e {
	case Disconnected:
		return "AAudio: the device was disconnected"
	case noService:
		return "AAudio: the audio service does not answer"
	}
	return fmt.Sprintf("AAudio: error %d", int32(e))
}

func check(r int32) error {
	if r < 0 {
		return Error(r)
	}
	return nil
}

// Stream is an AAudioStream of float samples on the default device. Android
// says what of it may be called from several threads: here one at a time does.
type Stream struct {
	s              unsafe.Pointer
	Rate, Channels int
	Burst          int // the frames that the device takes at once
}

// Open opens a stream that shares the device, with the lowest latency there
// is. A rate or channels of 0 are the device's own.
func Open(input bool, rate, channels int) (*Stream, error) {
	// The addresses of what C fills in must not be on a stack that moves.
	box := new([2]unsafe.Pointer)
	if err := check(createStreamBuilder(unsafe.Pointer(&box[0]))); err != nil {
		return nil, err
	}
	b := box[0]
	defer builderDelete(b)
	direction := int32(0) // AAUDIO_DIRECTION_OUTPUT; INPUT is 1
	if input {
		direction = 1
	}
	builderDirection(b, direction)
	builderFormat(b, formatFloat)
	builderMode(b, modeLowLatency)
	if rate > 0 {
		builderRate(b, int32(rate))
	}
	if channels > 0 {
		builderChannels(b, int32(channels))
	}
	if err := check(builderOpen(b, unsafe.Pointer(&box[1]))); err != nil {
		return nil, err
	}
	s := &Stream{s: box[1]}
	s.Rate, s.Channels, s.Burst = int(streamRate(s.s)), int(streamChannels(s.s)), int(streamBurst(s.s))
	return s, nil
}

func (s *Stream) Start() error { return check(streamStart(s.s)) }

// Stop ends the capture. Pause silences an output, which keeps what it has and
// goes on with it after Start.
func (s *Stream) Stop() error  { return check(streamStop(s.s)) }
func (s *Stream) Pause() error { return check(streamPause(s.s)) }

func (s *Stream) Close() { streamClose(s.s) }

const second = 1e9

// Write waits until all the samples have room, or for a second.
func (s *Stream) Write(samples []float32) (frames int, err error) {
	n := streamWrite(s.s, unsafe.Pointer(&samples[0]), int32(len(samples)/s.Channels), second)
	runtime.KeepAlive(samples)
	return int(max(n, 0)), check(n)
}

// Read waits until samples is full, or for a second.
func (s *Stream) Read(samples []float32) (frames int, err error) {
	n := streamRead(s.s, unsafe.Pointer(&samples[0]), int32(len(samples)/s.Channels), second)
	runtime.KeepAlive(samples)
	return int(max(n, 0)), check(n)
}

// Timestamp is a frame, counted since the stream was opened, and the
// CLOCK_MONOTONIC at which it was heard or captured.
func (s *Stream) Timestamp() (frame, at int64, ok bool) {
	box := new([2]int64)
	r := streamTimestamp(s.s, clockMonotonic, unsafe.Pointer(&box[0]), unsafe.Pointer(&box[1]))
	return box[0], box[1], r >= 0
}

// XRuns counts the times that the device lacked samples, or had no room.
func (s *Stream) XRuns() int { return int(max(streamXRuns(s.s), 0)) }

// SetBuffer sets how many frames may wait in the stream.
func (s *Stream) SetBuffer(frames int) { streamSetBuffer(s.s, int32(frames)) }
