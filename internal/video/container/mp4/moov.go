package mp4

import (
	"encoding/binary"
	"math"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

const (
	maxTracks = 128
	// maxMoov bounds the movie box, read whole: the sample tables of ten
	// hours of video and sound are a few tens of MB.
	maxMoov = 256 << 20
)

// track is a track and its sample tables. The tables stay as the raw
// entries of their boxes, read in place: nothing is allocated per sample.
type track struct {
	info      media.Track
	idx       int // in movie.tracks
	timescale uint64
	// The edit being read: when it starts, after the empty ones before it, and
	// the media time it starts at.
	empty     time.Duration
	mediaTime int64
	// All of them, if there are several, and the one being read.
	edits []edit
	edit  int
	// part is the edit since which the samples are read one after another.
	part int
	// forward is whether they are of a fragmented file, whose samples are read one after
	// another, since what fragments an edit needs is not known: those that none shows are
	// left out (demuxer.push).
	forward  bool
	held     []media.Packet // hidden frames that a later one may need, of heldSize bytes
	heldSize int
	// early is how long before its decode time a sample may be shown, in
	// ticks, for the end of an edit.
	early int64

	off bool // not selected (media.Selector)
	// others are the sample entries but the one of info, by index from 1.
	others map[uint32]entry

	stts, ctts, stsc, chunkOffs, stss []byte
	hasStss                           bool
	chunk64                           bool
	sizes                             []byte
	sizeBits                          int    // 4, 8, 16 or 32 for a table
	constSize                         uint32 // when there is no table
	n                                 uint32 // the number of samples
	nchunks                           uint32

	cur    cursor
	trex   trex
	tabDTS int64 // the decode time after the samples of the tables
}

type trex struct {
	entry, duration, size, flags uint32
}

// time is when the track's tick v is, saturated as cio.Time is: an empty
// edit or a media time near the limits does not wrap around.
func (t *track) time(v int64) time.Duration {
	return time.Duration(satAdd(int64(cio.Time(satAdd(v, -t.mediaTime), 1, t.timescale)), int64(t.empty)))
}

// ticks is the inverse of time.
func (t *track) ticks(d time.Duration) int64 {
	return satAdd(cio.Ticks(time.Duration(satAdd(int64(d), -int64(t.empty))), 1, t.timescale), t.mediaTime)
}

// movie is what the moov box says.
type movie struct {
	timescale uint64
	duration  time.Duration
	tracks    []*track
	frag      bool // mvex: the file has fragments
	mehd      bool // the duration is that of the fragments too
	tags      map[string]string
	turn      orient.Turn // of every track, after its own
}

func parseMoov(b []byte, size int64) (*movie, error) {
	m := &movie{tags: map[string]string{}}
	if mvhd := find(b, "mvhd"); mvhd != nil {
		p := buf{b: mvhd}
		v, _ := p.full()
		var dur uint64
		if v == 1 {
			p.skip(16)
			m.timescale = uint64(p.u32())
			dur = p.u64()
		} else {
			p.skip(8)
			m.timescale = uint64(p.u32())
			dur = uint64(p.u32())
			if dur == math.MaxUint32 {
				dur = 0
			}
		}
		if !p.bad && dur != math.MaxUint64 {
			m.duration = cio.Time(int64(min(dur, math.MaxInt64)), 1, m.timescale)
		}
		p.skip(4 + 2 + 2 + 8)
		m.turn = p.turn()
	}
	trexes := map[uint32]trex{}
	if mvex := find(b, "mvex"); mvex != nil {
		m.frag = true
		_ = children(mvex, func(c box) error {
			p := buf{b: c.data}
			switch c.typ {
			case "trex":
				p.full()
				id := p.u32()
				t := trex{p.u32(), p.u32(), p.u32(), p.u32()}
				if !p.bad {
					trexes[id] = t
				}
			case "mehd":
				v, _ := p.full()
				var d uint64
				if v == 1 {
					d = p.u64()
				} else {
					d = uint64(p.u32())
				}
				if !p.bad && d > 0 {
					m.duration, m.mehd = cio.Time(int64(min(d, math.MaxInt64)), 1, m.timescale), true
				}
			}
			return nil
		})
	}
	ids := map[int]bool{}
	err := children(b, func(c box) error {
		switch c.typ {
		case "trak":
			if len(m.tracks) >= maxTracks {
				return errf("more than %d tracks", maxTracks)
			}
			t, err := parseTrak(c.data, m, trexes, size)
			if err != nil {
				return err
			}
			if t == nil {
				return nil
			}
			if ids[t.info.ID] {
				return errf("two tracks %d", t.info.ID)
			}
			ids[t.info.ID] = true
			t.idx = len(m.tracks)
			m.tracks = append(m.tracks, t)
		case "udta":
			if meta := find(c.data, "meta"); meta != nil {
				readMeta(meta, m.tags)
			}
		case "meta":
			readMeta(c.data, m.tags)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, t := range m.tracks {
		if t.info.Kind == media.KindVideo && t.info.FrameRate == 0 && t.trex.duration > 0 {
			t.info.FrameRate = float64(t.timescale) / float64(t.trex.duration)
		}
	}
	return m, nil
}

// parseTrak reads a track; nil for one without a media box.
func parseTrak(b []byte, m *movie, trexes map[uint32]trex, size int64) (*track, error) {
	t := &track{}
	tkhd := find(b, "tkhd")
	if tkhd == nil {
		return nil, errf("a track without a header")
	}
	var tkW, tkH uint32
	{
		p := buf{b: tkhd}
		v, flags := p.full()
		if v == 1 {
			p.skip(16)
		} else {
			p.skip(8)
		}
		t.info.ID = int(p.u32())
		if v == 1 {
			p.skip(12)
		} else {
			p.skip(8)
		}
		p.skip(8 + 2 + 2 + 2 + 2)
		t.info.Turn = p.turn().Then(m.turn)
		tkW, tkH = p.u32()>>16, p.u32()>>16
		if p.bad {
			return nil, errf("short track header")
		}
		t.info.Default = flags&1 != 0
		t.trex = trexes[uint32(t.info.ID)]
	}
	mdia := find(b, "mdia")
	if mdia == nil {
		return nil, nil
	}
	if mdhd := find(mdia, "mdhd"); mdhd != nil {
		p := buf{b: mdhd}
		v, _ := p.full()
		var dur uint64
		if v == 1 {
			p.skip(16)
			t.timescale = uint64(p.u32())
			dur = p.u64()
		} else {
			p.skip(8)
			t.timescale = uint64(p.u32())
			dur = uint64(p.u32())
			if dur == math.MaxUint32 {
				dur = 0
			}
		}
		lang := p.u16()
		if !p.bad {
			if dur != math.MaxUint64 {
				t.info.Duration = cio.Time(int64(min(dur, math.MaxInt64)), 1, t.timescale)
			}
			t.info.Language = language(lang)
		}
	}
	if t.timescale == 0 {
		return nil, errf("track %d has no time scale", t.info.ID)
	}
	if hdlr := find(mdia, "hdlr"); len(hdlr) >= 12 {
		switch string(hdlr[8:12]) {
		case "vide":
			t.info.Kind = media.KindVideo
		case "soun":
			t.info.Kind = media.KindAudio
		case "subt", "text", "sbtl", "clcp":
			t.info.Kind = media.KindSubtitle
		}
	}
	if edts := find(b, "edts"); edts != nil {
		if elst := find(edts, "elst"); elst != nil {
			if err := t.readEdits(elst, m); err != nil {
				return nil, err
			}
		}
	}
	stbl := find(find(mdia, "minf"), "stbl")
	if err := t.readTables(stbl, size); err != nil {
		return nil, err
	}
	if stsd := find(stbl, "stsd"); len(stsd) >= 8 {
		t.readEntries(stsd[8:])
	}
	if t.info.CodecName == "" {
		t.info.CodecName = "unknown"
	}
	if t.info.Kind == media.KindVideo {
		// The track header's size is the display size.
		if tkW > 0 && tkH > 0 && (int(tkW) != t.info.Width || int(tkH) != t.info.Height) &&
			t.info.DisplayWidth == 0 {
			t.info.DisplayWidth, t.info.DisplayHeight = int(tkW), int(tkH)
		}
		t.info.FrameRate = t.frameRate()
	}
	return t, nil
}

// turn reads a transformation matrix, by whose rows (a, b), (c, d) a point goes to
// (ax+cy, bx+dy). As in browsers and ffmpeg, one that is not of quarters and
// mirrors does nothing.
func (b *buf) turn() orient.Turn {
	xx, xy := int32(b.u32()), int32(b.u32())
	b.skip(4)
	yx, yy := int32(b.u32()), int32(b.u32())
	b.skip(4 + 12)
	switch {
	case b.bad:
	case xy == 0 && yx == 0 && xx != 0 && yy != 0:
		return orient.Turn{FlipX: xx < 0, FlipY: yy < 0}
	case xx == 0 && yy == 0 && xy != 0 && yx != 0:
		return orient.Turn{Swap: true, FlipX: yx < 0, FlipY: xy < 0}
	}
	return orient.Turn{}
}

// language reads the packed ISO 639-2/T code of mdhd; "" for und.
func language(v uint16) string {
	if v == 0 || v == 0x7fff {
		return ""
	}
	b := []byte{byte(v>>10&31) + 0x60, byte(v>>5&31) + 0x60, byte(v&31) + 0x60}
	for _, c := range b {
		if c < 'a' || c > 'z' {
			return ""
		}
	}
	return bcp47(string(b))
}

// bcp47 turns the ISO 639-2 codes of the common languages into their
// two-letter BCP 47 tags; others stay as they are, which BCP 47 allows for
// a language without one. "und" is "".
func bcp47(s string) string {
	s = strings.ToLower(s)
	if s == "und" || s == "" {
		return ""
	}
	if v, ok := iso639[s]; ok {
		return v
	}
	return s
}

var iso639 = map[string]string{
	"ara": "ar", "chi": "zh", "zho": "zh", "cze": "cs", "ces": "cs", "dan": "da",
	"dut": "nl", "nld": "nl", "eng": "en", "fin": "fi", "fre": "fr", "fra": "fr",
	"ger": "de", "deu": "de", "gre": "el", "ell": "el", "heb": "he", "hin": "hi",
	"hun": "hu", "ind": "id", "ita": "it", "jpn": "ja", "kor": "ko", "nor": "no",
	"pol": "pl", "por": "pt", "rum": "ro", "ron": "ro", "rus": "ru", "spa": "es",
	"swe": "sv", "tha": "th", "tur": "tr", "ukr": "uk", "vie": "vi", "cat": "ca",
	"per": "fa", "fas": "fa", "bul": "bg", "hrv": "hr", "srp": "sr", "slo": "sk",
	"slk": "sk", "slv": "sl", "est": "et", "lav": "lv", "lit": "lt", "may": "ms",
	"msa": "ms", "fil": "fil", "ben": "bn", "tam": "ta", "tel": "te", "urd": "ur",
	"baq": "eu", "eus": "eu", "glg": "gl", "ice": "is", "isl": "is", "nob": "nb",
	"nno": "nn",
}

func (t *track) readTables(stbl []byte, size int64) error {
	full := func(typ string, entry int) ([]byte, uint32, bool, error) {
		b := find(stbl, typ)
		if b == nil {
			return nil, 0, false, nil
		}
		if len(b) < 8 {
			return nil, 0, true, errf("short %s", typ)
		}
		n := u32(b, 4)
		if uint64(n)*uint64(entry) > uint64(len(b)-8) {
			return nil, 0, true, errf("%s of %d entries in %d bytes", typ, n, len(b))
		}
		return b[8 : 8+int(n)*entry], n, true, nil
	}
	var err error
	if t.stts, _, _, err = full("stts", 8); err != nil {
		return err
	}
	if t.ctts, _, _, err = full("ctts", 8); err != nil {
		return err
	}
	if t.stsc, _, _, err = full("stsc", 12); err != nil {
		return err
	}
	if t.stss, _, t.hasStss, err = full("stss", 4); err != nil {
		return err
	}
	var co, co64 []byte
	var nco, nco64 uint32
	if co, nco, _, err = full("stco", 4); err != nil {
		return err
	}
	if co64, nco64, _, err = full("co64", 8); err != nil {
		return err
	}
	if co64 != nil || nco64 > 0 {
		t.chunkOffs, t.nchunks, t.chunk64 = co64, nco64, true
	} else {
		t.chunkOffs, t.nchunks = co, nco
	}
	if stsz := find(stbl, "stsz"); stsz != nil {
		if len(stsz) < 12 {
			return errf("short stsz")
		}
		t.constSize, t.n = u32(stsz, 4), u32(stsz, 8)
		if t.constSize == 0 {
			if uint64(t.n)*4 > uint64(len(stsz)-12) {
				return errf("stsz of %d samples in %d bytes", t.n, len(stsz))
			}
			t.sizes, t.sizeBits = stsz[12:12+int(t.n)*4], 32
		}
	} else if stz2 := find(stbl, "stz2"); stz2 != nil {
		if len(stz2) < 12 {
			return errf("short stz2")
		}
		t.sizeBits, t.n = int(stz2[7]), u32(stz2, 8)
		switch t.sizeBits {
		case 4, 8, 16:
		default:
			return errf("stz2 with %d-bit sizes", t.sizeBits)
		}
		need := (uint64(t.n)*uint64(t.sizeBits) + 7) / 8
		if need > uint64(len(stz2)-12) {
			return errf("stz2 of %d samples in %d bytes", t.n, len(stz2))
		}
		t.sizes = stz2[12 : 12+need]
	}
	if t.sizes == nil && t.constSize > 0 && size >= 0 {
		// Samples of one size: as many as the file can hold.
		t.n = uint32(min(uint64(t.n), uint64(size)/uint64(t.constSize)))
	}
	// Samples without a duration or a chunk are not read.
	var timed uint64
	for i := 0; i+8 <= len(t.stts); i += 8 {
		timed += uint64(u32(t.stts, i))
	}
	if len(t.stts) > 0 && timed < uint64(t.n) {
		t.n = uint32(timed)
	}
	if t.edits != nil {
		for i := 0; i+8 <= len(t.ctts); i += 8 {
			t.early = max(t.early, -int64(int32(u32(t.ctts, i+4))))
		}
	}
	t.tabDTS = t.sumDTS()
	t.cur = t.seekSample(0)
	return nil
}

// sumDTS is the decode time after the last sample of the tables.
func (t *track) sumDTS() int64 {
	var dts int64
	left := uint64(t.n)
	for i := 0; i+8 <= len(t.stts) && left > 0; i += 8 {
		c := min(uint64(u32(t.stts, i)), left)
		left -= c
		dts = satAdd(dts, mul(c, int64(u32(t.stts, i+4))))
	}
	return dts
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// frameRate is the rate of a track whose frames all last as long, the last
// one excepted (writers often cut it).
func (t *track) frameRate() float64 {
	if len(t.stts) == 0 {
		return 0
	}
	count, delta := uint64(u32(t.stts, 0)), u32(t.stts, 4)
	if delta == 0 {
		return 0
	}
	if entries := len(t.stts) / 8; entries > 2 || entries == 2 && u32(t.stts, 8) != 1 {
		return 0
	}
	if count+1 < uint64(t.n) {
		return 0
	}
	return float64(t.timescale) / float64(delta)
}

// readEntry reads the sample entry of the track: its codec, size or rate, and
// its configuration.
func (t *track) readEntry(c box) {
	fourcc := c.typ
	t.info.CodecName = codecName(fourcc)
	switch fourcc {
	case "vp08":
		t.info.Codec, t.info.Kind = media.VP8, media.KindVideo
	case "vp09":
		t.info.Codec, t.info.Kind = media.VP9, media.KindVideo
	case "av01":
		t.info.Codec, t.info.Kind = media.AV1, media.KindVideo
	case "avc1", "avc3":
		t.info.Codec, t.info.Kind = media.H264, media.KindVideo
	case "hvc1", "hev1":
		t.info.Codec, t.info.Kind = media.HEVC, media.KindVideo
	case "Opus":
		t.info.Codec, t.info.Kind = media.Opus, media.KindAudio
	}
	var rest []byte
	switch t.info.Kind {
	case media.KindVideo:
		p := buf{b: c.data}
		p.skip(24)
		w, h := p.u16(), p.u16()
		p.skip(50)
		if p.bad {
			return
		}
		t.info.Width, t.info.Height = int(w), int(h)
		rest = p.b
	case media.KindAudio:
		p := buf{b: c.data}
		p.skip(8)
		version := p.u16()
		p.skip(6)
		ch := p.u16()
		p.skip(6)
		rate := p.u32() >> 16
		switch version {
		case 1:
			p.skip(16)
		case 2:
			p.skip(4)
			r := math.Float64frombits(p.u64())
			ch = uint16(min(p.u32(), math.MaxUint16))
			p.skip(20)
			if r > 0 && r < 1e7 {
				rate = uint32(r)
			}
		}
		if p.bad {
			return
		}
		t.info.SampleRate, t.info.Channels = int(rate), int(ch)
		rest = p.b
	default:
		return
	}
	_ = children(rest, func(cfg box) error {
		switch cfg.typ {
		case "av1C", "vpcC", "avcC", "hvcC", "dOps":
			if t.info.Codec != media.CodecUnknown && t.info.CodecPrivate == nil {
				t.info.CodecPrivate = append([]byte(nil), cfg.data...)
			}
			if cfg.typ == "dOps" && len(cfg.data) >= 4 {
				t.info.Channels = int(cfg.data[1])
				t.info.PreSkip = int(binary.BigEndian.Uint16(cfg.data[2:]))
				t.info.SampleRate = 48000
			}
		case "pasp":
			p := buf{b: cfg.data}
			h, v := p.u32(), p.u32()
			if !p.bad && h > 0 && v > 0 && h != v && t.info.Height > 0 {
				w := uint64(t.info.Width) * uint64(h) / uint64(v)
				if w > 0 && w < 1<<20 {
					t.info.DisplayWidth, t.info.DisplayHeight = int(w), t.info.Height
				}
			}
		case "esds":
			t.readESDS(cfg.data)
		case "wave": // QuickTime puts esds there
			if e := find(cfg.data, "esds"); e != nil {
				t.readESDS(e)
			}
		}
		return nil
	})
}

// readESDS names the codec of an mp4a entry from its object type, and
// takes the configuration of AAC, and of Vorbis, which ffmpeg writes there with
// the headers as Xiph lacing.
func (t *track) readESDS(b []byte) {
	p := buf{b: b}
	p.full()
	descr := func() (tag byte, body []byte) {
		tag = p.u8()
		n := 0
		for range 4 {
			c := p.u8()
			n = n<<7 | int(c&0x7f)
			if c&0x80 == 0 {
				break
			}
		}
		return tag, p.take(min(n, len(p.b)))
	}
	tag, es := descr()
	if p.bad || tag != 3 {
		return
	}
	p = buf{b: es}
	p.skip(2)
	flags := p.u8()
	if flags&0x80 != 0 {
		p.skip(2)
	}
	if flags&0x40 != 0 {
		p.skip(int(p.u8()))
	}
	if flags&0x20 != 0 {
		p.skip(2)
	}
	tag, dc := descr()
	if p.bad || tag != 4 || len(dc) < 13 {
		return
	}
	oti := dc[0]
	switch oti {
	case 0x40, 0x66, 0x67, 0x68:
		t.info.CodecName = "AAC"
		t.info.Codec = media.AAC
	case 0x69, 0x6b:
		t.info.CodecName = "MP3"
	case 0xa5:
		t.info.CodecName = "AC-3"
	case 0xa6:
		t.info.CodecName = "E-AC-3"
	case 0xad:
		t.info.CodecName = "Opus"
	case 0xdd:
		t.info.CodecName = "Vorbis"
		t.info.Codec = media.Vorbis
	}
	p = buf{b: dc[13:]}
	if tag, dsi := descr(); !p.bad && tag == 5 && (t.info.Codec == media.Vorbis || t.info.Codec == media.AAC) {
		t.info.CodecPrivate = append([]byte(nil), dsi...)
	}
}

func codecName(fourcc string) string {
	switch fourcc {
	case "vp08":
		return "VP8"
	case "vp09":
		return "VP9"
	case "av01":
		return "AV1"
	case "Opus":
		return "Opus"
	case "avc1", "avc3":
		return "H.264"
	case "hvc1", "hev1":
		return "H.265"
	case "vvc1", "vvi1":
		return "H.266"
	case "mp4v":
		return "MPEG-4 Visual"
	case "mp4a":
		return "AAC"
	case "ac-3":
		return "AC-3"
	case "ec-3":
		return "E-AC-3"
	case "fLaC":
		return "FLAC"
	case "alac":
		return "ALAC"
	case "lpcm", "sowt", "twos", "ipcm", "fpcm":
		return "PCM"
	case ".mp3":
		return "MP3"
	case "tx3g":
		return "MPEG-4 Timed Text"
	case "wvtt":
		return "WebVTT"
	case "stpp":
		return "TTML"
	case "encv", "enca":
		return "encrypted"
	}
	b := []byte(fourcc)
	for i, c := range b {
		if c < 0x20 || c > 0x7e {
			b[i] = '?'
		}
	}
	return strings.TrimSpace(string(b))
}
