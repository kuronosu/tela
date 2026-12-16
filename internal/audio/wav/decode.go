// Package wav reads and writes WAV files (ADR-338): RIFF, and RF64 and BW64
// for the ones above 4 GB; integer PCM of 8 (unsigned), 16, 24 and 32 bits,
// IEEE float of 32 and 64 bits, A-law and mu-law, alone or inside
// WAVE_FORMAT_EXTENSIBLE.
//
// The channels of a file are in increasing order of the bits of its channel
// mask, which is the WAVE order that package pcm uses, so no remapping is
// needed whatever the mask says.
//
// A source that is also an io.Seeker gives a decoder that seeks and knows its
// length, reads the tags that follow the samples, and finds a fmt chunk
// after the data. Any other source is read once, forward only.
package wav

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Format tags.
const (
	tagPCM        = 0x0001
	tagFloat      = 0x0003
	tagALaw       = 0x0006
	tagMuLaw      = 0x0007
	tagExtensible = 0xFFFE
)

// sampleKind is how the samples of the data chunk are stored.
type sampleKind uint8

const (
	kindU8 sampleKind = iota
	kindS16
	kindS24
	kindS32
	kindF32
	kindF64
	kindALaw
	kindMuLaw
)

// bytesPerSample of each kind.
var kindBytes = [...]int{kindU8: 1, kindS16: 2, kindS24: 3, kindS32: 4, kindF32: 4, kindF64: 8, kindALaw: 1, kindMuLaw: 1}

// bufFrames is how many frames the read buffer holds.
const bufFrames = 2048

// maxChunkRead is the most of a chunk that is read into memory (fmt, LIST).
const maxChunkRead = 1 << 20

type decoder struct {
	r    io.Reader
	seek io.Seeker // nil when r cannot seek
	f    pcm.Format
	tags pcm.Tags
	kind sampleKind
	blk  int // bytes per frame

	base      int64 // position of the RIFF header in the seeker
	dataStart int64 // absolute position of the first sample (seekers)
	dataLen   int64 // bytes of samples; -1 reads to the end of the source
	remaining int64 // bytes not read yet, -1 unbounded
	frames    int64 // total, -1 unknown
	pos       int64 // frame of the next Read

	buf       []byte
	off, have int // buf[off:have] holds bytes read and not decoded
	err       error
}

// NewDecoder reads the header of a WAV file from r and returns a decoder of
// its samples. It seeks when r is an io.Seeker.
func NewDecoder(r io.Reader) (pcm.Decoder, error) {
	d := &decoder{r: r, dataLen: -1}
	if s, ok := r.(io.Seeker); ok {
		d.seek = s
	}
	if err := d.readHeader(); err != nil {
		return nil, err
	}
	d.buf = make([]byte, bufFrames*d.blk)
	return d, nil
}

func (d *decoder) Format() pcm.Format { return d.f }
func (d *decoder) Length() int64      { return d.frames }
func (d *decoder) Tags() pcm.Tags     { return d.tags }

