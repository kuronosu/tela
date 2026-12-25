package mfapi

import (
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

func TestVideoType(t *testing.T) {
	if err := Start(); errors.Is(err, ErrMissing) {
		t.Skipf("%v, as a Windows Server without the feature Server-Media-Foundation", err)
	} else if err != nil {
		t.Fatal(err)
	}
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
