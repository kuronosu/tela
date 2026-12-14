//go:build windows

package win32

import (
	"slices"
	"testing"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// globalOf returns movable global memory holding b, freed at the end of
// the test.
func globalOf(t *testing.T, b []byte) uintptr {
	t.Helper()
	h, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if h == 0 {
		t.Fatalf("GlobalAlloc: %v", e)
	}
	t.Cleanup(func() { procGlobalFree.Call(h) })
	p, _, _ := procGlobalLock.Call(h)
	copy(unsafe.Slice((*byte)(ptrFromUintptr(p)), len(b)), b)
	procGlobalUnlock.Call(h)
	return h
}

// testDevmode is a DEVMODEW of 220 bytes and 8 bytes of driver data.
func testDevmode() []byte {
	dm := make([]byte, 228)
	*(*uint16)(unsafe.Pointer(&dm[68])) = 220
	*(*uint16)(unsafe.Pointer(&dm[70])) = 8
	return dm
}

func TestPresetDevmode(t *testing.T) {
	h := globalOf(t, testDevmode())
	job := platform.PrintJob{PageSize: platform.PrintSize{W: 842, H: 595},
		Setup: platform.PageSetup{Paper: platform.PrintSize{W: 595.28, H: 841.89}}}
	presetDevmode(h, job)
	dm := globalBytes(h, devmodeSize)
	if len(dm) != 228 {
		t.Fatalf("globalBytes copied %d bytes, want dmSize + dmDriverExtra = 228", len(dm))
	}
	fields := *(*uint32)(unsafe.Pointer(&dm[72]))
	if o, p := *(*int16)(unsafe.Pointer(&dm[76])), *(*int16)(unsafe.Pointer(&dm[78])); o != dmorientLandscape || p != 9 ||
		fields != dmOrientation|dmPaperSize {
		t.Errorf("DEVMODE orientation %d, paper %d, fields %#x; want landscape A4 (2, 9, %#x)", o, p, fields, dmOrientation|dmPaperSize)
	}

	h = globalOf(t, testDevmode())
	job.Setup = platform.PageSetup{Paper: platform.PrintSize{W: 283.46, H: 425.2}, Orientation: platform.OrientationPortrait}
	presetDevmode(h, job)
	dm = globalBytes(h, devmodeSize)
	if o, p, l, w := *(*int16)(unsafe.Pointer(&dm[76])), *(*int16)(unsafe.Pointer(&dm[78])),
		*(*int16)(unsafe.Pointer(&dm[80])), *(*int16)(unsafe.Pointer(&dm[82])); o != 1 || p != dmpaperUser || l != 1500 || w != 1000 {
		t.Errorf("custom paper: orientation %d, paper %d, %d × %d; want 1, 256, 1500 × 1000", o, p, l, w)
	}
}

func TestDeviceName(t *testing.T) {
	// DEVNAMES: four offsets in characters, then the strings.
	names := []uint16{4, 13, 18, 0}
	names = append(names, []uint16{'w', 'i', 'n', 's', 'p', 'o', 'o', 'l', 0}...)
	names = append(names, []uint16{'L', 'a', 's', 'e', 'r', 0}...)
	names = append(names, []uint16{'L', 'P', 'T', '1', 0}...)
	h := globalOf(t, unsafe.Slice((*byte)(unsafe.Pointer(&names[0])), 2*len(names)))
	if got := deviceName(h); !slices.Equal(got, []uint16{'L', 'a', 's', 'e', 'r', 0}) {
		t.Errorf("deviceName = %v, want Laser", got)
	}
	if deviceName(0) != nil {
		t.Error("deviceName(0) is not nil")
	}
}

// TestPrintDlgExLayout pins PRINTDLGEXW, whose size PrintDlgExW checks
// (lStructSize) and whose fields it reads by offset.
func TestPrintDlgExLayout(t *testing.T) {
	var pd printDlgEx
	w64 := unsafe.Sizeof(uintptr(0)) == 8
	pick := func(a, b uintptr) uintptr {
		if w64 {
			return a
		}
		return b
	}
	for name, tc := range map[string]struct{ got, want uintptr }{
		"size":           {unsafe.Sizeof(pd), pick(136, 84)},
		"hwndOwner":      {unsafe.Offsetof(pd.hwndOwner), pick(8, 4)},
		"flags":          {unsafe.Offsetof(pd.flags), pick(40, 20)},
		"nPageRanges":    {unsafe.Offsetof(pd.nPageRanges), pick(52, 32)},
		"pageRanges":     {unsafe.Offsetof(pd.pageRanges), pick(64, 40)},
		"copies":         {unsafe.Offsetof(pd.copies), pick(80, 52)},
		"instance":       {unsafe.Offsetof(pd.instance), pick(88, 56)},
		"nPropertyPages": {unsafe.Offsetof(pd.nPropertyPages), pick(112, 68)},
		"startPage":      {unsafe.Offsetof(pd.startPage), pick(128, 76)},
		"resultAction":   {unsafe.Offsetof(pd.resultAction), pick(132, 80)},
	} {
		if tc.got != tc.want {
			t.Errorf("PRINTDLGEXW %s = %d, want %d", name, tc.got, tc.want)
		}
	}
}
