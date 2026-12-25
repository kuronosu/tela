package mediafoundation

import (
	"cmp"
	"errors"

	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// Video returns the decoders of video of Windows, for media.SetPlatform.
// It loads nothing before the first track.
func Video() media.Platform { return newVideo(openVideo).Platform() }

// Sound makes a decoder of AAC of Windows, for aac.SetSystem.
func Sound(p aac.Params) (aac.Codec, error) { return newSound(openSound)(p) }

// machine is a transform of Windows.
type machine struct {
	t    mfapi.Transform
	want func(mfapi.MediaType) int // how good an output format is, 0 for one that is not read
	f    format
	// own is the sample that the transform fills, if it does not make its own: each
	// one is copied before the next.
	own mfapi.Sample
}

// open makes the transform for an input format, which it takes.
func open(category, major, subtype mfapi.GUID, in mfapi.MediaType, want func(mfapi.MediaType) int) (_ *machine, err error) {
	defer in.Release()
	t, err := mfapi.NewTransform(category, major, subtype)
	if err != nil {
		return nil, err
	}
	m := &machine{t: t, want: want}
	if major == mfapi.Video {
		// Else that of H.264 gives the first frame after some twenty packets, also of a
		// stream whose frames are in order; it sorts them still. That of AV1, which reads
		// this with the input format, decodes several at once: more pictures a second,
		// for twice the processor each, and after damage it fails at any packet. One that
		// does not have it goes on without it.
		if a := t.Attributes(); a.Object != 0 {
			_ = a.SetUINT32(&mfapi.LowLatency, 1)
			a.Release()
		}
	}
	if err = t.SetInput(in); err == nil {
		err = m.choose()
	}
	if err == nil {
		err = cmp.Or(t.Send(mfapi.BeginStreaming), t.Send(mfapi.StartOfStream))
	}
	if err != nil {
		m.close()
		return nil, err
	}
	return m, nil
}

// subtypes are the names of the codecs in Media Foundation.
var subtypes = map[media.Codec]string{
	media.H264: "H264",
	media.HEVC: "HEVC",
	media.VP8:  "VP80",
	media.VP9:  "VP90",
	media.AV1:  "AV01",
}

func openVideo(s sysdec.Stream) (transform, error) {
	if err := mfapi.StartTransforms(); err != nil {
		return nil, err
	}
	subtype := mfapi.FourCC(subtypes[s.Codec])
	in, err := mfapi.NewVideoType(subtype)
	if err != nil {
		return nil, err
	}
	if err := in.SetPair(&mfapi.FrameSize, uint32(s.Left+s.Width), uint32(s.Top+s.Height)); err != nil {
		in.Release()
		return nil, err
	}
	deep := s.BitDepth > 8
	m, err := open(mfapi.VideoDecoders, mfapi.Video, subtype, in, func(t mfapi.MediaType) int {
		switch t.GUID(&mfapi.Subtype) {
		case mfapi.FourCC("NV12"):
			return 1
		case mfapi.FourCC("P010"):
			if deep {
				return 2
			}
		}
		return 0
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func openSound(p aac.Params) (transform, error) {
	if err := mfapi.StartTransforms(); err != nil {
		return nil, err
	}
	in, err := mfapi.NewType(mfapi.Audio, mfapi.AAC)
	if err != nil {
		return nil, err
	}
	// What follows the WAVEFORMATEX of a HEAACWAVEFORMAT: 12 bytes, whose zeros say
	// packets without headers and no profile, and the AudioSpecificConfig.
	config := append(make([]byte, 12), p.Config...)
	if err := cmp.Or(in.SetUINT32(&mfapi.Channels, uint32(p.Channels)), in.SetUINT32(&mfapi.SamplesPerSec, uint32(p.Rate)),
		in.SetUINT32(&mfapi.AACPayloadType, 0), in.SetBytes(&mfapi.UserData, config)); err != nil {
		in.Release()
		return nil, err
	}
	m, err := open(mfapi.AudioDecoders, mfapi.Audio, mfapi.AAC, in, func(t mfapi.MediaType) int {
		if t.GUID(&mfapi.Subtype) == mfapi.Float {
			return 1
		}
		return 0
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (m *machine) choose() error {
	var best mfapi.MediaType
	most := 0
	for i := 0; ; i++ {
		t, err := m.t.Output(i)
		if errors.Is(err, mfapi.ENoMoreTypes) {
			break
		}
		if err != nil {
			best.Release()
			return err
		}
		if v := m.want(t); v > most {
			best.Release()
			best, most = t, v
			continue
		}
		t.Release()
	}
	if most == 0 {
		return mfapi.EInvalidMediaType.Check("the formats of the output")
	}
	defer best.Release()
	if err := m.t.SetOutput(best); err != nil {
		return err
	}
	w, h := best.Pair(&mfapi.FrameSize)
	m.f = format{
		depth: 8, width: int(w), height: int(h), stride: int(int32(best.UINT32(&mfapi.Stride))),
		rate: int(best.UINT32(&mfapi.SamplesPerSec)), channels: int(best.UINT32(&mfapi.Channels)),
	}
	if best.GUID(&mfapi.Subtype) == mfapi.FourCC("P010") {
		m.f.depth = 10
	}
	if left, top, w, h, ok := best.Aperture(); ok {
		m.f.visible = area{left, top, w, h}
	}
	m.own.Release()
	m.own = mfapi.Sample{}
	n, err := m.t.Room()
	if n > 0 {
		m.own, err = mfapi.NewSample(n)
	}
	return err
}

func (m *machine) format() format { return m.f }

func (m *machine) give(data []byte, at int64) error {
	s, err := mfapi.SampleOf(data)
	if err != nil {
		return err
	}
	defer s.Release()
	if err := s.SetTime(at); err != nil {
		return err
	}
	return m.t.Give(s)
}

func (m *machine) take() (output, error) {
	if m.own.Object != 0 {
		if err := m.own.Empty(); err != nil { // the decoder of H.264 fails with a full one
			return nil, err
		}
		m.own.AddRef()
	}
	s, err := m.t.Take(m.own)
	if err != nil || s.Object == 0 {
		m.own.Release()
		return nil, err
	}
	return &sample{Sample: s}, nil
}

func (m *machine) drain() error {
	return cmp.Or(m.t.Send(mfapi.EndOfStream), m.t.Send(mfapi.Drain))
}

func (m *machine) restart() error {
	return cmp.Or(m.t.Send(mfapi.Flush), m.t.Send(mfapi.StartOfStream))
}

func (m *machine) close() {
	m.own.Release()
	m.t.Release()
	m.own, m.t = mfapi.Sample{}, mfapi.Transform{}
}

// sample is an output.
type sample struct {
	mfapi.Sample
	memory mfapi.Memory
}

func (s *sample) at() (int64, error) { return s.Time() }

func (s *sample) lock() (mem []byte, pitch, top int, err error) {
	s.memory, err = s.Lock(true)
	return s.memory.Bytes, s.memory.Pitch, s.memory.Top, err
}

func (s *sample) free() {
	s.memory.Unlock()
	s.Release()
}
