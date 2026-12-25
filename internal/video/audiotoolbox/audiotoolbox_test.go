//go:build !js

package audiotoolbox

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/container/mp4"
	"github.com/kuronosu/tela/internal/video/media"
)

// fake is a macOS whose converters give, for each packet, as many frames as the format
// says, of which they keep some until the next packet or the end. Every sample is the
// number of its packet since the start or a reset, and its channel in hundredths.
type fake struct {
	list   []streamFormat
	refuse int           // the formats that fail, of the first ones
	fail   map[int]int32 // what the nth packet fails with
	keep   int           // the frames kept
	drop   int           // the first frames, left out for good

	made, packets int
	machines      map[uintptr]*machine
	bad           []string
	layouts       []uint32
}

type machine struct {
	from, to streamFormat
	n        int       // packets
	has      []float32 // that were not given
	ended    bool
}

func (f *fake) formats(uint32, []byte) []streamFormat { return f.list }

func (f *fake) open(from, to streamFormat, cookie []byte, layout uint32) (uintptr, error) {
	f.made++
	if f.made <= f.refuse {
		return 0, &status{"open", -50}
	}
	if f.machines == nil {
		f.machines = map[uintptr]*machine{}
	}
	f.layouts = append(f.layouts, layout)
	f.machines[uintptr(f.made)] = &machine{from: from, to: to}
	return uintptr(f.made), nil
}

func (f *fake) use(ref uintptr) *machine {
	if m := f.machines[ref]; m != nil {
		return m
	}
	f.bad = append(f.bad, fmt.Sprint(ref))
	return &machine{}
}

func (f *fake) fill(ref, id uintptr, out []float32, channels int) (int, int32) {
	m := f.use(ref)
	n := 0
	for {
		keep := f.keep * channels
		if m.ended {
			keep = 0
		}
		if give := len(m.has) - keep; give > 0 {
			k := copy(out[n:], m.has[:give])
			m.has = m.has[k:]
			if n += k; n == len(out) {
				return n / channels, 0
			}
		}
		if m.ended {
			return n / channels, 0
		}
		packet, description, code := input(id)
		if packet == nil {
			if code == 0 {
				m.ended = true
				continue
			}
			return n / channels, code
		}
		if int(description.bytes) != len(packet) || description.offset != 0 {
			f.bad = append(f.bad, fmt.Sprintf("the description %+v", *description))
		}
		m.n++
		f.packets++
		if code := f.fail[f.packets]; code != 0 {
			return n / channels, code
		}
		for range max(int(m.from.packetFrames), 1024) {
			for c := range channels {
				m.has = append(m.has, float32(m.n)+float32(c)/100)
			}
		}
		if m.n == 1 {
			m.has = m.has[f.drop*channels:]
		}
	}
}

func (f *fake) reset(ref uintptr) {
	m := f.use(ref)
	m.n, m.has, m.ended = 0, nil, false
}

func (f *fake) dispose(ref uintptr) {
	f.use(ref)
	delete(f.machines, ref)
}

func (f *fake) isFree(t *testing.T) {
	t.Helper()
	if len(f.machines) > 0 || len(f.bad) > 0 || len(converters.all) > 0 {
		t.Errorf("%d converters are left, and %d in the table; used and not open: %v", len(f.machines), len(converters.all), f.bad)
	}
}

func (f *fake) set(t *testing.T) {
	t.Helper()
	aac.SetSystem(func(p aac.Params) (aac.Codec, error) { return open(f, p) })
	t.Cleanup(func() { aac.SetSystem(nil) })
}

// chirp is a track of AAC-LC in stereo at 44.1 kHz, and its packets.
func chirp(t *testing.T) (track media.Track, ps []media.Packet) {
	t.Helper()
	f, err := os.Open("../aac/testdata/chirp.m4a")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := mp4.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	for {
		p, err := d.ReadPacket()
		if err != nil {
			return d.Tracks()[0], ps
		}
		ps = append(ps, p)
	}
}

