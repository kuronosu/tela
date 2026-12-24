//go:build linux

package pulse

import (
	"bufio"
	"encoding/binary"
	"io"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// testServer is a sound server whose devices do what the test says: nothing
// is played until it calls play. It checks that each request is whole.
type testServer struct {
	t    *testing.T
	path string

	mu              sync.Mutex
	ln              net.Listener
	conn            net.Conn // the last client's
	version         uint32
	refuse          map[uint32]uint32 // errors for commands
	silent          map[uint32]bool   // commands left without an answer
	sinks, sources  []testDevice
	defSink, defSrc string
	streams         map[uint32]*testStream // of the last client
	next            uint32
	client          map[string]string // its properties
	cookie          []byte
	subscribed      uint32
	clients         int
	out             packet
}

type testDevice struct {
	id, name  string
	channels  byte
	monitorOf uint32 // plus one
}

// testStream is a stream of the client's on the server.
type testStream struct {
	channel         uint32
	record          bool
	channels        int
	device          string
	props           map[string]string
	target          uint32
	corked, deleted bool
	corks, flushes  int
	timings         int       // requests for the position
	samples         []float32 // what came, ever
	written, read   int64     // bytes
	latency         time.Duration
	ahead           time.Duration // of a monitor, until its samples are heard
	playing         bool
}

// newScript returns a server that is on no socket: see accept.
func newScript(t *testing.T) *testServer {
	return &testServer{
		t: t, version: 35,
		refuse: map[uint32]uint32{}, silent: map[uint32]bool{},
		sinks:   []testDevice{{id: "hdmi", name: "Television", channels: 8}, {id: "speakers", name: "Speakers", channels: 2}},
		sources: []testDevice{{id: "speakers.monitor", name: "Monitor of Speakers", channels: 2, monitorOf: 2}, {id: "mic", name: "Microphone", channels: 1}},
		defSink: "speakers", defSrc: "mic",
	}
}

// newTestServer returns a server on a socket, which PULSE_SERVER names.
func newTestServer(t *testing.T) *testServer {
	v := newScript(t)
	v.path = filepath.Join(t.TempDir(), "native")
	t.Setenv("PULSE_SERVER", "unix:"+v.path)
	t.Setenv("PULSE_COOKIE", filepath.Join(t.TempDir(), "none"))
	v.listen()
	t.Cleanup(v.die)
	return v
}

func (v *testServer) listen() {
	ln, err := net.Listen("unix", v.path)
	if err != nil {
		v.t.Fatal(err)
	}
	v.mu.Lock()
	v.ln = ln
	v.mu.Unlock()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			v.accept(nc)
		}
	}()
}

// accept serves a client on its connection.
func (v *testServer) accept(nc net.Conn) {
	v.mu.Lock()
	v.conn, v.streams = nc, map[uint32]*testStream{}
	v.clients++
	v.mu.Unlock()
	go v.serve(nc)
}

// die ends the server and its connections.
func (v *testServer) die() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ln.Close()
	if v.conn != nil {
		v.conn.Close()
		v.streams = nil
	}
}

func (v *testServer) serve(nc net.Conn) {
	r := bufio.NewReader(nc)
	for {
		h := make([]byte, headerSize)
		if _, err := io.ReadFull(r, h); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint32(h))
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		v.mu.Lock()
		if ch := binary.BigEndian.Uint32(h[4:]); ch != controlChannel {
			if s := v.streams[ch]; s != nil {
				off := int64(binary.BigEndian.Uint64(h[8:]))
				if f := binary.BigEndian.Uint32(h[16:]); off > 0 || off < s.read-s.written || f != 0 {
					v.t.Errorf("samples at %d bytes, with the flags %d, of %d", off, f, s.written-s.read)
					off = 0
				}
				s.samples = s.samples[:len(s.samples)+int(off/4)]
				s.written += int64(len(b)) + off
				s.samples = append(s.samples, unsafe.Slice((*float32)(unsafe.Pointer(&b[0])), len(b)/4)...)
			}
		} else {
			v.command(&message{b: b})
		}
		v.mu.Unlock()
	}
}

// send writes a command to the client. mu is held.
func (v *testServer) send(cmd, tag uint32, args func(*packet)) {
	v.out.reset()
	v.out.u32(cmd)
	v.out.u32(tag)
	if args != nil {
		args(&v.out)
	}
	v.out.finish(controlChannel)
	v.conn.Write(v.out.b)
}

func readProps(m *message) map[string]string {
	props := map[string]string{}
	m.tag(tagPropList)
	for m.err == nil && m.raw8() == tagString {
		k := string(m.cstring())
		m.u32()
		m.tag(tagArbitrary)
		props[k] = strings.TrimSuffix(string(m.take(int(m.raw32()))), "\x00")
	}
	return props
}

