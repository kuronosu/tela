package mp4_test

import (
	"bytes"
	"encoding/binary"
)

// A small MP4 writer for the tests: enough boxes to build every case the
// demuxer reads, deterministically.

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func u8(v uint8) []byte { return []byte{v} }
func u16(v uint16) []byte {
	return binary.BigEndian.AppendUint16(nil, v)
}
func u32(v uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, v)
}
func u64(v uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, v)
}
func zeros(n int) []byte { return make([]byte, n) }

func box(typ string, parts ...[]byte) []byte {
	body := cat(parts...)
	return cat(u32(uint32(8+len(body))), []byte(typ), body)
}

func fullBox(typ string, v uint8, flags uint32, parts ...[]byte) []byte {
	return box(typ, append([][]byte{u32(uint32(v)<<24 | flags)}, parts...)...)
}

type msample struct {
	data []byte
	dur  uint32
	cto  int32
	key  bool
}

type edit struct {
	dur       uint64
	mediaTime int64
}

type mtrack struct {
	id        uint32
	handler   string
	entry     []byte // the sample entry
	timescale uint32
	samples   []msample
	matrix    []byte // of tkhd; default zeros
	perChunk  []int  // samples in each chunk, the last repeated; default 1
	stz2      int    // 0: stsz; 4, 8 or 16: stz2
	constSize bool   // stsz with one size
	co64      bool
	cttsV1    bool
	noCtts    bool
	noStss    bool
	entries   [][]byte // sample entries after the first
	entryOf   []int    // the entry of each chunk, from 1; default 1
	edits     []edit
	lang      string
	tkW, tkH  uint32
	duration  uint64
	trex      []byte // a trex for a fragmented movie
}

// chunks splits the samples of t into chunks.
func (t *mtrack) chunks() [][]msample {
	per := t.perChunk
	if len(per) == 0 {
		per = []int{1}
	}
	var out [][]msample
	s := t.samples
	for i := 0; len(s) > 0; i++ {
		n := min(per[min(i, len(per)-1)], len(s))
		out = append(out, s[:n])
		s = s[n:]
	}
	return out
}

func (t *mtrack) stsc() []byte {
	var entries [][]byte
	last, lastEntry := -1, 0
	for i, c := range t.chunks() {
		entry := 1
		if i < len(t.entryOf) {
			entry = t.entryOf[i]
		}
		if len(c) != last || entry != lastEntry {
			entries = append(entries, cat(u32(uint32(i+1)), u32(uint32(len(c))), u32(uint32(entry))))
			last, lastEntry = len(c), entry
		}
	}
	return fullBox("stsc", 0, 0, u32(uint32(len(entries))), cat(entries...))
}

func (t *mtrack) stbl(offsets []uint64) []byte {
	var stts [][]byte
	for i := 0; i < len(t.samples); {
		j := i
		for j < len(t.samples) && t.samples[j].dur == t.samples[i].dur {
			j++
		}
		stts = append(stts, cat(u32(uint32(j-i)), u32(t.samples[i].dur)))
		i = j
	}
	parts := [][]byte{
		fullBox("stsd", 0, 0, u32(uint32(1+len(t.entries))), t.entry, cat(t.entries...)),
		fullBox("stts", 0, 0, u32(uint32(len(stts))), cat(stts...)),
	}
	if !t.noCtts {
		var e []byte
		for _, s := range t.samples {
			e = cat(e, u32(1), u32(uint32(s.cto)))
		}
		v := uint8(0)
		if t.cttsV1 {
			v = 1
		}
		parts = append(parts, fullBox("ctts", v, 0, u32(uint32(len(t.samples))), e))
	}
	if !t.noStss {
		var e []byte
		n := 0
		for i, s := range t.samples {
			if s.key {
				e = cat(e, u32(uint32(i+1)))
				n++
			}
		}
		parts = append(parts, fullBox("stss", 0, 0, u32(uint32(n)), e))
	}
	parts = append(parts, t.stsc())
	switch {
	case t.constSize:
		parts = append(parts, fullBox("stsz", 0, 0, u32(uint32(len(t.samples[0].data))), u32(uint32(len(t.samples)))))
	case t.stz2 != 0:
		var e []byte
		for i, s := range t.samples {
			switch t.stz2 {
			case 16:
				e = cat(e, u16(uint16(len(s.data))))
			case 8:
				e = cat(e, u8(uint8(len(s.data))))
			case 4:
				if i%2 == 0 {
					e = append(e, byte(len(s.data))<<4)
				} else {
					e[len(e)-1] |= byte(len(s.data))
				}
			}
		}
		parts = append(parts, fullBox("stz2", 0, 0, zeros(3), u8(uint8(t.stz2)), u32(uint32(len(t.samples))), e))
	default:
		var e []byte
		for _, s := range t.samples {
			e = cat(e, u32(uint32(len(s.data))))
		}
		parts = append(parts, fullBox("stsz", 0, 0, u32(0), u32(uint32(len(t.samples))), e))
	}
	var co []byte
	for _, o := range offsets {
		if t.co64 {
			co = cat(co, u64(o))
		} else {
			co = cat(co, u32(uint32(o)))
		}
	}
	if t.co64 {
		parts = append(parts, fullBox("co64", 0, 0, u32(uint32(len(offsets))), co))
	} else {
		parts = append(parts, fullBox("stco", 0, 0, u32(uint32(len(offsets))), co))
	}
	return box("stbl", parts...)
}

