package avf

import (
	"errors"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

// system is what the driver asks of macOS. The tests have one with cameras of their
// own, on every system. An error of macOS' is a *failure or a *privacy.Refusal.
type system interface {
	// allow returns when the app may use the cameras. It may wait for the user.
	allow() error
	// cameras lists them.
	cameras() ([]camera, error)
	// follow has macOS call changed, on any thread, whenever a camera comes or goes. It
	// is called once.
	follow(changed func())
	// open returns a camera, which is off.
	open(id string) (source, error)
}

// camera is one that is connected.
type camera struct {
	device.Info
	builtIn bool // the type is that of the Mac's own, which an iPhone has too
	phone   bool // an iPhone (Continuity Camera)
	closed  bool // it gives nothing, as that of a laptop whose lid is closed
}

// source is a camera that was opened. Its methods may block, and are called one at a
// time.
type source interface {
	// formats lists what the camera has.
	formats() []format
	// start turns it on, light included, and waits for it. What comes goes to the sink.
	start(c choice, to sink) error
	// stop turns it off, light included, and waits for it; then it frees it. The sink may
	// still get what was on its way.
	stop()
}

// errSilent is what start returns when the camera does not run, and macOS tells the
// sink why.
var errSilent = errors.New("the camera does not start")

// sink gets what comes of a camera, on threads of the system.
type sink interface {
	// picture gives one, whose memory is the system's again after it, or why it cannot
	// be read. The camera drops those that come meanwhile.
	picture(p *convert.Picture, err error)
	// failed tells that the camera ended by itself. It does not wait.
	failed(err error)
	// halted tells that macOS stopped the camera, maybe for a moment. It does not wait.
	halted()
}

// format is an AVCaptureDeviceFormat.
type format struct {
	kind          uint32 // four characters: a CMPixelFormatType or a CMVideoCodecType
	width, height int
	rates         []rates
}

// rates is an AVFrameRateRange. A USB camera has one of a single rate for each, such as
// 30.00003, and the Mac's own often one from 1 to 30.
type rates struct{ low, high float64 }

// choice is how a camera is started.
type choice struct {
	format, rates int     // their indexes
	rate          float64 // within them
	width, height int
	pixels        uint32 // the pixels to ask for, of those of pixelsOf
}

// The pixels that Tela reads (CVPixelBuffer.h).
const (
	videoRange = '4'<<24 | '2'<<16 | '0'<<8 | 'v' // kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
	fullRange  = '4'<<24 | '2'<<16 | '0'<<8 | 'f'
	yuvs       = 'y'<<24 | 'u'<<16 | 'v'<<8 | 's' // kCVPixelFormatType_422YpCbCr8_yuvs
	twoVuy     = '2'<<24 | 'v'<<16 | 'u'<<8 | 'y' // kCVPixelFormatType_422YpCbCr8
)

// pixelsOf returns the pixels to ask for with a format, and what they cost. macOS
// decodes a JPEG, and converts what else a camera has: BGRA, as many virtual ones, or
// 10 bits.
func pixelsOf(kind uint32) (uint32, convert.Format) {
	switch kind {
	case videoRange, fullRange:
		return kind, convert.NV12
	case yuvs:
		return kind, convert.YUYV
	case twoVuy:
		return kind, convert.UYVY
	}
	return videoRange, convert.MJPEG
}

// choose returns what is nearest to a wish. It is false if there is nothing.
func choose(list []format, wish convert.Mode) (choice, bool) {
	var modes []convert.Mode
	var all []choice
	for i, f := range list {
		if f.width <= 0 || f.height <= 0 {
			continue
		}
		pixels, cost := pixelsOf(f.kind)
		for j, r := range f.rates {
			rate := min(max(wish.Rate, r.low), r.high)
			modes = append(modes, convert.Mode{Format: cost, Width: f.width, Height: f.height, Rate: rate})
			all = append(all, choice{format: i, rates: j, rate: rate, width: f.width, height: f.height, pixels: pixels})
		}
	}
	i := convert.Nearest(modes, wish)
	if i < 0 {
		return choice{}, false
	}
	return all[i], true
}

// available returns the pixels to ask an output for, which refuses others with an
// exception: those of the choice if it has them. It is 0 if it has none that Tela reads.
func (c choice) available(has []uint32) uint32 {
	for _, want := range []uint32{c.pixels, videoRange, twoVuy, yuvs, fullRange} {
		for _, h := range has {
			if h == want {
				return want
			}
		}
	}
	return 0
}

// The end of the range whose duration a rate has.
const (
	atHigh  = iota // minFrameDuration
	atLow          // maxFrameDuration
	between        // one of its own: durationOf
)

// end returns where a rate is in its range. macOS takes no duration out of the range,
// by whatever it is, so at an end it gets the range's own.
func (r rates) end(rate float64) int {
	const near = 0.01
	switch {
	case rate >= r.high-near:
		return atHigh
	case rate <= r.low+near:
		return atLow
	}
	return between
}

// cmTime is a CMTime (CMTime.h).
type cmTime struct {
	value int64
	scale int32
	flags uint32 // 1 is valid
	epoch int64
}

// durationOf is that of a picture at a rate, to a thousandth of it.
func durationOf(rate float64) cmTime {
	return cmTime{value: 1000, scale: int32(1000*rate + 0.5), flags: 1}
}
