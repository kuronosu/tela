//go:build linux

package pulse

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

// The bytes are written by hand from pulsecore/tagstruct.c and pstream.c.
func TestEncoding(t *testing.T) {
	var p packet
	p.reset()
	p.u32(cmdAuth)
	p.u8(7)
	p.bools(true, false)
	p.string("ab")
	p.string("")
	p.arbitrary([]byte{1, 2})
	p.sampleSpec(5, 2, 48000)
	p.channelMap([]byte{1, 2})
	p.volume(2)
	p.time(time.Unix(1, 5000))
	p.props([]prop{{"k", "v"}, {"empty", ""}})
	p.finish(controlChannel)
	want := []byte{
		0, 0, 0, 73, 0xFF, 0xFF, 0xFF, 0xFF, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		'L', 0, 0, 0, 8,
		'B', 7,
		'1', '0',
		't', 'a', 'b', 0,
		'N',
		'x', 0, 0, 0, 2, 1, 2,
		'a', 5, 2, 0, 0, 0xBB, 0x80,
		'm', 2, 1, 2,
		'v', 2, 0, 1, 0, 0, 0, 1, 0, 0,
		'T', 0, 0, 0, 1, 0, 0, 0, 5,
		'P', 't', 'k', 0, 'L', 0, 0, 0, 2, 'x', 0, 0, 0, 2, 'v', 0, 'N',
	}
	want[3] = byte(len(want) - headerSize)
	if !bytes.Equal(p.b, want) {
		t.Fatalf("got\n%v\nwant\n%v", p.b, want)
	}

	m := message{b: p.b[headerSize:]}
	if v := m.u32(); v != cmdAuth {
		t.Errorf("u32 %d", v)
	}
	if v := m.u8(); v != 7 {
		t.Errorf("u8 %d", v)
	}
	if !m.bool() || m.bool() {
		t.Error("bool")
	}
	if a, b := m.string(), m.string(); a != "ab" || b != "" {
		t.Errorf("strings %q %q", a, b)
	}
	m.tag(tagArbitrary)
	m.take(int(m.raw32()))
	if f, c, r := m.sampleSpec(); f != 5 || c != 2 || r != 48000 {
		t.Errorf("spec %d %d %d", f, c, r)
	}
	if v := m.channelMap(); !bytes.Equal(v, []byte{1, 2}) {
		t.Errorf("map %v", v)
	}
	m.volume()
	if v := m.time(); !v.Equal(time.Unix(1, 5000)) {
		t.Errorf("time %v", v)
	}
	m.props()
	if m.err != nil || len(m.b) != 0 {
		t.Errorf("error %v, %d bytes left", m.err, len(m.b))
	}
}

func TestMalformed(t *testing.T) {
	m := message{b: []byte{'B', 1}}
	if m.u32(); !errors.Is(m.err, errProtocol) {
		t.Errorf("a value of another type gives %v", m.err)
	}
	for _, version := range []uint32{23, 35} {
		var p packet
		(&testDevice{id: "a", name: "A", channels: 2}).describe(&p, version, false)
		m := message{b: p.b}
		if d := m.deviceInfo(version, false); m.err != nil || len(m.b) != 0 || d.id != "a" || d.name != "A" || d.channels != 2 {
			t.Errorf("version %d: %+v, %v, %d bytes left", version, d, m.err, len(m.b))
		}
		for n := range p.b {
			m := message{b: p.b[:n]}
			if m.deviceInfo(version, false); m.err == nil {
				t.Errorf("version %d: no error for the first %d bytes of %d", version, n, len(p.b))
			}
		}
	}
}

func TestParseServers(t *testing.T) {
	got := parseServers("{no-such-machine}unix:/a unix:/b /c tcp:host tcp4:h:1 tcp6:[::1] other {x")
	want := []address{
		{"unix", "/b"}, {"unix", "/c"}, {"tcp", "host:4713"}, {"tcp4", "h:1"},
		{"tcp6", "[::1]:4713"}, {"tcp", "other:4713"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v", got[i], want[i])
		}
	}
}

func TestRing(t *testing.T) {
	q := ring{buf: make([]float32, 8)}
	in := []float32{1, 2, 3, 4, 5, 6}
	out := make([]float32, 8)
	next, want := float32(0), float32(0)
	for range 10 {
		for i := range in {
			next++
			in[i] = next
		}
		if n := q.write(asBytes(in), 2); n != 3 {
			t.Fatalf("wrote %d frames", n)
		}
		n := q.read(out, 2)
		for _, v := range out[:n*2] {
			if want++; v != want {
				t.Fatalf("read %v, want %v", v, want)
			}
		}
	}
	q.write(asBytes(in), 2)
	if n := q.write(asBytes(in), 2); n != 1 {
		t.Errorf("a full ring took %d frames, want 1", n)
	}
}
