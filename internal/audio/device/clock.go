package device

import (
	"fmt"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Resolve checks the configuration and returns the format of the stream: the
// zero fields of c.Format are taken from dev, the device's own format. Every
// driver opens its streams with it.
func (c *Config) Resolve(dev pcm.Format) (pcm.Format, error) {
	if c.Process == nil {
		return pcm.Format{}, fmt.Errorf("audio stream %q: Config.Process is nil", c.Name)
	}
	f := c.Format
	if f.Rate == 0 {
		f.Rate = dev.Rate
	}
	if f.Channels == 0 {
		// An interface with more channels than a format can have is played
		// in stereo: the system puts it on the first two.
		f.Channels = dev.Channels
		if f.Channels > pcm.MaxChannels {
			f.Channels = 2
		}
	}
	return f, f.Check()
}

// Clock turns what a device reports now and then, with jitter, into the
// position of a stream ([Stream].Position): it runs at the stream's rate
// between two reports, never goes back, and never passes the frames the
// stream has given. Drivers share it. The stream's lock guards it.
type Clock struct {
	format pcm.Format
	limit  int64
	last   int64 // the highest position told
	known  bool  // a report arrived, ever

	cur line
	// After Jump, until the device hears the frame jump, the position goes
	// on over old, the line of before. fresh is set by the first report of
	// after it.
	jumping, fresh bool
	old            line
	jump           int64
	// What Cut took back: past are the frames of the cuts that were heard, and
	// cuts are those to come, in order. told is the highest position returned.
	past, told int64
	cuts       []cut
}

// cut is n frames that were given and taken back before the frame at.
type cut struct{ at, n int64 }

// line is a position that runs, or not, from a report on.
type line struct {
	frame int64
	at    time.Time
	run   bool
}

// NewClock returns the clock of a stream of the given rate.
func NewClock(rate int) Clock {
	return Clock{format: pcm.Format{Rate: rate, Channels: 1}, limit: math.MaxInt64}
}

func (c *Clock) value(l line, t time.Time) int64 {
	if !l.run {
		return l.frame
	}
	if d := t.Sub(l.at); d >= 0 {
		return l.frame + c.format.Frames(d)
	}
	return l.frame - c.format.Frames(l.at.Sub(t))
}

// Report says that the device plays frame at the time at, and whether it
// goes on from there (run) or waits for samples or to start. A small
// difference with the line it was on is taken in parts, since the reports of
// a sound server come with jitter.
func (c *Clock) Report(frame int64, at time.Time, run bool) {
	if run && c.cur.run && (c.fresh || !c.jumping) {
		want := c.value(c.cur, at)
		if e := frame - want; (e >= 4 || e <= -4) && max(e, -e) < int64(c.format.Rate/50) {
			frame = want + e/4
		}
	}
	c.cur = line{frame, at, run}
	c.known, c.fresh = true, true
}

// Hold stops the clock at its position at the time at, until the next Report.
func (c *Clock) Hold(at time.Time) {
	c.cur = line{frame: min(c.value(c.cur, at), c.limit), at: at}
	c.old = line{frame: c.value(c.old, at), at: at}
}

// Limit sets the frames the stream gave: the position does not pass them.
func (c *Clock) Limit(frames int64) { c.limit = frames }

// Jump says, at the time at, that the frames before frame not heard yet are
// dropped (a flush, a device that went away): the position goes on over those
// the device already took, until a report says it plays frame.
func (c *Clock) Jump(frame int64, at time.Time) {
	c.limit = max(c.limit, frame)
	if !c.known {
		c.last = frame
		return
	}
	if !c.jumping || (c.fresh && c.value(c.cur, at) >= c.jump) {
		c.old = c.cur
	}
	c.jumping, c.fresh, c.jump = true, false, frame
}

// Cut says that the n frames from at on were taken back from the device, and
// that it gets the next ones in their place ([Cutter]). To the other methods
// those n do not count any more, and the next frame given is at; Position counts
// them, from when the device hears at. A cut is not before the last one.
func (c *Clock) Cut(at, n int64) {
	c.limit = min(c.limit, at)
	if i := len(c.cuts) - 1; i >= 0 && c.cuts[i].at == at {
		c.cuts[i].n += n
	} else if n != 0 {
		c.cuts = append(c.cuts, cut{at, n})
	}
}

// Position is the frame heard at the time now; ok is false before the first
// report.
func (c *Clock) Position(now time.Time) (frame int64, ok bool) {
	if !c.known {
		return 0, false
	}
	v := min(c.value(c.cur, now), c.limit)
	if c.jumping {
		if c.fresh && v >= c.jump {
			c.jumping = false
		} else {
			v = min(c.value(c.old, now), c.jump)
		}
	}
	c.last = max(c.last, v)
	for len(c.cuts) > 0 && c.cuts[0].at <= c.last {
		c.past += c.cuts[0].n
		c.cuts = append(c.cuts[:0], c.cuts[1:]...)
	}
	c.told = max(c.told, c.last+c.past)
	return c.told, true
}
