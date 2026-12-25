package ffmpeg

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// Video returns the decoders of H.264 and HEVC.
func Video() media.Platform {
	return sysdec.Driver{Open: openVideo, Sorted: true}.Platform()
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
}

// gap goes between the last picture before a seek and the key frame after it, in units of
// 100 ns: pictures that go before that one may come after it.
const gap = 10e7

// sent is a packet whose picture did not come. id is its time for sysdec.
type sent struct {
	at, id        int64
	width, height int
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
	out := []string{"-c", "rawvideo", "-threads", "1", "-enc_time_base", "1:10000000", "-noautoscale"}
	if v.program.major >= 60 {
		out = append(out, "-fps_mode", "passthrough")
	} else {
		out = append(out, "-vsync", "0")
	}
	t := input{codec: "V_MPEG4/ISO/AVC", private: v.stream.Box, width: v.stream.Width, height: v.stream.Height}
	if v.stream.Codec == media.HEVC {
		t.codec = "V_MPEGH/ISO/HEVC"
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
	if v.p == nil {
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
	v.params = v.params.Update(v.stream.Codec, data)
	v.most = max(v.most, at)
	v.sent = append(v.sent, sent{at, id, v.params.Width, v.params.Height})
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

// pictures makes pictures of what came, or of what came before a failure.
func (v *video) pictures(out []output, err error) (all []sysdec.Picture, _ error) {
	for _, o := range out {
		i := slices.IndexFunc(v.sent, func(s sent) bool { return s.at == o.at })
		if i < 0 || v.stream.Codec == media.H264 && o.at < v.from {
			v.pool.Put(o.data)
			continue
		}
		s := v.sent[i]
		// Those before it do not come any more.
		v.sent = slices.DeleteFunc(v.sent, func(s sent) bool { return s.at <= o.at })
		p := sysdec.Picture{At: s.id, Frame: media.Frame{Width: s.width, Height: s.height, Chroma: media.Chroma420, BitDepth: 8}}
		w, cw := s.width, (s.width+1)/2
		if n := w*s.height + 2*cw*((s.height+1)/2); len(o.data) == 2*n {
			p.BitDepth = 10
			w, cw = 2*w, 2*cw
		} else if len(o.data) != n {
			v.pool.Put(o.data)
			if err == nil {
				err = fmt.Errorf("a picture of %d bytes, which is not of %dx%d in 4:2:0", len(o.data), s.width, s.height)
			}
			break
		}
		y, c := w*s.height, cw*((s.height+1)/2)
		p.Planes = [3][]byte{o.data[:y], o.data[y : y+c], o.data[y+c:]}
		p.Stride = [3]int{w, cw, cw}
		p.Release = func() { v.pool.Put(o.data) }
		all = append(all, p)
	}
	if err != nil && v.p != nil {
		err = v.p.failure(err)
		v.p = nil
	}
	return all, err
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