// Every packet gives its samples at its time, in stereo and in 5.1, in HE-AAC the
// double, from the start, after a Flush and after a Reset, however many wait.
func TestSamples(t *testing.T) {
	track, ps := chirp(t)
	for _, c := range []struct {
		format streamFormat
		layout uint32
	}{
		{streamFormat{rate: 44100, channels: 1, packetFrames: 1024}, 0},
		{streamFormat{rate: 44100, channels: 2, packetFrames: 1024}, 0},
		{streamFormat{rate: 88200, channels: 2, packetFrames: 2048}, 0},
		{streamFormat{rate: 44100, channels: 6}, 121<<16 | 6},
	} {
		for _, keep := range []int{0, 1, 1024, 3000} {
			f := &fake{list: []streamFormat{c.format}, keep: keep}
			f.set(t)
			d, err := aac.New(track)
			if err != nil {
				t.Fatal(err)
			}
			rate, channels := int(c.format.rate), int(c.format.channels)
			for range 3 {
				var blocks []aac.Block
				for _, p := range ps {
					b, err := d.Decode(p)
					if err != nil {
						t.Fatal(err)
					}
					blocks = append(blocks, b...)
				}
				b, err := d.Flush()
				if err != nil {
					t.Fatal(err)
				}
				samples := map[time.Duration]int{}
				for _, b := range append(blocks, b...) {
					at := slices.IndexFunc(ps, func(p media.Packet) bool { return b.At >= p.PTS && b.At < p.PTS+23219*time.Microsecond })
					for i, v := range b.Samples {
						if v != float32(at+1)+float32(i%channels)/100 {
							t.Fatalf("%d channels, %d wait: a sample of the packet %d is %v", channels, keep, at, v)
						}
					}
					if b.Rate != rate || b.Channels != channels {
						t.Fatalf("%d channels at %d Hz", b.Channels, b.Rate)
					}
					samples[ps[at].PTS] += len(b.Samples)
				}
				for i, p := range ps {
					if want := 1024 * rate / 44100 * channels; samples[p.PTS] != want {
						t.Errorf("%d channels, %d wait: the packet %d has %d samples, want %d", channels, keep, i, samples[p.PTS], want)
					}
				}
				for _, p := range ps[:3] {
					_, _ = d.Decode(p)
				}
				d.Reset()
			}
			d.Close()
			f.isFree(t)
			if f.layouts[0] != c.layout {
				t.Errorf("%d channels: the layout %x", channels, f.layouts[0])
			}
		}
	}
}

// The delay of HE-AAC that macOS leaves out is silence, also after a Reset.
func TestDelay(t *testing.T) {
	track, ps := chirp(t)
	f := &fake{list: []streamFormat{{rate: 88200, channels: 2, packetFrames: 2048}}, drop: 962}
	f.set(t)
	d, err := aac.New(track)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		for i, p := range ps[:3] {
			b, err := d.Decode(p)
			if err != nil || len(b) != 1 || len(b[0].Samples) != 4096 {
				t.Fatalf("the packet %d: %d blocks, %v", i, len(b), err)
			}
			for j, v := range b[0].Samples {
				want := float32(i+1) + float32(j%2)/100
				if i == 0 && j < 2*962 {
					want = 0
				}
				if v != want {
					t.Fatalf("the sample %d of the packet %d is %v, want %v", j, i, v, want)
				}
			}
		}
		d.Reset()
	}
	d.Close()
	f.isFree(t)
}

// A packet that macOS does not take goes to another converter, after the one before it.
// If that one does not take it either, it is silence, and a third goes on.
func TestDamaged(t *testing.T) {
	const bad = 'b'<<24 | 'a'<<16 | 'd'<<8 | 'a'
	t.Run("once", func(t *testing.T) { testDamaged(t, map[int]int32{4: bad}, 0, 2) })
	t.Run("twice", func(t *testing.T) { testDamaged(t, map[int]int32{4: bad, 6: bad}, 1, 3) })
}

func testDamaged(t *testing.T, fail map[int]int32, lost, made int) {
	track, ps := chirp(t)
	f := &fake{fail: fail}
	f.set(t)
	d, err := aac.New(track)
	if err != nil {
		t.Fatal(err)
	}
	blocks := 0
	for _, p := range ps {
		b, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		blocks += len(b)
	}
	if blocks != len(ps)-lost || f.made != made {
		t.Errorf("%d blocks of %d packets, %d converters", blocks, len(ps), f.made)
	}
	d.Close()
	f.isFree(t)
}

