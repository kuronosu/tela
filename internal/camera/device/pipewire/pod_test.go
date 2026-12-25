//go:build linux

package pipewire

import (
	"encoding/hex"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device/convert"
)

// The bytes are those that the headers of PipeWire 1.6 (spa/pod/builder.h) write of the
// same values, in the order of the bytes of a PC and of an ARM.
const (
	structPOD = "" +
		"a80000000e0000000400000004000000fcffffff00000000040000000300000003000000000000000400000002000000" +
		"010000000000000008000000050000000000000000010000070000000800000043616d65726100000100000008000000" +
		"00000000000000000800000008000000736576656e206200000000000100000008000000120000000100000000000000" +
		"080000000a00000080020000e0010000080000000b00000030750000e9030000"
	formatExactPOD = "" +
		"800000000f00000003000400030000000100000000000000040000000300000002000000000000000200000000000000" +
		"040000000300000001000000000000000100020000000000040000000300000017000000000000000300020000000000" +
		"080000000a00000000050000d00200000400020000000000080000000b0000001e00000001000000"
	formatRawPOD = "" +
		"f00000000f00000003000400030000000100000000000000040000000300000002000000000000000200000000000000" +
		"040000000300000001000000000000000100020000000000340000001300000003000000000000000400000003000000" +
		"0200000002000000170000000400000005000000070000000b000000080000000c000000000000000300020000000000" +
		"28000000130000000100000000000000080000000a00000000050000d002000001000000010000000040000000400000" +
		"040002000000000028000000130000000100000000000000080000000b00000030750000e80300000000000001000000" +
		"e803000001000000"
	formatMjpgPOD = "" +
		"a80000000f00000003000400030000000100000000000000040000000300000002000000000000000200000000000000" +
		"04000000030000000200020000000000030002000000000028000000130000000100000000000000080000000a000000" +
		"00050000d002000001000000010000000040000000400000040002000000000028000000130000000100000000000000" +
		"080000000b00000030750000e80300000000000001000000e803000001000000"
	buffersPOD = "" +
		"600000000f000000040004000500000001000000000000001c0000001300000001000000000000000400000004000000" +
		"040000000100000040000000000000000600000000000000140000001300000004000000000000000400000004000000" +
		"0400000000000000"
	startPOD = "" +
		"080000000f0000000200030002000000"
)

func bytesOf(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPOD(t *testing.T) {
	var w builder
	mark := w.open(typeStruct)
	w.int(0xfffffffc)
	w.id(3)
	w.yes()
	w.long(1 << 40)
	w.string("Camera")
	w.string("")
	w.string("seven b")
	w.none()
	w.fd(1)
	w.pair(typeRectangle, 640, 480)
	w.pair(typeFraction, 30000, 1001)
	w.close(mark)
	if got := hex.EncodeToString(w.b); got != structPOD {
		t.Errorf("written\n%s, want\n%s", got, structPOD)
	}

	r := reader{b: bytesOf(t, structPOD)}
	in := r.inside()
	if v := int32(in.int()); v != -4 {
		t.Errorf("the int %d", v)
	}
	if v := in.id(); v != 3 {
		t.Errorf("the ID %d", v)
	}
	if v := in.pod(); v.kind != typeBool || v.body[0] != 1 {
		t.Errorf("the bool %v", v)
	}
	if v := in.long(); v != 1<<40 {
		t.Errorf("the long %d", v)
	}
	for _, want := range []string{"Camera", "", "seven b", ""} {
		if v := in.string(); v != want {
			t.Errorf("the string %q, want %q", v, want)
		}
	}
	if v := in.fd(); v != 1 {
		t.Errorf("the descriptor %d", v)
	}
	in.pod()
	in.pod()
	if in.err != nil || len(in.b) != 0 || r.err != nil || len(r.b) != 0 {
		t.Errorf("%v with %d bytes, %v with %d", in.err, len(in.b), r.err, len(r.b))
	}
	if in.int(); in.err == nil {
		t.Error("a value after the last one")
	}
}

func TestOffer(t *testing.T) {
	wish := convert.Wish(0, 0, 0)
	for _, c := range []struct {
		name   string
		chosen *mode
		want   string
		n      int
	}{
		{"a mode that the camera has", &mode{23, convert.NV12, 1280, 720, fraction{30, 1}}, formatExactPOD + formatRawPOD + formatMjpgPOD, 3},
		{"any", nil, formatRawPOD + formatMjpgPOD, 2},
	} {
		var w builder
		m := mode{}
		if c.chosen != nil {
			m = *c.chosen
		}
		if n := offer(&w, m, c.chosen != nil, wish); n != c.n {
			t.Errorf("%s: %d formats", c.name, n)
		}
		if got := hex.EncodeToString(w.b); got != c.want {
			t.Errorf("%s:\n%s, want\n%s", c.name, got, c.want)
		}
	}
}

func TestObject(t *testing.T) {
	r := reader{b: bytesOf(t, startPOD)}
	if o := r.object(); r.err != nil || o.kind != commandNode || o.id != 2 {
		t.Errorf("%+v, %v", o, r.err)
	}
	var w builder
	w.none()
	r = reader{b: w.b}
	if o := r.object(); r.err != nil || o.kind != 0 {
		t.Errorf("none is %+v, %v", o, r.err)
	}
}

// TestCutPOD cuts and spoils each byte of what is read: nothing panics.
func TestCutPOD(t *testing.T) {
	read := func(b []byte) error {
		r := reader{b: b}
		for r.err == nil && len(r.b) > 0 {
			o := r.object()
			modes(nil, o, convert.Wish(0, 0, 0))
			picture(o)
			for _, kind := range []uint32{typeID, typeInt, typeRectangle, typeFraction, typeLong} {
				for key := range o.props {
					o.one(key, kind, 2)
				}
			}
		}
		return r.err
	}
	for _, s := range []string{formatExactPOD, formatRawPOD, formatMjpgPOD, buffersPOD} {
		whole := bytesOf(t, s)
		if err := read(whole); err != nil {
			t.Errorf("a whole one: %v", err)
		}
		for i := 1; i < len(whole); i++ {
			if read(whole[:i:i]) == nil {
				t.Errorf("one with %d of %d bytes was read", i, len(whole))
			}
			for _, v := range []byte{0, 1, 0x7f, 0xff} {
				b := append([]byte(nil), whole...)
				b[i] = v
				_ = read(b)
			}
		}
	}
	// A dictionary with fewer pairs than it says, and one with too many.
	for _, n := range []uint32{2, maxDict + 1, none} {
		var w builder
		mark := w.open(typeStruct)
		w.int(n)
		w.string("a key")
		w.string("a value")
		w.close(mark)
		r := reader{b: w.b}
		if r.dict(); r.err == nil {
			t.Errorf("a dictionary of %d was read", n)
		}
	}
}