// reader counts what is read from the source, so a source that cannot seek
// still has a position.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (d *decoder) readHeader() error {
	c := &counter{r: d.r}
	var start int64
	var fileEnd int64 = -1
	if d.seek != nil {
		var err error
		start, err = d.seek.Seek(0, io.SeekCurrent)
		if err != nil {
			d.seek = nil
		} else if end, err := d.seek.Seek(0, io.SeekEnd); err != nil {
			d.seek = nil
		} else {
			fileEnd = end
			if _, err := d.seek.Seek(start, io.SeekStart); err != nil {
				return err
			}
		}
	}
	d.base = start

	var head [12]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return fmt.Errorf("wav: %w: the file ends before its header (%v)", pcm.ErrFormat, err)
	}
	var big64 bool
	switch string(head[0:4]) {
	case "RIFF":
	case "RF64", "BW64":
		big64 = true
	case "RIFX":
		return fmt.Errorf("wav: %w: big-endian RIFX files", pcm.ErrUnsupported)
	default:
		return fmt.Errorf("wav: %w: it does not start with RIFF, RF64 or BW64", pcm.ErrFormat)
	}
	if string(head[8:12]) != "WAVE" {
		return fmt.Errorf("wav: %w: the RIFF file is not of type WAVE", pcm.ErrFormat)
	}

	var (
		haveFmt, haveData bool
		ds64Data          int64 = -1
		dataSize          uint32
		dataPos           int64 // relative to base
	)
	for {
		var ch [8]byte
		if _, err := io.ReadFull(c, ch[:]); err != nil {
			break // end of the file
		}
		id := string(ch[0:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "ds64":
			var b [28]byte
			if size < 28 {
				return fmt.Errorf("wav: %w: the ds64 chunk has %d bytes, not 28", pcm.ErrFormat, size)
			}
			if _, err := io.ReadFull(c, b[:]); err != nil {
				return fmt.Errorf("wav: %w: truncated ds64 chunk", pcm.ErrFormat)
			}
			ds64Data = int64(binary.LittleEndian.Uint64(b[8:16]))
			if ds64Data < 0 {
				ds64Data = -1
			}
			if err := d.skip(c, size-28+size&1); err != nil {
				goto done
			}
		case "fmt ":
			if size < 16 {
				return fmt.Errorf("wav: %w: the fmt chunk has %d bytes, at least 16 are needed", pcm.ErrFormat, size)
			}
			n := min(size, 40)
			b := make([]byte, n)
			if _, err := io.ReadFull(c, b); err != nil {
				return fmt.Errorf("wav: %w: truncated fmt chunk", pcm.ErrFormat)
			}
			if err := d.parseFmt(b); err != nil {
				return err
			}
			haveFmt = true
			if err := d.skip(c, size-n+size&1); err != nil {
				goto done
			}
		case "data":
			if haveData {
				if err := d.skip(c, size+size&1); err != nil {
					goto done
				}
				continue
			}
			haveData = true
			dataPos = c.n
			dataSize = uint32(size)
			if big64 && dataSize == 0xFFFFFFFF && ds64Data >= 0 {
				d.dataLen = ds64Data
			} else if dataSize == 0 || dataSize == 0xFFFFFFFF {
				d.dataLen = -1
			} else {
				d.dataLen = size
			}
			if haveFmt && d.seek == nil {
				goto done
			}
			if d.seek == nil {
				return fmt.Errorf("wav: %w: the data chunk comes before the fmt chunk, which a source that cannot seek does not allow", pcm.ErrUnsupported)
			}
			// Look for the rest (fmt after the data, LIST at the end),
			// unless the data runs to the end.
			if d.dataLen < 0 || dataPos+d.dataLen+d.dataLen&1 >= fileEnd-start {
				goto done
			}
			if _, err := d.seek.Seek(start+dataPos+d.dataLen+d.dataLen&1, io.SeekStart); err != nil {
				return err
			}
			c.n = dataPos + d.dataLen + d.dataLen&1
		case "LIST":
			if size < 4 {
				if err := d.skip(c, size+size&1); err != nil {
					goto done
				}
				continue
			}
			n := min(size, maxChunkRead)
			b := make([]byte, 0, min(n, 4096))
			b, err := readUpTo(c, b, n)
			if err != nil || int64(len(b)) < n {
				goto done
			}
			if string(b[:4]) == "INFO" {
				d.parseInfo(b[4:])
			}
			if err := d.skip(c, size-n+size&1); err != nil {
				goto done
			}
		default:
			if err := d.skip(c, size+size&1); err != nil {
				goto done
			}
		}
	}
done:
	if !haveFmt {
		return fmt.Errorf("wav: %w: there is no fmt chunk", pcm.ErrFormat)
	}
	if !haveData {
		return fmt.Errorf("wav: %w: there is no data chunk", pcm.ErrFormat)
	}

	if d.seek != nil {
		d.dataStart = start + dataPos
		avail := fileEnd - d.dataStart
		if avail < 0 {
			avail = 0
		}
		if d.dataLen < 0 || d.dataLen > avail {
			d.dataLen = avail
		}
		if _, err := d.seek.Seek(d.dataStart, io.SeekStart); err != nil {
			return err
		}
	}
	d.remaining = d.dataLen
	if d.dataLen >= 0 {
		d.frames = d.dataLen / int64(d.blk)
	} else {
		d.frames = -1
	}
	return nil
}

