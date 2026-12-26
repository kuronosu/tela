package ffmpeg

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// Video returns the decoders of video.
func Video() media.Platform {
	return sysdec.Driver{Open: openVideo, AnyPixels: true, Sorted: true, AnyStart: true}.Platform()
}

// maxThreads is how many pictures it decodes at once. Two more give a tenth more pictures
// a second, and take the memory of two pictures.
const maxThreads = 4

func openVideo(s sysdec.Stream) (sysdec.Codec, error) {
	p, name, err := decoder(s.Codec)
	if err != nil {
		return nil, err
	}
	return &video{program: p, name: name, stream: s, threads: codec.Threads(maxThreads)}, nil
}

// video is a sysdec.Codec. The process starts with the first packet, so that asking
// whether there is a decoder starts none, and goes on after a seek.
type video struct {
	program *program
	name    string
	stream  sysdec.Stream
	threads int

	p      *process
	pool   planes.Pool
	params nal.Params
	fresh  bool // the next packet comes after a Reset
	// shift is what the times that the process gets are after those of the packets,
	// which begin again after a Reset. Those have to grow, for ffmpeg takes others for
	// wrong ones. most is the last.
	shift, most int64
	// from is the time of the key frame it started at. Those before it may not come, and in
	// H.264 lack what they need.
	from int64
	sent []sent
	// sizes are those of VP9, which come as they are.
	sizes head.VP9Sizes
}

// gap goes between the last picture before a seek and the key frame after it, in units of
// 100 ns: pictures that go before that one may come after it.
const gap = 10e7

// sent is a packet whose picture did not come. id is its time for sysdec. The size is of
// no use to VP8 and AV1.
type sent struct {
	at, id        int64
	width, height int
}

// units reports whether the packets are of NAL units.
func (v *video) units() bool { return v.stream.Codec == media.H264 || v.stream.Codec == media.HEVC }

// tracks are the names of the codecs in Matroska.
var tracks = map[media.Codec]string{
	media.H264: "V_MPEG4/ISO/AVC",
	media.HEVC: "V_MPEGH/ISO/HEVC",
	media.VP8:  "V_VP8",
	media.VP9:  "V_VP9",
	media.AV1:  "V_AV1",
}

func (v *video) start() error {
	// Unaligned, or the crop at the left is not exact. Before 7, one of H.264 that starts at
	// a key frame that is no IDR takes all for incomplete until it has given some pictures,
	// and leaves out a short rest.
	// A message in the stream may ask to turn the pictures: the player does, as the file says.
	in := []string{"-threads", strconv.Itoa(v.threads), "-flags", "+unaligned+output_corrupt", "-noautorotate"}
	if v.stream.Codec == media.H264 && v.stream.Reorder > 0 {
		// It counts how many pictures wait for others as package nal does, and does not
		// find it out after giving some in another order.
		in = append(in, "-strict", "1")
	}
	// On more threads the encoder, which only copies, would keep pictures too.
	out := []string{"-c", "rawvideo", "-threads", "1", "-enc_time_base", "1:10000000"}
	switch v.stream.Codec {
	case media.AV1:
		// The size of a picture between key frames takes more than its header. It comes in
		// the largest one of the stream, and not in that of the first picture.
		out = append(out, "-s", fmt.Sprintf("%dx%d", v.stream.Width, v.stream.Height))
	default:
		out = append(out, "-noautoscale")
	}
	if v.program.major >= 60 {
		out = append(out, "-fps_mode", "passthrough")
	} else {
		out = append(out, "-vsync", "0")
	}
	t := input{codec: tracks[v.stream.Codec], width: v.stream.Width, height: v.stream.Height}
	if v.stream.Codec != media.VP9 { // whose box Matroska has in another form, for nothing
		t.private = v.stream.Box
	}
	p, err := v.program.start(v.program.args(v.name, in, out), t.header(), &v.pool)
	v.p, v.params = p, v.stream.Params
	return err
}

func (v *video) Decode(at int64, data []byte) ([]sysdec.Picture, error) {
	var before []byte
	key := v.p == nil || v.fresh
	if v.fresh && v.stream.Codec == media.H264 && !nal.Closed(data, v.stream.LengthSize) {
		// It would take the pictures for those that go on after the ones before.
		v.stop()
	}
	if v.fresh && v.stream.Codec == media.VP9 && !head.IsKey(media.VP9, data) {
		v.stop() // it has the frames that this one lacks, of another place
	}
	if v.p == nil {
		v.sizes = head.VP9Sizes{}
		if err := v.start(); err != nil {
			return nil, err
		}
	} else if v.fresh {
		if v.stream.Codec == media.HEVC {
			before = v.unit(before, []byte{36 << 1, 1}) // the end of a sequence
		}
		for _, s := range v.stream.Sets {
			before = v.unit(before, s)
		}
		v.params = v.stream.Params
	}
	if key {
		v.fresh, v.shift = false, v.most+gap-at
	}
	id := at
	at += v.shift
	if key {
		v.from = at
	}
	if v.units() {
		v.params = v.params.Update(v.stream.Codec, data)
	} else if v.stream.Codec == media.VP9 {
		v.params.Width, v.params.Height = v.sizes.Next(data)
	}
	v.most = max(v.most, at)
	if v.units() || head.Shown(v.stream.Codec, data) {
		v.sent = append(v.sent, sent{at, id, v.params.Width, v.params.Height})
	}
	v.p.send(at, key, before, data)

	waiting := 0
	for _, s := range v.sent {
		if s.at >= v.from {
			waiting++
		}
	}
	// It keeps one for each thread but one, and those that wait for others. With another
	// one it has something to do meanwhile.
	out, err := v.p.next(waiting, v.threads-1+v.stream.Reorder+1)
	return v.pictures(out, err)
}

