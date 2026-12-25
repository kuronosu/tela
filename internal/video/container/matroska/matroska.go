// Package matroska reads Matroska (RFC 9559) and WebM, its subset
// (ADR-341).
//
// [Open] reads the EBML header and the Segment's elements up to the first
// Cluster: SeekHead, Info, Tracks and Tags, and through the SeekHead those
// written after the media when the source can seek. Clusters are then read
// as they come, of known or unknown size (as a live recording writes them),
// their SimpleBlocks and BlockGroups giving packets: a SimpleBlock's key
// flag, a BlockGroup's ReferenceBlock (none means a key frame), its
// BlockDuration, and the three lacings (Xiph, EBML, fixed), whose frames
// share the block's time unless a duration spreads them. A track's
// CodecDelay is taken from the times of its blocks, as the specification
// says: the first packets of an Opus track come before 0, as in MP4.
// Tags are those of the whole file, under lowercase names, and Info's
// Title when they have no title. Header stripping and zlib compression are
// undone; an encrypted track is listed with no codec.
//
// Seek uses the Cues when the file has them; without, the first seek reads
// the header of every Cluster once, seeking over their content, and keeps
// where each starts and its time. Either lands on a Cluster, from which the
// headers of the blocks are read, not their data, to the last key frame at
// or before the time; [cio.Filter] drops what precedes it.
//
// A damaged element of a Cluster is where its header is not one, or its size
// goes past the Cluster: what follows is read from the next Cluster on, which
// is searched for, as ffmpeg does. A file whose Info has no duration, such as
// a live recording, lasts until the end of its last blocks, if they are in the
// last [maxTail] bytes of a source that can seek.
//
// Hostile input: every element is checked against the source's size before
// it is read, header elements are read whole only up to [maxHeader], the
// Cues up to [maxCues] and a block up to cio.MaxPacket. The frames of a
// block after header stripping and zlib come to cio.MaxPacket at most, and
// the CodecPrivates of all the tracks after zlib to maxHeader: past either,
// the block or the file is an error, and what zlib would give is measured
// before it is allocated. Elements are walked to a fixed depth, never
// recursively.
package matroska

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

const (
	maxHeader = 16 << 20
	maxCues   = 64 << 20
	maxTracks = 128
	// maxStripped is the most bytes header stripping adds to a laced block
	// beyond its first frame. A stripped header is a few bytes (a start
	// code, a sync word), which 256 frames bring far below this; a strip of
	// megabytes repeated in 256 empty frames of a few bytes would come to
	// gigabytes.
	maxStripped = 64 << 10
)

type track struct {
	info       media.Track
	uid        uint64
	defaultDur time.Duration
	delay      time.Duration // CodecDelay: subtracted from every time
	strip      []byte        // header stripping: prepended to each frame
	zlib       bool
	off        bool // not selected (media.Selector)
}

type demuxer struct {
	r        *cio.Reader
	segStart int64
	segEnd   int64  // -1: to the end of the file
	scale    uint64 // ns per tick
	duration time.Duration
	title    string
	tracks   []*track
	byNum    map[uint64]*track
	tags     map[string]string
	video    *track // the track seeks find key frames in
	z        inflater
	seekHead map[uint32]int64
	heads    map[int64]bool // the SeekHeads read
	first    int64          // the first Cluster, -1 when there is none
	firstHdr header
	cuesPos  int64 // -1 when unknown

	// Reading clusters.
	inCluster   bool
	clusterEnd  int64
	clusterTime int64
	clusterPos  int64
	queue       []media.Packet
	filter      cio.Filter

	// Seeking.
	cuesRead bool
	cues     cio.Index // positions of the Clusters of cue points, with their times
	clusters cio.Index
	scanned  bool
	closed   bool
}