// skip discards n bytes of the source.
func (d *decoder) skip(c *counter, n int64) error {
	if n <= 0 {
		return nil
	}
	if d.seek != nil {
		pos, err := d.seek.Seek(n, io.SeekCurrent)
		if err != nil {
			return err
		}
		c.n = pos - d.base
		return nil
	}
	m, err := io.CopyN(io.Discard, c, n)
	if m < n && err == nil {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// readUpTo reads n bytes into b, growing it only with what the source gives.
func readUpTo(r io.Reader, b []byte, n int64) ([]byte, error) {
	lr := io.LimitReader(r, n)
	var tmp [4096]byte
	for int64(len(b)) < n {
		m, err := lr.Read(tmp[:])
		b = append(b, tmp[:m]...)
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			return b, err
		}
	}
	return b, nil
}

var subFormatSuffix = [14]byte{0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}

func (d *decoder) parseFmt(b []byte) error {
	le := binary.LittleEndian
	tag := int(le.Uint16(b[0:2]))
	ch := int(le.Uint16(b[2:4]))
	rate := int(le.Uint32(b[4:8]))
	align := int(le.Uint16(b[12:14]))
	bits := int(le.Uint16(b[14:16]))
	extensible := false
	if tag == tagExtensible {
		if len(b) < 40 {
			return fmt.Errorf("wav: %w: an extensible fmt chunk that is too short", pcm.ErrFormat)
		}
		if int(le.Uint16(b[16:18])) < 22 {
			return fmt.Errorf("wav: %w: an extensible fmt chunk without its extension", pcm.ErrFormat)
		}
		if string(b[26:40]) != string(subFormatSuffix[:]) {
			return fmt.Errorf("wav: %w: an extensible sub-format that is not a standard one", pcm.ErrUnsupported)
		}
		tag = int(le.Uint16(b[24:26]))
		extensible = true
		mask := le.Uint32(b[20:24])
		if mask != 0 && popcount(mask) != ch {
			return fmt.Errorf("wav: %w: a channel mask of %d speakers for %d channels", pcm.ErrFormat, popcount(mask), ch)
		}
	}
	f := pcm.Format{Rate: rate, Channels: ch}
	if err := f.Check(); err != nil {
		return fmt.Errorf("wav: %w", err)
	}
	if bits == 0 && align > 0 && ch > 0 {
		bits = align / ch * 8
	}
	var kind sampleKind
	switch tag {
	case tagPCM:
		nb := (bits + 7) / 8
		if extensible {
			nb = bits / 8
		}
		switch nb {
		case 1:
			kind = kindU8
		case 2:
			kind = kindS16
		case 3:
			kind = kindS24
		case 4:
			kind = kindS32
		default:
			return fmt.Errorf("wav: %w: PCM of %d bits", pcm.ErrUnsupported, bits)
		}
	case tagFloat:
		switch bits {
		case 32:
			kind = kindF32
		case 64:
			kind = kindF64
		default:
			return fmt.Errorf("wav: %w: float of %d bits (32 and 64 are read)", pcm.ErrUnsupported, bits)
		}
	case tagALaw, tagMuLaw:
		if bits != 8 {
			return fmt.Errorf("wav: %w: G.711 of %d bits", pcm.ErrUnsupported, bits)
		}
		kind = kindALaw
		if tag == tagMuLaw {
			kind = kindMuLaw
		}
	default:
		return fmt.Errorf("wav: %w: format tag 0x%04x (PCM, float, A-law and mu-law are read)", pcm.ErrUnsupported, tag)
	}
	d.f = f
	d.kind = kind
	d.blk = ch * kindBytes[kind]
	return nil
}

func popcount(x uint32) int {
	n := 0
	for ; x != 0; x &= x - 1 {
		n++
	}
	return n
}

func (d *decoder) parseInfo(b []byte) {
	for len(b) >= 8 {
		id := string(b[:4])
		n := int(binary.LittleEndian.Uint32(b[4:8]))
		b = b[8:]
		if n < 0 || n > len(b) {
			n = len(b)
		}
		v := strings.TrimSpace(strings.Trim(string(b[:n]), "\x00"))
		switch id {
		case "INAM":
			d.tags.Title = v
		case "IART":
			d.tags.Artist = v
		case "IPRD":
			d.tags.Album = v
		case "ITRK", "IPRT":
			if i := strings.IndexByte(v, '/'); i >= 0 {
				v = v[:i]
			}
			if t, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && t > 0 {
				d.tags.Track = t
			}
		}
		n += n & 1
		if n > len(b) {
			n = len(b)
		}
		b = b[n:]
	}
}

// fill reads once from the source into buf.
func (d *decoder) fill() error {
	if d.err != nil {
		return d.err
	}
	if d.off > 0 {
		d.have = copy(d.buf, d.buf[d.off:d.have])
		d.off = 0
	}
	room := len(d.buf) - d.have
	if d.remaining >= 0 && int64(room) > d.remaining {
		room = int(d.remaining)
	}
	if room <= 0 {
		d.err = io.EOF
		return d.err
	}
	for tries := 0; tries < 100; tries++ {
		m, err := d.r.Read(d.buf[d.have : d.have+room])
		d.have += m
		if d.remaining >= 0 {
			d.remaining -= int64(m)
		}
		if err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			if m > 0 && err != io.EOF {
				d.err = err
				return nil
			}
			d.err = err
			if m > 0 {
				return nil
			}
			return err
		}
		if m > 0 {
			return nil
		}
	}
	d.err = io.ErrNoProgress
	return d.err
}

