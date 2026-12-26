package cio

import (
	"math"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// Filter drops what a demuxer reads after a seek and before where the seek
// landed, for the containers whose seeks land on a cluster or a fragment
// rather than on a packet: the packets of the video track before its key
// frame, and those of the other tracks that end before T. A packet of
// unknown duration that starts before T is held back until the next one of
// its track says whether it reaches T. A seek to the start drops none of the
// others: what comes before it (AAC's first packet) is for their decoders.
type Filter struct {
	on        bool
	t, key    time.Duration
	video     int
	waitVideo bool
	done      map[int]bool
	held      map[int]media.Packet
}

// Reset starts filtering for a seek that reached t; video is the track ID
// of the video, or -1 when there is none, and key the Place of its key frame.
func (f *Filter) Reset(t, key time.Duration, video int) {
	*f = Filter{on: true, t: t, key: key, video: video, waitVideo: video >= 0,
		done: map[int]bool{}, held: map[int]media.Packet{}}
}

// Off stops filtering.
func (f *Filter) Off() { *f = Filter{} }

// Push appends to q what of p passes, and returns q.
func (f *Filter) Push(q []media.Packet, p media.Packet) []media.Packet {
	if !f.on {
		return append(q, p)
	}
	if p.Track == f.video {
		if f.waitVideo {
			if !p.Key || p.Place < f.key {
				return q
			}
			f.waitVideo = false
		}
		return append(q, p)
	}
	if f.done[p.Track] || f.t <= 0 {
		return append(q, p)
	}
	end := p.PTS + p.Duration
	if p.Duration > 0 && end < p.PTS { // a saturated time: it never ends
		end = math.MaxInt64
	}
	switch {
	case p.Duration > 0 && end <= f.t:
		// It ends before t, so the one held before it does too.
		delete(f.held, p.Track)
		return q
	case p.Duration <= 0 && p.PTS < f.t:
		f.held[p.Track] = p
		return q
	}
	f.done[p.Track] = true
	if h, ok := f.held[p.Track]; ok {
		delete(f.held, p.Track)
		if p.PTS > f.t {
			q = append(q, h)
		}
	}
	return append(q, p)
}

// MaxIndex is the most entries an [Index] keeps.
const MaxIndex = 1 << 20

// Index is a list of positions and times in increasing order of position.
// Past [MaxIndex] entries it drops every other one and then keeps one in
// two of the next, and so on, so that its memory stays bounded whatever
// the file; a seek then scans forward from the entry it finds.
type Index struct {
	Pos    []int64
	Time   []time.Duration
	stride int
	skip   int
}

// Add appends an entry.
func (x *Index) Add(pos int64, t time.Duration) {
	if x.stride == 0 {
		x.stride = 1
	}
	if x.skip > 0 {
		x.skip--
		return
	}
	x.skip = x.stride - 1
	if len(x.Pos) >= MaxIndex {
		n := 0
		for i := 0; i < len(x.Pos); i += 2 {
			x.Pos[n], x.Time[n] = x.Pos[i], x.Time[i]
			n++
		}
		x.Pos, x.Time = x.Pos[:n], x.Time[:n]
		x.stride *= 2
		x.skip = x.stride - 1
	}
	x.Pos = append(x.Pos, pos)
	x.Time = append(x.Time, t)
}

// Decimated is whether entries were dropped.
func (x *Index) Decimated() bool { return x.stride > 1 }

// Last is the index of the last entry at or before t, -1 when there is
// none. Times need not increase: the entries are in the order of the file.
func (x *Index) Last(t time.Duration) int {
	best := -1
	for i, v := range x.Time {
		if v <= t && (best < 0 || v >= x.Time[best]) {
			best = i
		}
	}
	return best
}