// of is the packet of an output, -1 for none. One of VP9 may show several frames, the
// layers of a picture: the program gives them all, each a unit of time after the one
// before.
func (v *video) of(o output) int {
	for i, s := range slices.Backward(v.sent) {
		if late := o.at - s.at; late == 0 || v.stream.Codec == media.VP9 && late > 0 && late < 8 {
			return i
		}
	}
	return -1
}

// pictures makes pictures of what came, or of what came before a failure.
func (v *video) pictures(out []output, err error) (all []sysdec.Picture, _ error) {
	for _, o := range out {
		i := v.of(o)
		if i < 0 || v.stream.Codec == media.H264 && o.at < v.from {
			v.pool.Put(o.data)
			continue
		}
		s := v.sent[i]
		p := sysdec.Picture{At: s.id, Frame: media.Frame{Width: s.width, Height: s.height, Chroma: media.Chroma420, BitDepth: 8}}
		if !v.units() {
			if v.stream.Codec != media.VP9 {
				p.Width, p.Height = o.width, o.height
			}
			p.BitDepth, p.Chroma = v.stream.BitDepth, chromas[v.stream.Chroma]
		}
		if !split(&p.Frame, o.data, v.units()) {
			v.pool.Put(o.data)
			if v.stream.Codec == media.VP9 {
				continue // one of the smaller layers of the packet, which are not shown
			}
			if err == nil {
				err = fmt.Errorf("a picture of %d bytes, which is not of %dx%d", len(o.data), p.Width, p.Height)
			}
			break
		}
		// Those before it do not come any more.
		v.sent = slices.DeleteFunc(v.sent, func(s sent) bool { return s.at <= o.at })
		p.Release = func() { v.pool.Put(o.data) }
		all = append(all, p)
	}
	if err != nil && v.p != nil {
		err = v.p.failure(err)
		v.p = nil
	}
	return all, err
}

var chromas = [...]media.Chroma{media.ChromaMono, media.Chroma420, media.Chroma422, media.Chroma444, head.C440: media.Chroma440}

// split gives a frame its planes, which are one after the other in data. If deep, twice
// the bytes are of 10 bits. It reports false if there are not as many.
func split(f *media.Frame, data []byte, deep bool) bool {
	w, h, cw, ch := f.Width, f.Height, f.Width, f.Height
	switch f.Chroma {
	case media.ChromaMono:
		cw, ch = 0, 0
	case media.Chroma420:
		cw, ch = (w+1)/2, (h+1)/2
	case media.Chroma422:
		cw = (w + 1) / 2
	case media.Chroma440:
		ch = (h + 1) / 2
	}
	n := w*h + 2*cw*ch
	if deep && len(data) == 2*n {
		f.BitDepth = 10
	}
	if f.BitDepth > 8 {
		w, cw, n = 2*w, 2*cw, 2*n
	}
	if len(data) != n {
		return false
	}
	y, c := w*h, cw*ch
	f.Planes[0], f.Stride[0] = data[:y], w
	if c > 0 {
		f.Planes[1], f.Planes[2] = data[y:y+c], data[y+c:]
		f.Stride[1], f.Stride[2] = cw, cw
	}
	return true
}

func (v *video) Flush() ([]sysdec.Picture, error) {
	if v.p == nil {
		return nil, nil
	}
	all, err := v.pictures(v.p.end())
	v.stop()
	return all, err
}

func (v *video) Reset() error {
	if v.p != nil {
		v.p.drop(v.most + 1)
		v.sent, v.fresh = v.sent[:0], true
	}
	return nil
}

func (v *video) Close() { v.stop() }

func (v *video) stop() {
	if v.p != nil {
		v.p.close()
		v.p = nil
	}
	v.sent, v.fresh, v.most = v.sent[:0], false, 0
}

// unit appends a NAL unit as those of the packets.
func (v *video) unit(dst, unit []byte) []byte {
	n := binary.BigEndian.AppendUint32(nil, uint32(len(unit)))
	return append(append(dst, n[4-v.stream.LengthSize:]...), unit...)
}