// Open reads a Matroska or WebM file up to its first Cluster.
func Open(src media.Source) (media.Demuxer, error) {
	r := cio.NewReader(src)
	d := &demuxer{r: r, scale: 1000000, segEnd: -1, first: -1, cuesPos: -1,
		byNum: map[uint64]*track{}, tags: map[string]string{}, seekHead: map[uint32]int64{}, heads: map[int64]bool{}}
	h, err := readHeader(r)
	if err != nil || h.id != idEBML || h.size < 0 {
		return nil, errf("no EBML header")
	}
	b, err := r.Bytes(h.size, 4096)
	if err != nil {
		return nil, errf("bad EBML header")
	}
	docType := "matroska"
	_ = children(b, func(e elem) error {
		if e.id == idDocType {
			docType = stringOf(e.data)
		}
		return nil
	})
	if docType != "matroska" && docType != "webm" {
		return nil, errf("document type %q", docType)
	}
	for {
		h, err := readHeader(r)
		if err != nil {
			return nil, errf("no Segment")
		}
		if h.id == idSegment {
			d.segStart = h.data
			if h.size >= 0 {
				d.segEnd = h.end()
			}
			break
		}
		if h.size < 0 {
			return nil, errf("no Segment")
		}
		if err := r.Skip(h.size); err != nil {
			return nil, errf("no Segment")
		}
	}
	if err := d.readHeaders(); err != nil {
		return nil, err
	}
	if d.tracks == nil {
		return nil, errf("no Tracks")
	}
	d.pickVideo()
	if d.title != "" {
		if _, ok := d.tags["title"]; !ok {
			d.tags["title"] = d.title
		}
	}
	if d.first >= 0 {
		if d.duration == 0 && r.Seekable() {
			d.duration = d.lastEnd()
		}
		if r.Pos() == d.firstHdr.data {
			// Still at the first Cluster: a source that cannot seek goes on.
			h := d.firstHdr
			d.inCluster, d.clusterPos, d.clusterEnd = true, h.pos, h.end()
		} else if err := r.SeekTo(d.first); err != nil {
			return nil, err
		}
	} else {
		d.segEnd = 0 // nothing to read
	}
	return d, nil
}

// pickVideo sets the track that seeks find key frames in.
func (d *demuxer) pickVideo() {
	d.video = nil
	for _, t := range d.tracks {
		if !t.off && t.info.Kind == media.KindVideo && (d.video == nil ||
			d.video.info.Codec == media.CodecUnknown && t.info.Codec != media.CodecUnknown) {
			d.video = t
		}
	}
}

// Select implements media.Selector.
func (d *demuxer) Select(ids ...int) {
	for _, t := range d.tracks {
		t.off = !slices.Contains(ids, t.info.ID)
	}
	d.pickVideo()
}

// readHeaders reads the Segment's elements up to the first Cluster, and
// through the SeekHead those that come after.
func (d *demuxer) readHeaders() error {
	seen := map[uint32]bool{}
	for {
		h, err := readHeader(d.r)
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			return err
		}
		if h.id == idCluster {
			d.first, d.firstHdr = h.pos, h
			break
		}
		if h.size < 0 {
			return errf("element %#x of unknown size before the clusters", h.id)
		}
		if err := d.topLevel(h, seen); err != nil {
			if cio.ErrTruncated(err) {
				break // a file cut before its media
			}
			return err
		}
		if d.segEnd >= 0 && d.r.Pos() >= d.segEnd {
			break
		}
	}
	if !d.r.Seekable() {
		return nil
	}
	// What the SeekHead points at after the first Cluster: a second
	// SeekHead, then Info, Tracks and Tags; the Cues only when a seek needs
	// them.
	for _, id := range []uint32{idSeekHead, idInfo, idTracks, idTags} {
		pos, ok := d.seekHead[id]
		if !ok || id != idSeekHead && seen[id] || id == idSeekHead && d.heads[pos] {
			continue
		}
		if err := d.r.SeekTo(pos); err != nil {
			continue
		}
		h, err := readHeader(d.r)
		if err != nil || h.id != id || h.size < 0 {
			continue
		}
		if err := d.topLevel(h, seen); err != nil && id == idTracks {
			return err
		}
	}
	return nil
}

// topLevel reads a Segment child the header reads need, or skips it.
func (d *demuxer) topLevel(h header, seen map[uint32]bool) error {
	switch h.id {
	case idSeekHead, idInfo, idTracks, idTags:
		if h.id == idSeekHead {
			if len(d.heads) >= 2 {
				return d.r.Skip(h.size)
			}
			d.heads[h.pos] = true
		} else if seen[h.id] {
			return d.r.Skip(h.size)
		}
		seen[h.id] = true
		b, err := d.r.Bytes(h.size, maxHeader)
		if err != nil {
			if h.id == idTracks {
				return errf("Tracks: %v", err)
			}
			return nil
		}
		switch h.id {
		case idSeekHead:
			d.readSeekHead(b)
		case idInfo:
			d.readInfo(b)
		case idTracks:
			return d.readTracks(b)
		case idTags:
			d.readTags(b)
		}
		return nil
	case idCues:
		d.cuesPos = h.pos
	}
	return d.r.Skip(h.size)
}

