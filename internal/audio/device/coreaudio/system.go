//go:build darwin || linux

package coreaudio

import "time"

// system is what the driver asks of CoreAudio (system_darwin.go, and
// system_ios.go for a phone), so that the
// tests run all the rest on any machine. Its calls may take long, such as
// waiting for a Bluetooth device, and none is made with a lock held that a
// listener or a method of a stream takes.
type system interface {
	// devices lists the AudioObjectIDs of the devices.
	devices() ([]uint32, error)
	// find returns the device of a UID, 0 if there is none, and byDefault
	// the one the user chose.
	find(uid string) uint32
	byDefault(input bool) uint32
	// describe tells what a device is for one direction; a device without
	// channels in it has none.
	describe(id uint32, input bool) (hardware, error)
	// setBuffer asks for the frames of each cycle of the device in this
	// process and returns those it has.
	setBuffer(id, frames uint32) uint32
	// listen calls changed, on a thread of the system's, when the device, or
	// the list of devices and the default ones for object 0, change. changed
	// returns at once.
	listen(object uint32, changed func()) (stop func())
	// held tells that the system keeps the sound from this app for a while, as
	// a phone does during a call: the units do not run, and what started them
	// waits. yields counts the times that what the user started has to pause
	// (device.Config.Yields). The listeners of object 0 are told when they
	// change. Both answer at once. A Mac does neither.
	held() bool
	yields() uint64
	// wanted tells that the app starts a stream, which is a reason to take back
	// the sound that another one took for good. It answers at once.
	wanted()
	// open returns the unit of a stream, stopped.
	open(unitConfig) (unit, error)
	semaphore() semaphore
	// convert returns a converter of the rate.
	convert(from, to, channels int) (converter, error)
	// timeOf is the time of a host time (mach_absolute_time).
	timeOf(host uint64) time.Time
	// askMicrophone waits until the user lets the app capture. The error
	// wraps device.ErrPermission.
	askMicrophone() error
}

// hardware is a device in one direction.
type hardware struct {
	id        uint32 // its AudioObjectID, of this boot only
	uid, name string
	alive     bool
	rate      int // the nominal one
	channels  int
	stereo    [2]int   // the channels for left and right, from 0
	speakers  []uint32 // the AudioChannelLabel of each channel; may be nil
	// The frames of a cycle, and the least and the most it can have.
	buffer, bufferMin, bufferMax uint32
	// safety is the frames between the end of a cycle and the device, and
	// latency those from there to the speaker, or the microphone.
	safety, latency uint32
	// anyRate tells that a unit captures in the rate it is asked for.
	anyRate bool
	// heard tells that the host times of the cycles are those at the speaker, or
	// at the microphone, and that the unit counts by itself, in ring.lacks, the
	// cycles that the device skips. Before it knows a time it gives none.
	heard bool
}

// in is the device as an input of that rate sees it.
func (h hardware) in(rate int) hardware {
	if h.anyRate && h.rate > 0 && h.rate != rate {
		for _, n := range []*uint32{&h.buffer, &h.safety, &h.latency} {
			*n = uint32(int64(*n) * int64(rate) / int64(h.rate))
		}
		h.rate = rate
	}
	return h
}

// same tells whether a unit opened on h goes on as it is.
func (h *hardware) same(o *hardware) bool {
	if h.id != o.id || h.uid != o.uid || h.rate != o.rate || h.channels != o.channels || h.stereo != o.stereo || len(h.speakers) != len(o.speakers) {
		return false
	}
	for i, l := range h.speakers {
		if l != o.speakers[i] {
			return false
		}
	}
	return true
}

// unitConfig is a unit to open: an AUHAL that runs a ring's proc.
type unitConfig struct {
	device   uint32
	input    bool
	rate     int // of the samples in the ring
	channels int
	// routes maps the channels, as kAudioOutputUnitProperty_ChannelMap does:
	// for each channel of the destination (the device's, or the ring's for an
	// input) the one of the source, or -1.
	routes []int32
	frames uint32 // the most a cycle may have
	ring   *ring
}

type unit interface {
	start() error
	// stop returns when no more cycles start; one may still be ending.
	stop()
	// close frees the unit. The ring stays in memory for a while.
	close()
}

// semaphore wakes a stream's goroutine from its proc.
type semaphore interface {
	attach(*ring)
	wake()
	wait(time.Duration)
	close()
}

type converter interface {
	// convert takes all of src and returns what it has ready, which is valid
	// until the next call.
	convert(src []float32) ([]float32, error)
	reset()
	close()
}