func (p *packet) usec(d time.Duration) {
	p.b = append(p.b, tagUsec)
	p.raw64(uint64(d / time.Microsecond))
}

func (p *packet) s64(v int64) {
	p.b = append(p.b, tagS64)
	p.raw64(uint64(v))
}

func (p *packet) formatInfo() {
	p.b = append(p.b, tagFormatInfo)
	p.u8(1)
	p.props([]prop{{"format.rate", "48000"}})
}

func (d *testDevice) describe(p *packet, version uint32, source bool) {
	p.u32(5)
	p.string(d.id)
	p.string(d.name)
	p.sampleSpec(3, d.channels, 48000)
	p.channelMap(make([]byte, d.channels))
	p.u32(1)
	p.volume(int(d.channels))
	p.bool(false)
	p.u32(d.monitorOf - 1) // undefined for none
	p.string("")
	p.usec(0)
	p.string("driver")
	p.u32(0)
	p.props([]prop{{"device.class", "sound"}})
	p.usec(0)
	p.b = append(p.b, tagVolume)
	p.raw32(volumeNorm)
	p.u32(0)
	p.u32(0)
	p.u32(undefined)
	p.u32(1) // ports
	p.string("port")
	p.string("Port")
	p.u32(1)
	if version >= 24 {
		p.u32(0)
	}
	if version >= 34 {
		p.string("")
		p.u32(0)
	}
	p.string("port")
	p.u8(1)
	p.formatInfo()
}

// command answers a request. mu is held.
func (v *testServer) command(m *message) {
	cmd, tag := m.u32(), m.u32()
	if v.silent[cmd] {
		return
	}
	if code := v.refuse[cmd]; code != 0 {
		v.send(cmdError, tag, func(p *packet) { p.u32(code) })
		return
	}
	stream := func() *testStream {
		s := v.streams[m.u32()]
		if s == nil {
			s = &testStream{}
		}
		return s
	}
	var reply func(*packet)
	failed := uint32(0)
	switch cmd {
	case cmdAuth:
		if n := m.u32(); n != protocolVersion {
			v.t.Errorf("the client's version is %#x", n)
		}
		m.tag(tagArbitrary)
		v.cookie = slices.Clone(m.take(int(m.raw32())))
		reply = func(p *packet) { p.u32(v.version) }
	case cmdSetClientName:
		v.client = readProps(m)
		reply = func(p *packet) { p.u32(1) }
	case cmdSubscribe:
		v.subscribed = m.u32()
	case cmdGetServerInfo:
		reply = func(p *packet) {
			for _, s := range []string{"test", "1", "user", "host"} {
				p.string(s)
			}
			p.sampleSpec(3, 2, 44100)
			p.string(v.defSink)
			p.string(v.defSrc)
			p.u32(1)
			p.channelMap([]byte{1, 2})
		}
	case cmdGetSinkInfo, cmdGetSourceInfo:
		m.u32()
		d := v.find(m.string(), cmd == cmdGetSourceInfo)
		if d == nil {
			failed = uint32(errNoEntity)
			break
		}
		reply = func(p *packet) { d.describe(p, v.version, cmd == cmdGetSourceInfo) }
	case cmdGetSinkInfoList, cmdGetSourceInfoList:
		list, source := v.sinks, cmd == cmdGetSourceInfoList
		if source {
			list = v.sources
		}
		reply = func(p *packet) {
			for _, d := range list {
				d.describe(p, v.version, source)
			}
		}
	case cmdCreatePlayback, cmdCreateRecord:
		reply, failed = v.create(m, cmd == cmdCreateRecord)
	case cmdCorkPlayback, cmdCorkRecord:
		s := stream()
		s.corked = m.bool()
		s.corks++
	case cmdFlushPlayback, cmdFlushRecord:
		s := stream()
		s.flushes++
		missing := s.written - s.read
		s.written = s.read
		if !s.record && missing > 0 {
			v.send(cmdRequest, undefined, func(p *packet) { p.u32(s.channel); p.u32(uint32(missing)) })
		}
	case cmdDeletePlayback, cmdDeleteRecord:
		stream().deleted = true
	case cmdSetPlaybackAttr:
		s := stream()
		m.u32()
		n := m.u32()
		m.u32()
		m.u32()
		m.bool()
		m.bool()
		more := n - s.target
		s.target = n
		reply = func(p *packet) {
			p.u32(1 << 22)
			p.u32(n)
			p.u32(n)
			p.u32(n / 4)
			p.usec(0)
		}
		defer v.send(cmdRequest, undefined, func(p *packet) { p.u32(s.channel); p.u32(more) })
	case cmdGetPlaybackLatency, cmdGetRecordLatency:
		s := stream()
		s.timings++
		asked := m.time()
		reply = func(p *packet) {
			if s.record {
				p.usec(s.ahead)
				p.usec(s.latency)
			} else {
				p.usec(s.latency)
				p.usec(0)
			}
			p.bool(s.playing && !s.corked)
			p.time(asked)
			p.time(time.Now())
			p.s64(s.written)
			p.s64(s.read)
		}
	default:
		v.t.Errorf("the client sent command %d", cmd)
	}
	if m.err != nil || len(m.b) > 0 {
		v.t.Errorf("command %d: %v, %d bytes left", cmd, m.err, len(m.b))
	}
	if failed != 0 {
		v.send(cmdError, tag, func(p *packet) { p.u32(failed) })
		return
	}
	v.send(cmdReply, tag, reply)
}