func (d *demuxer) readSeekHead(b []byte) {
	_ = children(b, func(e elem) error {
		if e.id != idSeek {
			return nil
		}
		var id uint32
		pos := int64(-1)
		_ = children(e.data, func(c elem) error {
			switch c.id {
			case idSeekID:
				id = uint32(uintOf(c.data))
			case idSeekPos:
				if v := uintOf(c.data); v < 1<<56 {
					pos = d.segStart + int64(v)
				}
			}
			return nil
		})
		if pos >= 0 && level1(id) {
			if _, ok := d.seekHead[id]; !ok {
				d.seekHead[id] = pos
			}
			if id == idCues && d.cuesPos < 0 {
				d.cuesPos = pos
			}
		}
		return nil
	})
}

func (d *demuxer) readInfo(b []byte) {
	var dur float64
	_ = children(b, func(e elem) error {
		switch e.id {
		case idTimescale:
			if v := uintOf(e.data); v > 0 {
				d.scale = v
			}
		case idDuration:
			dur = floatOf(e.data)
		case idTitle:
			d.title = stringOf(e.data)
		}
		return nil
	})
	if dur > 0 && dur*float64(d.scale) < math.MaxInt64 {
		d.duration = time.Duration(dur * float64(d.scale))
	}
}

func (d *demuxer) readTracks(b []byte) error {
	if d.tracks == nil {
		d.tracks = []*track{}
	}
	return children(b, func(e elem) error {
		if e.id != idTrackEntry {
			return nil
		}
		if len(d.tracks) >= maxTracks {
			return errf("more than %d tracks", maxTracks)
		}
		// The CodecPrivates of all the tracks share one budget.
		used := 0
		for _, t := range d.tracks {
			used += len(t.info.CodecPrivate)
		}
		t, err := d.readTrack(e.data, maxHeader-int64(used))
		if err != nil {
			return err
		}
		if t == nil {
			return nil
		}
		if d.byNum[uint64(t.info.ID)] != nil {
			return errf("two tracks %d", t.info.ID)
		}
		d.byNum[uint64(t.info.ID)] = t
		d.tracks = append(d.tracks, t)
		return nil
	})
}

