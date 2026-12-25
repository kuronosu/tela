package mfapi

import (
	"bytes"
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

// As on an edition of Windows without media: the DLL is not there.
func TestMissing(t *testing.T) {
	err := Start(windows.NewLazySystemDLL("tela-none.dll").NewProc("MFNone"))
	if !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
}

// start starts Media Foundation, if there is one.
func start(t *testing.T) {
	t.Helper()
	if err := StartTransforms(); errors.Is(err, ErrMissing) {
		t.Skipf("%v, as a Windows Server without the feature Server-Media-Foundation", err)
	} else if err != nil {
		t.Fatal(err)
	}
}

func TestVideoType(t *testing.T) {
	start(t)
	m, err := NewVideoType(FourCC("NV12"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Release()
	if got := m.GUID(&Subtype).String(); got != "{3231564E-0000-0010-8000-00AA00389B71}" {
		t.Errorf("the subtype is %s", got)
	}
	if got := m.GUID(&MajorType).String(); got != "{73646976-0000-0010-8000-00AA00389B71}" {
		t.Errorf("the major type is %s", got)
	}
	w, h := m.Pair(&FrameSize)
	if w != 0 || h != 0 || m.UINT32(&Stride) != 0 || m.String(&Subtype) != "" || m.GUID(&FrameSize) != (GUID{}) {
		t.Error("it has what was not set")
	}
}

// What goes into an object comes out of it, on every processor: the numbers of 64 bits
// are two words on 386.
func TestValues(t *testing.T) {
	start(t)
	m, err := NewType(Audio, AAC)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Release()
	if got := m.GUID(&Subtype).String(); got != "{00001610-0000-0010-8000-00AA00389B71}" {
		t.Errorf("the subtype is %s", got)
	}
	// An MFVideoArea at 3, 2 of 20x10.
	area := []byte{0, 0, 3, 0, 0, 0, 2, 0, 20, 0, 0, 0, 10, 0, 0, 0}
	if _, _, _, _, ok := m.Aperture(); ok {
		t.Error("it has an aperture before one is set")
	}
	if err := errors.Join(m.SetUINT32(&Channels, 6), m.SetPair(&FrameSize, 1920, 1080), m.SetBytes(&minimumDisplayAperture, area)); err != nil {
		t.Fatal(err)
	}
	w, h := m.Pair(&FrameSize)
	if n := m.UINT32(&Channels); n != 6 || w != 1920 || h != 1080 {
		t.Errorf("%d channels, %dx%d", n, w, h)
	}
	if x, y, w, h, ok := m.Aperture(); !ok || x != 3 || y != 2 || w != 20 || h != 10 {
		t.Errorf("the aperture is %d %d %d %d, %v", x, y, w, h, ok)
	}
	if m.Bytes(&minimumDisplayAperture, make([]byte, 20)) {
		t.Error("16 bytes read as 20")
	}

	s, err := SampleOf([]byte("a packet"))
	if err != nil {
		t.Fatal(err)
	}
	const at = 1<<40 + 7
	if err := s.SetTime(at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Time(); got != at || err != nil {
		t.Errorf("the time is %d, %v", got, err)
	}
	read := func() []byte {
		t.Helper()
		m, err := s.Lock(true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Unlock()
		return bytes.Clone(m.Bytes)
	}
	if got := read(); string(got) != "a packet" {
		t.Errorf("the sample has %q", got)
	}
	if err := s.Empty(); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 0 {
		t.Errorf("an empty sample has %q", got)
	}
	if n := s.Call(unkRelease); n != 0 {
		t.Errorf("%d references are left of the sample", n)
	}
}

func TestTransforms(t *testing.T) {
	start(t)
	if _, err := NewTransform(VideoDecoders, Video, FourCC("none")); !errors.Is(err, ECodecNotFound) {
		t.Errorf("a decoder of no format: %v", err)
	}
	d, err := NewTransform(AudioDecoders, Audio, AAC)
	if errors.Is(err, ECodecNotFound) || errors.Is(err, ErrRefused) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	if n := d.Call(unkRelease); n != 0 {
		t.Errorf("%d references are left of the transform", n)
	}
}