// The formats are tried in their order, and what the file says comes last.
func TestFormats(t *testing.T) {
	p := aac.Params{Config: []byte{0x12, 0x10}, Object: 2, Rate: 44100, Channels: 2}
	list := []streamFormat{{rate: 88200, channels: 2}, {rate: 0, channels: 2}, {rate: 44100, channels: 9}, {rate: 22050, channels: 1}}
	for refuse, want := range []int{88200, 22050, 44100} {
		f := &fake{list: slices.Clone(list), refuse: refuse}
		c, err := open(f, p)
		if err != nil {
			t.Fatal(err)
		}
		if rate, _ := c.Format(); rate != want {
			t.Errorf("without %d of them: %d Hz, want %d", refuse, rate, want)
		}
		if out, err := c.Decode(nil); len(out) != 0 || err != nil {
			t.Errorf("an empty packet: %d samples, %v", len(out), err)
		}
		c.Close()
		f.isFree(t)
	}
	f := &fake{refuse: 10}
	f.set(t)
	track, _ := chirp(t)
	want := "video: this computer has no decoder for AAC of 2 channels at 44100 Hz (open: OSStatus -50)"
	if err := aac.Check(track); fmt.Sprint(err) != want || !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("%v\nwant %s", err, want)
	}
	f.isFree(t)
	if _, _, code := input(12345); code != moreLater {
		t.Errorf("a converter that is not there: %d", code)
	}
	if got := (&status{"call", moreLater}).Error(); got != "call: OSStatus 'late'" {
		t.Error(got)
	}
}

// The cookie is the body of the esds box that ffmpeg writes, but for the bit rates and
// the empty descriptor after it.
func TestCookie(t *testing.T) {
	const want = "038080801c" + "000000" + "0480808014" + "4015" + "0000000000000000000000" + "0580808002" + "1210"
	if got := hex.EncodeToString(cookie([]byte{0x12, 0x10})); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The structs are as clang lays them out for arm64 and amd64, by the headers.
func TestLayout(t *testing.T) {
	var (
		f streamFormat
		i formatInfo
		l formatItem
		b bufferList
		p packetDescription
		c channelLayout
	)
	for _, v := range []struct {
		name      string
		got, want uintptr
	}{
		{"AudioStreamBasicDescription", unsafe.Sizeof(f), 40},
		{"mFormatID", unsafe.Offsetof(f.format), 8},
		{"mFormatFlags", unsafe.Offsetof(f.flags), 12},
		{"mBytesPerPacket", unsafe.Offsetof(f.packetBytes), 16},
		{"mFramesPerPacket", unsafe.Offsetof(f.packetFrames), 20},
		{"mBytesPerFrame", unsafe.Offsetof(f.frameBytes), 24},
		{"mChannelsPerFrame", unsafe.Offsetof(f.channels), 28},
		{"mBitsPerChannel", unsafe.Offsetof(f.bits), 32},
		{"mReserved", unsafe.Offsetof(f.padding), 36},
		{"AudioFormatInfo", unsafe.Sizeof(i), 56},
		{"mASBD", unsafe.Offsetof(i.format), 0},
		{"mMagicCookie", unsafe.Offsetof(i.cookie), 40},
		{"mMagicCookieSize", unsafe.Offsetof(i.size), 48},
		{"AudioFormatListItem", unsafe.Sizeof(l), 48},
		{"mASBD of it", unsafe.Offsetof(l.format), 0},
		{"mChannelLayoutTag of it", unsafe.Offsetof(l.layout), 40},
		{"AudioBufferList", unsafe.Sizeof(b), 24},
		{"mNumberBuffers", unsafe.Offsetof(b.buffers), 0},
		{"mNumberChannels", unsafe.Offsetof(b.channels), 8},
		{"mDataByteSize", unsafe.Offsetof(b.bytes), 12},
		{"mData", unsafe.Offsetof(b.data), 16},
		{"AudioStreamPacketDescription", unsafe.Sizeof(p), 16},
		{"mVariableFramesInPacket", unsafe.Offsetof(p.frames), 8},
		{"mDataByteSize of it", unsafe.Offsetof(p.bytes), 12},
		{"AudioChannelLayout", unsafe.Sizeof(c), 32},
		{"mChannelLayoutTag", unsafe.Offsetof(c.tag), 0},
		{"mChannelBitmap", unsafe.Offsetof(c.bitmap), 4},
		{"mNumberChannelDescriptions", unsafe.Offsetof(c.descriptions), 8},
		{"mChannelDescriptions", unsafe.Offsetof(c.description), 12},
	} {
		if v.got != v.want {
			t.Errorf("%s: %d, want %d", v.name, v.got, v.want)
		}
	}
}
