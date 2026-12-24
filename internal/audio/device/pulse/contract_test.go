//go:build linux

package pulse

import (
	"maps"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/audio/device/devicetest"
)

// bench makes the test server play and capture, in the time of its bubble.
type bench struct {
	v     *testServer
	heard []float32 // of the streams that play
}

func (b *bench) pass(d time.Duration) {
	for ; d > 0; d -= 10 * time.Millisecond {
		time.Sleep(10 * time.Millisecond)
		b.v.mu.Lock()
		for _, c := range slices.Sorted(maps.Keys(b.v.streams)) {
			if s := b.v.streams[c]; !s.corked && !s.deleted {
				b.tick(s)
			}
		}
		b.v.mu.Unlock()
		synctest.Wait() // the driver has done what it does with that
	}
}

// tick plays or captures 10 ms of a stream. v.mu is held.
func (b *bench) tick(s *testStream) {
	if s.record {
		block := make([]float32, headerSize/4+480*s.channels)
		putHeader(asBytes(block), s.channel)
		b.v.conn.Write(asBytes(block))
		s.playing = true
		s.written += int64(480 * s.channels * 4)
		s.read = s.written
		return
	}
	n := int(min(s.written-s.read, int64(480*s.channels*4)))
	if n == 0 {
		return
	}
	waits := int(s.written-s.read) / 4
	first := len(s.samples) - waits
	b.heard = append(b.heard, s.samples[first:first+n/4]...)
	s.read += int64(n)
	if !s.playing {
		s.playing = true
		b.v.send(cmdStarted, undefined, func(p *packet) { p.u32(s.channel) })
	}
	b.v.send(cmdRequest, undefined, func(p *packet) { p.u32(s.channel); p.u32(uint32(n)) })
}

func (b *bench) plug() {
	var old []*testStream
	b.v.with(func() {
		for _, s := range b.v.streams {
			if !s.record && !s.deleted {
				old = append(old, s)
			}
		}
		b.v.sinks = append(b.v.sinks, testDevice{id: "headphones", name: "Headphones", channels: 2})
		b.v.defSink = "headphones"
		b.changed()
	})
	for _, s := range old {
		b.v.event(cmdPlaybackMoved, s, func(p *packet) {
			p.u32(6)
			p.string("headphones")
			p.bool(false)
			p.u32(1 << 22)
			p.u32(s.target)
			p.u32(s.target)
			p.u32(s.target / 4)
			p.usec(10 * time.Millisecond)
		})
	}
}

// unplug ends the streams of the sinks, with nothing to move them to.
func (b *bench) unplug() {
	var old []*testStream
	b.v.with(func() {
		b.v.sinks, b.v.defSink = nil, ""
		for _, s := range b.v.streams {
			if !s.record && !s.deleted {
				old = append(old, s)
			}
		}
		b.changed()
	})
	for _, s := range old {
		b.v.event(cmdPlaybackKilled, s, nil)
		b.v.with(func() { s.deleted = true })
	}
}

// changed tells a client that watches. v.mu is held.
func (b *bench) changed() {
	if b.v.subscribed != 0 {
		b.v.send(cmdSubscribeEvent, undefined, func(p *packet) { p.u32(0); p.u32(1) })
	}
}

// openScript returns a driver on the server, without a socket: a goroutine that
// waits for one holds the bubble's time.
func openScript(t *testing.T, v *testServer) *Driver {
	t.Helper()
	client, server := net.Pipe()
	v.accept(server)
	c := newConn(client)
	d := &Driver{closing: make(chan struct{}), patience: 600 * time.Millisecond, conn: c}
	t.Cleanup(func() { d.Close() })
	if err := c.hello("App", "org.example.App"); err != nil {
		t.Fatal(err)
	}
	if !c.setHandlers(d.look, func() { d.lost(c) }) {
		t.Fatal("the connection ended")
	}
	return d
}

// TestContract runs in a bubble, whose time passes only once the driver waits:
// how much a cut takes back, and what else depends on when the server told its
// position, is the driver's and not the machine's.
func TestContract(t *testing.T) {
	devicetest.Run(t, func(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { contract(t, name, f) })
		})
	})
}

func contract(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
	v := newScript(t)
	v.sinks, v.sources, v.defSrc = v.sinks[1:], nil, ""
	d := openScript(t, v)
	b := &bench{v: v}
	f(t, &devicetest.Bench{
		Driver: d,
		Pass:   b.pass,
		Heard: func() (heard []float32) {
			v.with(func() { heard = slices.Clone(b.heard) })
			return heard
		},
		Plug:   b.plug,
		Unplug: b.unplug,
		Microphone: func() {
			v.with(func() {
				v.sources = []testDevice{{id: "mic", name: "Microphone", channels: 1}}
				v.defSrc = "mic"
			})
		},
	})
	if name == "a thousand streams" {
		v.wait("the end of the streams on the server", func() bool {
			for _, s := range v.streams {
				if !s.deleted {
					return false
				}
			}
			return true
		})
	}
	// The bubble ends when every goroutine has: one that the driver left is a
	// deadlock.
	d.Close()
}