// readTrack reads a TrackEntry; budget is the most bytes its CodecPrivate
// may inflate to.
func (d *demuxer) readTrack(b []byte, budget int64) (*track, error) {
	t := &track{info: media.Track{Default: true}}
	var num, typ uint64
	var codecID, lang, bcp string
	var delay uint64
	var dispUnit uint64
	var dispW, dispH uint64
	var frameRate float64
	var encodings []byte
	err := children(b, func(e elem) error {
		switch e.id {
		case idTrackNumber:
			num = uintOf(e.data)
		case idTrackUID:
			t.uid = uintOf(e.data)
		case idTrackType:
			typ = uintOf(e.data)
		case idFlagDefault:
			t.info.Default = uintOf(e.data) != 0
		case idDefaultDur:
			if v := uintOf(e.data); v < math.MaxInt64 {
				t.defaultDur = time.Duration(v)
			}
		case idLanguage:
			lang = stringOf(e.data)
		case idLangBCP47:
			bcp = stringOf(e.data)
		case idCodecID:
			codecID = stringOf(e.data)
		case idCodecPriv:
			t.info.CodecPrivate = append([]byte(nil), e.data...)
		case idCodecDelay:
			delay = uintOf(e.data)
		case idEncodings:
			encodings = e.data
		case idVideo:
			return children(e.data, func(v elem) error {
				switch v.id {
				case idPixelW:
					t.info.Width = int(min(uintOf(v.data), 1<<20))
				case idPixelH:
					t.info.Height = int(min(uintOf(v.data), 1<<20))
				case idDisplayW:
					dispW = min(uintOf(v.data), 1<<20)
				case idDisplayH:
					dispH = min(uintOf(v.data), 1<<20)
				case idDisplayUnit:
					dispUnit = uintOf(v.data)
				case idFrameRate:
					frameRate = floatOf(v.data)
				case idProjection:
					turn, err := turnOf(v.data)
					t.info.Turn = turn
					return err
				}
				return nil
			})
		case idAudio:
			return children(e.data, func(a elem) error {
				switch a.id {
				case idSampleRate:
					if f := floatOf(a.data); f > 0 && f < 1e7 {
						t.info.SampleRate = int(f)
					}
				case idChannels:
					t.info.Channels = int(min(uintOf(a.data), 255))
				}
				return nil
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if num == 0 {
		return nil, nil // not a track one can refer to
	}
	if num > math.MaxInt32 {
		return nil, errf("track number %d", num)
	}
	t.info.ID = int(num)
	switch typ {
	case 1:
		t.info.Kind = media.KindVideo
	case 2:
		t.info.Kind = media.KindAudio
	case 0x11:
		t.info.Kind = media.KindSubtitle
	}
	t.info.Codec, t.info.CodecName = codecOf(codecID)
	if bcp != "" {
		t.info.Language = bcp
	} else {
		t.info.Language = bcp47(lang)
	}
	if t.info.Kind == media.KindVideo {
		if t.defaultDur > 0 {
			t.info.FrameRate = 1e9 / float64(t.defaultDur)
		} else if frameRate > 0 && frameRate < 1e6 {
			t.info.FrameRate = frameRate
		}
		if dispW > 0 && dispH > 0 {
			if dispUnit == 0 {
				t.info.DisplayWidth, t.info.DisplayHeight = int(dispW), int(dispH)
			} else if t.info.Height > 0 {
				// An aspect ratio: the height stays.
				w := uint64(t.info.Height) * dispW / dispH
				if w > 0 && w < 1<<20 {
					t.info.DisplayWidth, t.info.DisplayHeight = int(w), t.info.Height
				}
			}
		}
	}
	if delay < uint64(time.Hour) {
		t.delay = time.Duration(delay)
	}
	if err := t.readEncodings(encodings, &d.z, budget); err != nil {
		return nil, err
	}
	if t.info.Codec == media.Opus {
		t.info.SampleRate = 48000
		if p := t.info.CodecPrivate; len(p) >= 12 && string(p[:8]) == "OpusHead" {
			t.info.PreSkip = int(binary.LittleEndian.Uint16(p[10:]))
		} else if delay > 0 {
			t.info.PreSkip = int(min(delay, 1e10) * 48000 / 1e9)
		}
	}
	return t, nil
}

// readEncodings takes the header stripping and the zlib compression of a
// track; an encrypted one cannot be played and says so in its codec name.
// A CodecPrivate that inflates to more than budget bytes is an error.
func (t *track) readEncodings(b []byte, z *inflater, budget int64) error {
	return children(b, func(e elem) error {
		if e.id != idEncoding {
			return nil
		}
		scope, typ := uint64(1), uint64(0)
		algo := uint64(0)
		var settings []byte
		_ = children(e.data, func(c elem) error {
			switch c.id {
			case idEncScope:
				scope = uintOf(c.data)
			case idEncType:
				typ = uintOf(c.data)
			case idCompression:
				_ = children(c.data, func(c elem) error {
					switch c.id {
					case idCompAlgo:
						algo = uintOf(c.data)
					case idCompSetting:
						settings = c.data
					}
					return nil
				})
			}
			return nil
		})
		switch {
		case typ != 0:
			t.info.Codec = media.CodecUnknown
			t.info.CodecName += " (encrypted)"
		case algo == 3:
			if scope&1 != 0 {
				t.strip = append([]byte(nil), settings...)
			}
		case algo == 0:
			if scope&1 != 0 {
				t.zlib = true
			}
			if scope&2 != 0 && t.info.CodecPrivate != nil {
				n, err := z.size(t.info.CodecPrivate, budget)
				if err != nil {
					return err
				}
				if n < 0 {
					return errf("CodecPrivates of more than %d bytes", maxHeader)
				}
				if t.info.CodecPrivate, err = z.inflate(t.info.CodecPrivate, n); err != nil {
					return err
				}
			}
		default:
			t.info.Codec = media.CodecUnknown
			t.info.CodecName += " (compressed)"
		}
		return nil
	})
}

// inflater undoes zlib in two passes: the first measures what the data
// inflates to and reads nothing past a limit, so that data over its budget
// allocates nothing, and the second inflates into a slice of that size,
// with no growing. Its decompressor is reused.
type inflater struct {
	zr io.ReadCloser
}

func (z *inflater) reader(b []byte) (io.Reader, error) {
	if z.zr == nil {
		zr, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, errf("zlib: %v", err)
		}
		z.zr = zr
		return zr, nil
	}
	if err := z.zr.(zlib.Resetter).Reset(bytes.NewReader(b), nil); err != nil {
		return nil, errf("zlib: %v", err)
	}
	return z.zr, nil
}

// size is how many bytes b inflates to, -1 when more than limit; damaged
// data is an error.
func (z *inflater) size(b []byte, limit int64) (int64, error) {
	r, err := z.reader(b)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(io.Discard, io.LimitReader(r, limit+1))
	if err != nil {
		return 0, errf("zlib: %v", err)
	}
	if n > limit {
		return -1, nil
	}
	return n, nil
}

// inflate inflates b, which size measured at n bytes.
func (z *inflater) inflate(b []byte, n int64) ([]byte, error) {
	r, err := z.reader(b)
	if err != nil {
		return nil, err
	}
	out := make([]byte, n)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, errf("zlib: %v", err)
	}
	return out, nil
}

// codecOf maps a CodecID.
func codecOf(id string) (media.Codec, string) {
	switch id {
	case "V_VP8":
		return media.VP8, "VP8"
	case "V_VP9":
		return media.VP9, "VP9"
	case "V_AV1":
		return media.AV1, "AV1"
	case "V_MPEG4/ISO/AVC":
		return media.H264, "H.264"
	case "V_MPEGH/ISO/HEVC":
		return media.HEVC, "H.265"
	case "A_OPUS":
		return media.Opus, "Opus"
	case "A_VORBIS":
		return media.Vorbis, "Vorbis"
	}
	names := map[string]string{
		"V_MPEGI/ISO/VVC":    "H.266",
		"V_MPEG4/ISO/ASP":    "MPEG-4 Visual",
		"V_MPEG2":            "MPEG-2",
		"V_THEORA":           "Theora",
		"V_MS/VFW/FOURCC":    "VfW",
		"A_MPEG/L3":          "MP3",
		"A_MPEG/L2":          "MP2",
		"A_AC3":              "AC-3",
		"A_EAC3":             "E-AC-3",
		"A_DTS":              "DTS",
		"A_FLAC":             "FLAC",
		"A_TRUEHD":           "TrueHD",
		"A_ALAC":             "ALAC",
		"S_TEXT/UTF8":        "SubRip",
		"S_TEXT/ASS":         "ASS",
		"S_TEXT/SSA":         "SSA",
		"S_TEXT/WEBVTT":      "WebVTT",
		"S_HDMV/PGS":         "PGS",
		"S_VOBSUB":           "VobSub",
		"D_WEBVTT/SUBTITLES": "WebVTT",
	}
	if n, ok := names[id]; ok {
		return media.CodecUnknown, n
	}
	switch {
	case strings.HasPrefix(id, "A_AAC"):
		return media.AAC, "AAC"
	case strings.HasPrefix(id, "A_PCM"):
		return media.CodecUnknown, "PCM"
	case id == "":
		return media.CodecUnknown, "unknown"
	}
	return media.CodecUnknown, id
}

// bcp47 turns the ISO 639-2 code of a track into a BCP 47 tag: the
// two-letter code of the common languages, the code as it is otherwise.
// "und" is "".
func bcp47(s string) string {
	s = strings.ToLower(s)
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s = s[:i] // a country code (eng-us)
	}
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
	"msa": "ms", "ben": "bn", "tam": "ta", "tel": "te", "urd": "ur",
	"baq": "eu", "eus": "eu", "glg": "gl", "ice": "is", "isl": "is", "nob": "nb",
	"nno": "nn",
}

// readTags keeps the tags that apply to the whole file, and the DURATION
// that ffmpeg writes for each track.
func (d *demuxer) readTags(b []byte) {
	_ = children(b, func(e elem) error {
		if e.id != idTag {
			return nil
		}
		var trackUID uint64
		global := true
		var simple []elem
		_ = children(e.data, func(c elem) error {
			switch c.id {
			case idTargets:
				_ = children(c.data, func(t elem) error {
					switch t.id {
					case idTagTrackUID:
						trackUID = uintOf(t.data)
						global = global && trackUID == 0
					case idTagEdition, idTagChapter, idTagAttach:
						global = global && uintOf(t.data) == 0
					}
					return nil
				})
			case idSimpleTag:
				if len(simple) < 1024 {
					simple = append(simple, c)
				}
			}
			return nil
		})
		for _, s := range simple {
			var name, value string
			_ = children(s.data, func(c elem) error {
				switch c.id {
				case idTagName:
					name = strings.ToLower(stringOf(c.data))
				case idTagString:
					value = stringOf(c.data)
				}
				return nil
			})
			if name == "" || value == "" {
				continue
			}
			if global {
				if _, ok := d.tags[name]; !ok {
					d.tags[name] = value
				}
				continue
			}
			if name == "duration" && trackUID != 0 {
				for _, t := range d.tracks {
					if t.uid == trackUID && t.info.Duration == 0 {
						t.info.Duration = parseClock(value)
					}
				}
			}
		}
		return nil
	})
}

// parseClock reads HH:MM:SS.nnnnnnnnn, 0 when it is not that. The fields
// are bounded so that their sum fits in a time.Duration: 10^6 hours
// (3.6·10^18 ns), 10^6 minutes (6·10^16) and 10^9 seconds (10^18) stay
// under 9.2·10^18.
func parseClock(s string) time.Duration {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil || h < 0 || h > 1e6 ||
		m < 0 || m > 1e6 || !(sec >= 0 && sec <= 1e9) { // NaN fails too
		return 0
	}
	whole := int64(sec)
	frac := sec - float64(whole)
	if i := strings.IndexByte(parts[2], '.'); i >= 0 {
		// Exact nanoseconds when they are written.
		digits := parts[2][i+1:]
		if len(digits) > 9 {
			digits = digits[:9]
		}
		if n, err := strconv.Atoi(digits + strings.Repeat("0", 9-len(digits))); err == nil {
			return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute +
				time.Duration(whole)*time.Second + time.Duration(n)
		}
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute +
		time.Duration(float64(whole)*1e9+frac*1e9)
}

func (d *demuxer) Tracks() []media.Track {
	out := make([]media.Track, len(d.tracks))
	for i, t := range d.tracks {
		out[i] = t.info
		out[i].CodecPrivate = append([]byte(nil), t.info.CodecPrivate...)
	}
	return out
}

func (d *demuxer) Duration() time.Duration { return d.duration }

func (d *demuxer) Tags() map[string]string {
	out := make(map[string]string, len(d.tags))
	for k, v := range d.tags {
		out[k] = v
	}
	return out
}

// Close ends the demuxer; the source stays open.
func (d *demuxer) Close() error { d.closed = true; return nil }

// turnOf is how a Projection element turns the picture. As in ffmpeg and in
// Chromium, that is the roll of a flat one, counterclockwise and in quarters, with
// a yaw of 180 degrees for a picture that is mirrored before.
func turnOf(b []byte) (orient.Turn, error) {
	var typ uint64
	var yaw, pitch, roll float64
	err := children(b, func(e elem) error {
		switch e.id {
		case idProjType:
			typ = uintOf(e.data)
		case idProjYaw:
			yaw = floatOf(e.data)
		case idProjPitch:
			pitch = floatOf(e.data)
		case idProjRoll:
			roll = floatOf(e.data)
		}
		return nil
	})
	var t orient.Turn
	if err != nil || typ != 0 || pitch != 0 || yaw != 0 && math.Abs(yaw) != 180 || math.Mod(roll, 90) != 0 {
		return t, err
	}
	t.FlipX = yaw != 0
	for range (int(math.Mod(roll, 360))/90 + 4) % 4 {
		t = t.Then(orient.Turn{Swap: true, FlipY: true})
	}
	return t, nil
}