func lang(s string) uint16 {
	if s == "" {
		s = "und"
	}
	return uint16(s[0]-0x60)<<10 | uint16(s[1]-0x60)<<5 | uint16(s[2]-0x60)
}

func (t *mtrack) trak(offsets []uint64) []byte {
	tkhd := fullBox("tkhd", 0, 3, zeros(8), u32(t.id), zeros(4), u32(0), zeros(8),
		u16(0), u16(0), u16(0), u16(0), cat(t.matrix, zeros(36))[:36], u32(t.tkW<<16), u32(t.tkH<<16))
	parts := [][]byte{tkhd}
	if t.edits != nil {
		var e []byte
		for _, ed := range t.edits {
			e = cat(e, u32(uint32(ed.dur)), u32(uint32(int32(ed.mediaTime))), u32(1<<16))
		}
		parts = append(parts, box("edts", fullBox("elst", 0, 0, u32(uint32(len(t.edits))), e)))
	}
	mdhd := fullBox("mdhd", 0, 0, zeros(8), u32(t.timescale), u32(uint32(t.duration)), u16(lang(t.lang)), u16(0))
	hdlr := fullBox("hdlr", 0, 0, zeros(4), []byte(t.handler), zeros(12), []byte("handler\x00"))
	minf := box("minf", t.stbl(offsets))
	parts = append(parts, box("mdia", mdhd, hdlr, minf))
	return box("trak", parts...)
}

// Sample entries.

func visual(typ string, w, h uint16, children ...[]byte) []byte {
	return box(typ, append([][]byte{zeros(6), u16(1), zeros(16), u16(w), u16(h),
		u32(0x480000), u32(0x480000), zeros(4), u16(1), zeros(32), u16(24), u16(0xffff)}, children...)...)
}

func audio(typ string, ch uint16, rate uint32, children ...[]byte) []byte {
	return box(typ, append([][]byte{zeros(6), u16(1), zeros(8), u16(ch), u16(16), zeros(4), u32(rate << 16)}, children...)...)
}

func dOps(ch uint8, preSkip uint16) []byte {
	return box("dOps", u8(0), u8(ch), u16(preSkip), u32(48000), u16(0), u8(0))
}

func vpcC() []byte {
	return fullBox("vpcC", 1, 0, u8(0), u8(0x80), u8(1), u8(1), u8(1), u16(0))
}

// movie lays out a progressive file: the chunks of the tracks in turns in
// one mdat, the moov before it or after.
type movie struct {
	tracks    []*mtrack
	timescale uint32
	duration  uint32
	moovLast  bool
	udta      []byte
	mvex      bool
	matrix    []byte // of mvhd; default zeros
}

func (m *movie) moov(offsets [][]uint64) []byte {
	parts := [][]byte{fullBox("mvhd", 0, 0, zeros(8), u32(m.timescale), u32(m.duration), zeros(16), cat(m.matrix, zeros(36))[:36], zeros(28))}
	for i, t := range m.tracks {
		parts = append(parts, t.trak(offsets[i]))
	}
	if m.mvex {
		var trex [][]byte
		for _, t := range m.tracks {
			trex = append(trex, t.trex)
		}
		parts = append(parts, box("mvex", trex...))
	}
	if m.udta != nil {
		parts = append(parts, m.udta)
	}
	return box("moov", parts...)
}

// bytes writes the file: ftyp, moov and mdat, or ftyp, mdat and moov.
func (m *movie) bytes() []byte {
	ftyp := box("ftyp", []byte("isom"), u32(512), []byte("isomiso2mp41"))
	chunks := make([][][]msample, len(m.tracks))
	offsets := make([][]uint64, len(m.tracks))
	for i, t := range m.tracks {
		chunks[i] = t.chunks()
		offsets[i] = make([]uint64, len(chunks[i]))
	}
	start := uint64(len(ftyp) + 8)
	if !m.moovLast {
		start += uint64(len(m.moov(offsets)))
	}
	var data []byte
	for c := 0; ; c++ {
		any := false
		for i := range m.tracks {
			if c < len(chunks[i]) {
				any = true
				offsets[i][c] = start + uint64(len(data))
				for _, s := range chunks[i][c] {
					data = append(data, s.data...)
				}
			}
		}
		if !any {
			break
		}
	}
	mdat := box("mdat", data)
	if m.moovLast {
		return cat(ftyp, mdat, m.moov(offsets))
	}
	return cat(ftyp, m.moov(offsets), mdat)
}

// Fragments.

type ftraf struct {
	track      *mtrack
	samples    []msample
	tfdt       int64 // -1: none
	baseOffset bool  // tfhd's explicit base-data-offset
	noDefault  bool  // without default-base-is-moof
	trunFlags  uint32
	firstFlags bool
}

