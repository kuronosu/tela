package matroska

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

// Element IDs (RFC 9559), with their marker bits.
const (
	idEBML        = 0x1A45DFA3
	idDocType     = 0x4282
	idSegment     = 0x18538067
	idSeekHead    = 0x114D9B74
	idSeek        = 0x4DBB
	idSeekID      = 0x53AB
	idSeekPos     = 0x53AC
	idInfo        = 0x1549A966
	idTimescale   = 0x2AD7B1
	idDuration    = 0x4489
	idTitle       = 0x7BA9
	idTracks      = 0x1654AE6B
	idTrackEntry  = 0xAE
	idTrackNumber = 0xD7
	idTrackUID    = 0x73C5
	idTrackType   = 0x83
	idFlagEnabled = 0xB9
	idFlagDefault = 0x88
	idDefaultDur  = 0x23E383
	idLanguage    = 0x22B59C
	idLangBCP47   = 0x22B59D
	idCodecID     = 0x86
	idCodecPriv   = 0x63A2
	idCodecDelay  = 0x56AA
	idVideo       = 0xE0
	idPixelW      = 0xB0
	idPixelH      = 0xBA
	idDisplayW    = 0x54B0
	idDisplayH    = 0x54BA
	idDisplayUnit = 0x54B2
	idFrameRate   = 0x2383E3
	idProjection  = 0x7670
	idProjType    = 0x7671
	idProjYaw     = 0x7673
	idProjPitch   = 0x7674
	idProjRoll    = 0x7675
	idAudio       = 0xE1
	idSampleRate  = 0xB5
	idChannels    = 0x9F
	idEncodings   = 0x6D80
	idEncoding    = 0x6240
	idEncScope    = 0x5032
	idEncType     = 0x5033
	idCompression = 0x5034
	idCompAlgo    = 0x4254
	idCompSetting = 0x4255
	idCluster     = 0x1F43B675
	idTimestamp   = 0xE7
	idPosition    = 0xA7
	idPrevSize    = 0xAB
	idSimpleBlock = 0xA3
	idBlockGroup  = 0xA0
	idBlock       = 0xA1
	idBlockDur    = 0x9B
	idRefBlock    = 0xFB
	idCues        = 0x1C53BB6B
	idCuePoint    = 0xBB
	idCueTime     = 0xB3
	idCuePos      = 0xB7
	idCueTrack    = 0xF7
	idCueCluster  = 0xF1
	idChapters    = 0x1043A770
	idAttachments = 0x1941A469
	idTags        = 0x1254C367
	idTag         = 0x7373
	idTargets     = 0x63C0
	idTagTrackUID = 0x63C5
	idTagEdition  = 0x63C9
	idTagChapter  = 0x63C4
	idTagAttach   = 0x63C6
	idSimpleTag   = 0x67C8
	idTagName     = 0x45A3
	idTagString   = 0x4487
	idVoid        = 0xEC
	idCRC32       = 0xBF
)

// level1 is whether id is a child of the Segment.
func level1(id uint32) bool {
	switch id {
	case idSeekHead, idInfo, idTracks, idCluster, idCues, idChapters, idAttachments, idTags:
		return true
	}
	return false
}

func errf(format string, a ...any) error {
	return fmt.Errorf("matroska: "+format+": %w", append(a, media.ErrFormat)...)
}

// header is an element's header in the file.
type header struct {
	id   uint32
	pos  int64 // of the header
	data int64 // of the content
	size int64 // of the content, -1 when unknown
}

func (h header) end() int64 {
	if h.size < 0 {
		return -1
	}
	return h.data + h.size
}

// readVint reads a variable-length integer: its value with the marker bit
// (an ID) or without (a size), and its length. A size of all ones is
// unknown (-1).
func readVint(r *cio.Reader, id bool) (uint64, int, error) {
	b, err := r.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	n := 1
	for n <= 8 && b&(0x80>>(n-1)) == 0 {
		n++
	}
	if n > 8 || id && n > 4 {
		return 0, 0, errf("bad variable-length integer %#x", b)
	}
	v := uint64(b)
	if !id {
		v &= 0xff >> n
	}
	allOnes := v == 0xff>>n
	for i := 1; i < n; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, 0, io.ErrUnexpectedEOF
		}
		allOnes = allOnes && c == 0xff
		v = v<<8 | uint64(c)
	}
	if !id && allOnes {
		return math.MaxUint64, n, nil
	}
	return v, n, nil
}

// readHeader reads the header of the element at the reader's position.
// io.EOF when there is nothing, io.ErrUnexpectedEOF when it is cut.
func readHeader(r *cio.Reader) (header, error) {
	h := header{pos: r.Pos()}
	id, _, err := readVint(r, true)
	if err != nil {
		return h, err
	}
	size, _, err := readVint(r, false)
	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return h, err
	}
	h.id, h.data = uint32(id), r.Pos()
	if size == math.MaxUint64 {
		h.size = -1
	} else if size > 1<<56 {
		return h, errf("element %#x of %d bytes", id, size)
	} else {
		h.size = int64(size)
	}
	return h, nil
}

// vint reads a variable-length integer from b: value, length (0 when bad).
func vint(b []byte, id bool) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	n := 1
	for n <= 8 && b[0]&(0x80>>(n-1)) == 0 {
		n++
	}
	if n > 8 || n > len(b) || id && n > 4 {
		return 0, 0
	}
	v := uint64(b[0])
	if !id {
		v &= 0xff >> n
	}
	allOnes := v == 0xff>>n
	for i := 1; i < n; i++ {
		allOnes = allOnes && b[i] == 0xff
		v = v<<8 | uint64(b[i])
	}
	if !id && allOnes {
		return math.MaxUint64, n
	}
	return v, n
}

// elem is an element held in memory.
type elem struct {
	id   uint32
	data []byte
	pos  int // of its header in the buffer it came from
}

// children calls fn for each element of b. An element of unknown size, or
// one that runs past b, takes the rest of b: a cut file keeps what it has.
func children(b []byte, fn func(elem) error) error {
	off := 0
	for off < len(b) {
		id, n := vint(b[off:], true)
		if n == 0 {
			return errf("bad element ID")
		}
		size, m := vint(b[off+n:], false)
		if m == 0 {
			return errf("bad element size")
		}
		start := off + n + m
		end := len(b)
		if size != math.MaxUint64 && size <= uint64(len(b)-start) {
			end = start + int(size)
		}
		if err := fn(elem{uint32(id), b[start:end], off}); err != nil {
			return err
		}
		off = end
	}
	return nil
}

func uintOf(b []byte) uint64 {
	if len(b) > 8 {
		b = b[len(b)-8:]
	}
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func floatOf(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

// maxString bounds a string element.
const maxString = 4 << 10

func stringOf(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	if len(b) > maxString {
		b = b[:maxString]
	}
	return strings.ToValidUTF8(string(b), string(utf8.RuneError))
}
