package aac

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// adts is the demuxer of a file of ADTS frames (ISO/IEC 14496-3, 1.A.3), a .aac
// or a network radio. Its packets are the frames without their headers, which
// repeat what the CodecPrivate of the track says.
type adts struct {
	src   media.Source
	seek  bool
	r     *bufio.Reader
	track media.Track
	c     config
	next  int64 // the frame that r is at
	// index has the offset of every stride-th frame, and count is how many
	// there are, when the source seeks.
	index []int64
	count int64
}

// stride: an hour is 160,000 frames.
const stride = 32

type adtsHeader struct {
	profile, rate, layout int
	head, size            int // of the header, and of the frame with it
	blocks                int
}

func parseADTS(b []byte) (h adtsHeader, ok bool) {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xf6 != 0xf0 {
		return h, false
	}
	h = adtsHeader{
		profile: int(b[2] >> 6), rate: int(b[2] >> 2 & 15), layout: int(b[2]&1)<<2 | int(b[3]>>6),
		head: 7, size: int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5), blocks: int(b[6]&3) + 1,
	}
	if b[1]&1 == 0 {
		h.head = 9 // a checksum
	}
	return h, h.rate < len(rates) && h.size > h.head
}

// openADTS reads the headers of all the frames if src can seek, which tell how
// long the file lasts and where its places are.
func openADTS(src media.Source, seek bool) (*adts, error) {
	d := &adts{src: src, seek: seek, r: bufio.NewReaderSize(src, 16<<10)}
	h, _, err := d.header()
	if err != nil {
		return nil, fmt.Errorf("%w: no ADTS frame", media.ErrFormat)
	}
	if h.blocks > 1 { // later it is damage
		return nil, fmt.Errorf("%w: ADTS frames of several blocks", media.ErrUnsupported)
	}
	asc := uint16(h.profile+1)<<11 | uint16(h.rate)<<7 | uint16(h.layout)<<3
	d.track = media.Track{ID: 1, Kind: media.KindAudio, Codec: media.AAC, CodecName: "AAC", Default: true,
		CodecPrivate: []byte{byte(asc >> 8), byte(asc)}}
	if d.c, err = parseConfig(d.track.CodecPrivate); err != nil {
		return nil, err
	}
	d.track.SampleRate, d.track.Channels = d.c.coreRate, d.c.channels
	if !seek {
		return d, nil
	}
	start, err := src.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	at := start - int64(d.r.Buffered())
	for {
		h, skipped, err := d.header()
		if err != nil {
			break
		}
		at += skipped
		if d.count%stride == 0 {
			d.index = append(d.index, at)
		}
		if n, _ := d.r.Discard(h.size); n < h.size {
			break // cut
		}
		at += int64(h.size)
		d.count++
	}
	d.track.Duration = d.time(d.count)
	_, err = d.Seek(0)
	return d, err
}

// time is where the frame n starts.
func (d *adts) time(n int64) time.Duration {
	r := int64(d.c.coreRate)
	n *= frame
	return time.Duration(n/r)*time.Second + time.Duration(n%r)*time.Second/time.Duration(r)
}

// header reads the header of the next frame, which it does not take, after the
// skipped bytes that are between the two: damage, or tags. The first one, and one
// after something else, has another after it, or is no header.
func (d *adts) header() (h adtsHeader, skipped int64, err error) {
	for i := range int64(64 << 10) {
		b, err := d.r.Peek(7)
		if err != nil {
			return adtsHeader{}, i, io.EOF
		}
		if h, ok := parseADTS(b); ok && (d.track.ID == 0 || h.rate == d.c.index) {
			if d.track.ID != 0 && i == 0 {
				return h, i, nil
			}
			after, err := d.r.Peek(h.size + 7)
			if err != nil {
				return h, i, nil // the last one
			}
			if _, ok := parseADTS(after[h.size:]); ok {
				return h, i, nil
			}
		}
		_, _ = d.r.Discard(1)
	}
	return adtsHeader{}, 64 << 10, io.EOF
}

func (d *adts) Tracks() []media.Track   { return []media.Track{d.track} }
func (d *adts) Duration() time.Duration { return d.track.Duration }
func (d *adts) Tags() map[string]string { return nil }
func (d *adts) Close() error            { return nil }

func (d *adts) ReadPacket() (media.Packet, error) {
	h, _, err := d.header()
	if err != nil {
		return media.Packet{}, err
	}
	b := make([]byte, h.size)
	if _, err := io.ReadFull(d.r, b); err != nil {
		return media.Packet{}, io.EOF // cut
	}
	at := d.time(d.next)
	d.next++
	return media.Packet{Track: 1, PTS: at, DTS: at, Duration: d.time(d.next) - at, Key: true, Data: b[h.head:]}, nil
}

func (d *adts) Seek(t time.Duration) (time.Duration, error) {
	if !d.seek {
		return 0, media.ErrNoSeek
	}
	n := int64(sort.Search(int(d.count), func(i int) bool { return d.time(int64(i)+1) > t }))
	k := min(n/stride, int64(len(d.index))-1)
	if _, err := d.src.Seek(d.index[k], io.SeekStart); err != nil {
		return 0, err
	}
	d.r.Reset(d.src)
	d.next = k * stride
	for d.next < n {
		h, _, err := d.header()
		if err != nil {
			break
		}
		if _, err := d.r.Discard(h.size); err != nil {
			break
		}
		d.next++
	}
	return d.time(d.next), nil
}