// fragment writes a moof and its mdat at pos: the samples of each traf one
// after the other in the mdat.
func fragment(pos uint64, seq uint32, trafs []ftraf) []byte {
	build := func(dataStart uint64) []byte {
		parts := [][]byte{fullBox("mfhd", 0, 0, u32(seq))}
		at := dataStart
		for ti, tf := range trafs {
			flags := uint32(0x20000)
			if tf.noDefault {
				flags = 0
			}
			var tfhd []byte
			if tf.baseOffset {
				flags |= 1
				tfhd = fullBox("tfhd", 0, flags, u32(tf.track.id), u64(at))
			} else {
				tfhd = fullBox("tfhd", 0, flags, u32(tf.track.id))
			}
			tp := [][]byte{tfhd}
			if tf.tfdt >= 0 {
				tp = append(tp, fullBox("tfdt", 1, 0, u64(uint64(tf.tfdt))))
			}
			fl := tf.trunFlags
			if fl == 0 {
				fl = 0x001 | 0x100 | 0x200 | 0x400 | 0x800
			}
			if tf.baseOffset || tf.noDefault && ti > 0 {
				fl &^= 1 // the data follows the previous traf's
			}
			rp := [][]byte{u32(uint32(len(tf.samples)))}
			if fl&1 != 0 {
				rp = append(rp, u32(uint32(at-pos)))
			}
			if tf.firstFlags {
				fl |= 4
				rp = append(rp, u32(0))
			}
			for i, s := range tf.samples {
				if fl&0x100 != 0 {
					rp = append(rp, u32(s.dur))
				}
				if fl&0x200 != 0 {
					rp = append(rp, u32(uint32(len(s.data))))
				}
				if fl&0x400 != 0 {
					f := uint32(0x10000)
					if s.key {
						f = 0
					}
					rp = append(rp, u32(f))
				} else if tf.firstFlags && i == 0 {
					// The first sample's flags say key; the others come from trex.
				}
				if fl&0x800 != 0 {
					rp = append(rp, u32(uint32(s.cto)))
				}
				at += uint64(len(s.data))
			}
			tp = append(tp, fullBox("trun", 1, fl, rp...))
			parts = append(parts, box("traf", tp...))
		}
		return box("moof", parts...)
	}
	moofLen := uint64(len(build(0)))
	moof := build(pos + moofLen + 8)
	var data []byte
	for _, tf := range trafs {
		for _, s := range tf.samples {
			data = append(data, s.data...)
		}
	}
	return cat(moof, box("mdat", data))
}

func trex(id uint32, dur, size, flags uint32) []byte {
	return fullBox("trex", 0, 0, u32(id), u32(1), u32(dur), u32(size), u32(flags))
}

func ilst(items ...[]byte) []byte {
	return box("udta", fullBox("meta", 0, 0,
		fullBox("hdlr", 0, 0, zeros(4), []byte("mdir"), []byte("appl"), zeros(9)),
		box("ilst", items...)))
}

func item(key, value string) []byte {
	return box(key, box("data", u32(1), u32(0), []byte(value)))
}

// moofs are where the fragments of b start.
func moofs(b []byte) (at []int) {
	for i := 0; i+8 <= len(b); i += int(binary.BigEndian.Uint32(b[i:])) {
		if string(b[i+4:i+8]) == "moof" {
			at = append(at, i)
		}
	}
	return at
}

// withSidx puts a segment index before the fragments of b, each of which lasts
// dur ms from start on; or with each, one before each fragment.
func withSidx(b []byte, start, dur int, each bool) []byte {
	at := moofs(b)
	index := func(from, to int) []byte {
		var refs []byte
		for i := from; i < to; i++ {
			end := len(b)
			if i+1 < len(at) {
				end = at[i+1]
			}
			refs = cat(refs, u32(uint32(end-at[i])), u32(uint32(dur)), u32(0x90000000))
		}
		return fullBox("sidx", 0, 0, u32(1), u32(1000), u32(uint32(start+from*dur)), u32(0), u16(0), u16(uint16(to-from)), refs)
	}
	if !each {
		return cat(b[:at[0]], index(0, len(at)), b[at[0]:])
	}
	out := cat(b[:at[0]])
	for i := range at {
		end := len(b)
		if i+1 < len(at) {
			end = at[i+1]
		}
		out = cat(out, index(i, i+1), b[at[i]:end])
	}
	return out
}

// withMfra adds the random access box to b, whose fragments start with a key
// frame every dur units of track 1.
func withMfra(b []byte, dur int) []byte {
	var e []byte
	at := moofs(b)
	for i, pos := range at {
		e = cat(e, u64(uint64(i*dur)), u64(uint64(pos)), u8(1), u8(1), u8(1))
	}
	tfra := fullBox("tfra", 1, 0, u32(1), u32(0), u32(uint32(len(at))), e)
	n := uint32(8 + len(tfra) + 16)
	return cat(b, box("mfra", tfra, fullBox("mfro", 0, 0, u32(n))))
}