func (v *testServer) find(id string, source bool) *testDevice {
	list := v.sinks
	if source {
		list = v.sources
	}
	switch id {
	case "@DEFAULT_SINK@":
		id = v.defSink
	case "@DEFAULT_SOURCE@":
		id = v.defSrc
	}
	for i := range list {
		if list[i].id == id {
			return &list[i]
		}
	}
	return nil
}

func (v *testServer) create(m *message, record bool) (reply func(*packet), failed uint32) {
	s := &testStream{record: record, channel: v.next}
	v.next++
	format, channels, rate := m.sampleSpec()
	s.channels = int(channels)
	cmap := slices.Clone(m.channelMap())
	m.u32()
	s.device = m.string()
	m.u32()
	s.corked = m.bool()
	s.target = m.u32()
	if !record {
		m.u32()
		m.u32()
		m.u32()
		m.volume()
	}
	for range 9 {
		m.bool()
	}
	s.props = readProps(m)
	if record {
		m.u32()
		for range 3 {
			m.bool()
		}
		m.u8()
		m.volume()
		for range 5 {
			m.bool()
		}
	} else {
		for range 7 {
			m.bool()
		}
		m.u8()
	}
	if len(cmap) != int(channels) || format != sampleFormat {
		v.t.Errorf("a stream of format %d with %d channels and the map %v", format, channels, cmap)
	}
	if s.device == "" {
		s.device = v.defSink
		if record {
			s.device = v.defSrc
		}
	}
	d := v.find(s.device, record)
	if d == nil {
		return nil, uint32(errNoEntity)
	}
	v.streams[s.channel] = s
	return func(p *packet) {
		p.u32(s.channel)
		p.u32(9)
		if !record {
			p.u32(s.target)
		}
		p.u32(1 << 22)
		p.u32(s.target)
		if !record {
			p.u32(s.target)
			p.u32(s.target / 4)
		}
		p.sampleSpec(format, channels, rate)
		p.channelMap(cmap)
		p.u32(5)
		p.string(d.id)
		p.bool(false)
		p.usec(10 * time.Millisecond)
		p.formatInfo()
	}, 0
}

// ---- What the test makes it do ----

// stream returns the client's only stream that was not deleted.
func (v *testServer) stream() *testStream {
	v.t.Helper()
	var s *testStream
	waitFor(v.t, "a stream on the server", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		for _, c := range slices.Sorted(maps.Keys(v.streams)) {
			if !v.streams[c].deleted {
				s = v.streams[c]
			}
		}
		return s != nil
	})
	return s
}

// with runs f with the server's state.
func (v *testServer) with(f func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f()
}

// wait waits until the server's state is as ok says.
func (v *testServer) wait(what string, ok func() bool) {
	v.t.Helper()
	waitFor(v.t, what, func() bool { v.mu.Lock(); defer v.mu.Unlock(); return ok() })
}

// play hears n bytes of a stream and asks for as many.
func (v *testServer) play(s *testStream, n int) {
	v.with(func() {
		if !s.playing {
			s.playing = true
			v.send(cmdStarted, undefined, func(p *packet) { p.u32(s.channel) })
		}
		s.read += int64(n)
		v.send(cmdRequest, undefined, func(p *packet) { p.u32(s.channel); p.u32(uint32(n)) })
	})
}

// event sends a command about a stream.
func (v *testServer) event(cmd uint32, s *testStream, args func(*packet)) {
	v.with(func() {
		v.send(cmd, undefined, func(p *packet) {
			p.u32(s.channel)
			if args != nil {
				args(p)
			}
		})
	})
}

// capture sends samples to a record stream.
func (v *testServer) capture(s *testStream, samples []float32) {
	v.with(func() {
		b := make([]float32, headerSize/4+len(samples))
		copy(b[headerSize/4:], samples)
		putHeader(asBytes(b), s.channel)
		v.conn.Write(asBytes(b))
		s.written += int64(len(samples) * 4)
		s.read = s.written
	})
}