func (d *decoder) Read(dst []float32) (int, error) {
	ch := d.f.Channels
	want := len(dst) / ch
	n := 0
	for n < want {
		avail := (d.have - d.off) / d.blk
		if avail == 0 {
			if n > 0 {
				break
			}
			if err := d.fill(); err != nil {
				if err == io.EOF {
					return 0, io.EOF
				}
				return 0, err
			}
			continue
		}
		m := min(avail, want-n)
		d.convert(dst[n*ch:(n+m)*ch], d.buf[d.off:d.off+m*d.blk])
		d.off += m * d.blk
		n += m
	}
	d.pos += int64(n)
	return n, nil
}

// convert decodes whole frames of src into dst.
func (d *decoder) convert(dst []float32, src []byte) {
	switch d.kind {
	case kindU8:
		for i := range dst {
			dst[i] = float32(int32(src[i])-128) * (1.0 / 128)
		}
	case kindS16:
		for i := range dst {
			dst[i] = float32(int16(binary.LittleEndian.Uint16(src[i*2:]))) * (1.0 / 32768)
		}
	case kindS24:
		for i := range dst {
			v := int32(uint32(src[i*3])<<8|uint32(src[i*3+1])<<16|uint32(src[i*3+2])<<24) >> 8
			dst[i] = float32(v) * (1.0 / 8388608)
		}
	case kindS32:
		for i := range dst {
			dst[i] = float32(int32(binary.LittleEndian.Uint32(src[i*4:]))) * (1.0 / 2147483648)
		}
	case kindF32:
		for i := range dst {
			dst[i] = math.Float32frombits(binary.LittleEndian.Uint32(src[i*4:]))
		}
	case kindF64:
		for i := range dst {
			dst[i] = float32(math.Float64frombits(binary.LittleEndian.Uint64(src[i*8:])))
		}
	case kindALaw:
		for i := range dst {
			dst[i] = float32(alaw[src[i]]) * (1.0 / 32768)
		}
	case kindMuLaw:
		for i := range dst {
			dst[i] = float32(mulaw[src[i]]) * (1.0 / 32768)
		}
	}
}

func (d *decoder) SeekFrame(frame int64) error {
	if d.seek == nil {
		return pcm.ErrNotSeekable
	}
	if frame < 0 {
		return fmt.Errorf("wav: cannot seek to frame %d, before the start", frame)
	}
	if d.frames >= 0 && frame > d.frames {
		frame = d.frames
	}
	if _, err := d.seek.Seek(d.dataStart+frame*int64(d.blk), io.SeekStart); err != nil {
		return err
	}
	d.remaining = d.dataLen - frame*int64(d.blk)
	d.off, d.have = 0, 0
	d.err = nil
	d.pos = frame
	return nil
}

// Tables of G.711, per ITU-T G.711.
var alaw, mulaw [256]int16

func init() {
	for i := 0; i < 256; i++ {
		u := ^i
		t := ((u & 0x0F) << 3) + 0x84
		t <<= uint((u & 0x70) >> 4)
		if u&0x80 != 0 {
			mulaw[i] = int16(0x84 - t)
		} else {
			mulaw[i] = int16(t - 0x84)
		}

		a := i ^ 0x55
		t = (a & 0x0F) << 4
		seg := (a & 0x70) >> 4
		switch seg {
		case 0:
			t += 8
		case 1:
			t += 0x108
		default:
			t += 0x108
			t <<= uint(seg - 1)
		}
		if a&0x80 != 0 {
			alaw[i] = int16(t)
		} else {
			alaw[i] = int16(-t)
		}
	}
}
