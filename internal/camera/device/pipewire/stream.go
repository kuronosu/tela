//go:build linux

// What a node does is that of PipeWire's module-client-node (remote-node.c) and of its
// stream.c, Copyright © 2018 Wim Taymans, under the MIT license. See THIRD_PARTY.md.

package pipewire

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/orient"
)

// silent is how long a camera may give nothing before the stream fails: that of
// device/v4l2.
const silent = 10 * time.Second

// The methods and the events of a client node: pipewire/extensions/client-node.h.
const (
	clientNodeUpdate     = 2
	clientNodePortUpdate = 3
	clientNodeSetActive  = 4

	clientNodeTransport      = 0
	clientNodeSetIO          = 2
	clientNodeCommand        = 4
	clientNodePortSetParam   = 7
	clientNodePortUseBuffers = 8
	clientNodePortSetIO      = 9
	clientNodeSetActivation  = 10
	clientNodePortSetMixInfo = 11

	clientNodeVersion = 6
)

// The commands of a node: spa/node/command.h.
const (
	commandSuspend = 0
	commandPause   = 1
	commandStart   = 2
)

// The activation of a node, by which nodes of several programs wake each other: struct
// pw_node_activation of pipewire/private.h. Its numbers have the same places in 32 and
// in 64 bits.
const (
	activationStatus        = 0
	activationResult        = 8
	activationPending       = 16
	activationSignalTime    = 32
	activationAwakeTime     = 40
	activationFinishTime    = 48
	activationClientVersion = 540
	activationServerVersion = 544
	activationDriver        = 548
	activationSize          = 560

	statusNotTriggered = 0
	statusTriggered    = 1
	statusAwake        = 2
	statusFinished     = 3
	statusInactive     = 4
)

// The area where a buffer goes from one node to the next: struct spa_io_buffers. The
// number of the buffer follows the status.
const (
	ioBuffers     = 1
	ioBuffersSize = 8
	// ioPosition is another area: that of the node that leads the graph, whose ID is
	// at positionDriver.
	ioPosition     = 7
	positionDriver = 4

	ioNeedData = 1
	ioHaveData = 2
)

// metaTurn is what a buffer has beside its picture: how it is turned.
const metaTurn = 8

// upright are the turns that undo each value of metaTurn (enum
// spa_meta_videotransform_value): the picture was turned by so many quarters, not
// clockwise, and before that, from 4 on, mirrored.
var upright = [8]orient.Turn{
	{}, {Swap: true, FlipX: true}, {FlipX: true, FlipY: true}, {Swap: true, FlipY: true},
	{FlipX: true}, {Swap: true}, {FlipY: true}, {Swap: true, FlipX: true, FlipY: true},
}

const (
	chunkSize      = 16
	chunkCorrupted = 1

	// What a buffer may have, as in PipeWire, but for the parts: a picture has three.
	maxBuffers = 64
	maxMetas   = 16
	maxParts   = 4
	maxLinks   = 8
	maxTargets = 64
)

// target is a node to wake when this one ends its turn.
type target struct {
	id    uint32
	act   *mapping
	event int
}

func (t *target) free() {
	t.act.free()
	unix.Close(t.event)
}

// link is what connects an output, here that of a camera, to the port of the stream.
type link struct {
	io      *mapping
	buffers []*buffer
}

type buffer struct {
	chunks *mapping // where each part is, at an offset
	at     int
	turn   int // the offset of its metaTurn, or -1
	parts  []*mapping
}

func (b *buffer) free() {
	b.chunks.free()
	for _, p := range b.parts {
		p.free()
	}
}

// shot is a picture in a buffer: where it is in each part.
type shot struct {
	b     *buffer
	parts [maxParts]struct {
		offset, size uint32
		stride       int32
	}
	corrupted bool
	turn      uint32
}

// stream is a camera that is on: a node of this process in the graph of the server's,
// with one port, for the pictures. The goroutine of its connection sets it up, another
// takes its turns in the graph, and a third one, run, converts the pictures.
type stream struct {
	cfg  device.Config
	info device.Info
	c    *conn
	id   uint32
	wish convert.Mode
	// chosen is what the camera is asked for, if it said what it has.
	chosen mode
	chose  bool

	silent  time.Duration
	first   chan struct{} // closed when a picture came
	fresh   chan struct{} // there may be a new shot
	broken  chan struct{} // closed by fail
	closing chan struct{} // closed by Close
	once    sync.Once
	done    chan struct{} // closed when everything is free
	ended   error         // why, if a picture never came

	mu      sync.Mutex
	err     error // why broken
	act     *mapping
	wake    *os.File
	running bool
	targets []*target
	links   map[uint32]*link
	shot    shot // the newest, if it has a buffer
	picture convert.Picture
	set     bool // the format of picture
	told    int  // how many times the port was

	// using is held while a shot is converted, by who had mu when taking it: its
	// memory stays.
	using sync.Mutex
}

// start makes the node, for the server to connect it to the camera.
func (s *stream) start(to *node) {
	props := [][2]string{
		{"node.name", about()[0][1]},
		{"node.description", about()[0][1]},
		{"media.type", "Video"},
		{"media.category", "Capture"},
		{"media.role", "Camera"},
		{"media.class", "Stream/Input/Video"},
		{"node.autoconnect", "true"},
		{"node.dont-reconnect", "true"},
		{"node.dont-fallback", "true"},
		{"node.dont-move", "true"},
	}
	if to.serial != "" {
		props = append(props, [2]string{"target.object", to.serial})
	} else { // of before PipeWire 0.3.44
		props = append(props, [2]string{"node.target", fmt.Sprint(to.id)})
	}
	go s.run()
	s.mu.Lock() // the first event waits for the ID
	defer s.mu.Unlock()
	s.id = s.c.create(idCore, coreCreateObject, s, func(w *builder) {
		w.string("client-node")
		w.string(interfaceClientNode)
		w.int(clientNodeVersion)
		mark := w.open(typeStruct)
		w.dict(props)
		w.close(mark)
	})
	const (
		updateInfo = 2

		changeFlags, changeProps, changeParams = 1, 2, 4

		realTime = 1 // it does not wait in its turns
	)
	s.c.send(s.id, clientNodeUpdate, func(w *builder) {
		w.int(updateInfo, 0) // no parameters
		mark := w.open(typeStruct)
		w.int(1, 0) // the ports that it may have, for inputs and outputs
		w.long(changeFlags | changeProps | changeParams)
		w.long(realTime)
		w.dict(props)
		w.int(0)
		w.close(mark)
	})
	s.port(nil)
}

// port tells the server what the port takes, and the format that it has, if any. s.mu is
// held, as in all of those below that do not say otherwise.
func (s *stream) port(format []byte) {
	const (
		updateParams, updateInfo = 1, 2

		changeFlags, changeRate, changeProps, changeParams = 1, 2, 4, 8

		serial, readable, writable = 1, 2, 4
	)
	var params builder
	n := offer(&params, s.chosen, s.chose, s.wish)

	mark := params.open(typeObject, objectBuffers, paramBuffers)
	params.prop(1) // the number of buffers
	params.choice(choiceRange, typeInt, []uint32{4}, []uint32{1}, []uint32{maxBuffers})
	params.prop(6) // the memory
	params.choice(choiceFlags, typeInt, []uint32{1 << dataMemFd})
	params.close(mark)

	mark = params.open(typeObject, objectMeta, paramMeta)
	params.prop(1)
	params.id(metaTurn)
	params.prop(2) // its size
	params.int(4)
	params.close(mark)

	mark = params.open(typeObject, objectIO, paramIO)
	params.prop(1)
	params.id(ioBuffers)
	params.prop(2)
	params.int(ioBuffersSize)
	params.close(mark)
	n += 3

	flags := uint32(writable)
	if format != nil {
		flags |= readable
		params.b = append(params.b, format...)
		n++
	}
	s.told++
	flags |= serial * uint32(s.told%2) // the format is another
	s.c.send(s.id, clientNodePortUpdate, func(w *builder) {
		w.int(0, 0) // the input 0
		w.int(updateParams|updateInfo, uint32(n))
		w.b = append(w.b, params.b...)
		mark := w.open(typeStruct)
		w.long(changeFlags | changeRate | changeProps | changeParams)
		w.long(0)
		w.int(0, 1) // no rate
		w.dict([][2]string{{"port.name", "input_0"}, {"port.group", "stream.0"}})
		w.int(5)
		for _, p := range [][2]uint32{{paramEnumFormat, readable}, {paramFormat, flags}, {paramBuffers, readable}, {paramMeta, readable}, {paramIO, readable}} {
			w.id(p[0])
			w.int(p[1])
		}
		w.close(mark)
	})
}

// fail ends the stream because of an error. The first one counts. s.mu is not held.
func (s *stream) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
		close(s.broken)
	}
}

// refused implements proxy.
func (s *stream) refused(err *remoteError) { s.fail(refusal(s.info.Name, err)) }

// lost is the camera going. s.mu is not held.
func (s *stream) lost(why error) {
	if why == nil {
		s.fail(fmt.Errorf("%w: %s was unplugged", device.ErrNoCamera, s.info.Name))
		return
	}
	s.fail(refusal(s.info.Name, why))
}

// event implements proxy.
func (s *stream) event(m *message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m.op {
	case clientNodeTransport:
		return s.transport(m)
	case clientNodeSetIO:
		return s.setPosition(m)
	case clientNodeCommand:
		if o := m.object(); m.err == nil && o.kind == commandNode {
			s.command(o.id)
		}
	case clientNodePortSetParam:
		return s.setParam(m)
	case clientNodePortUseBuffers:
		return s.useBuffers(m)
	case clientNodePortSetIO:
		return s.setIO(m)
	case clientNodeSetActivation:
		return s.setActivation(m)
	case clientNodePortSetMixInfo:
		_, _, id, peer := m.int(), m.int(), m.int(), m.int()
		if m.err == nil && peer == none {
			s.unlink(id)
		}
	}
	return m.err
}

// transport is how the server wakes the node.
func (s *stream) transport(m *message) error {
	wake, lead := m.takeFd(), m.takeFd()
	id, offset, size := m.int(), m.int(), m.int()
	closeAll([]int{lead}) // for a node that leads the graph
	act, err := s.activation(m, id, offset, size)
	if err != nil || wake < 0 {
		closeAll([]int{wake})
		act.free()
		return cmp.Or(err, errPOD)
	}
	s.leave()
	word(act.b, activationClientVersion).Store(1)
	_ = unix.SetNonblock(wake, true) // it is already, or Close could not end a read
	s.act, s.wake = act, os.NewFile(uintptr(wake), "the turn of a node")
	go s.turns(act, s.wake)
	s.c.send(s.id, clientNodeSetActive, func(w *builder) { w.yes() })
	return nil
}

func (s *stream) activation(m *message, id, offset, size uint32) (*mapping, error) {
	if m.err != nil {
		return nil, m.err
	}
	if size < activationSize || offset%8 != 0 {
		return nil, fmt.Errorf("an activation of %d bytes at %d", size, offset)
	}
	return s.c.memory(id, offset, size, true)
}

// leave frees what the turns use.
func (s *stream) leave() {
	if s.act == nil {
		return
	}
	s.command(commandPause)
	s.wake.Close()
	s.act.free()
	s.act, s.wake = nil, nil
}

func (s *stream) setActivation(m *message) error {
	node, event := m.int(), m.takeFd()
	id, offset, size := m.int(), m.int(), m.int()
	if id == none || m.err != nil {
		closeAll([]int{event})
		i := slices.IndexFunc(s.targets, func(t *target) bool { return t.id == node })
		if i >= 0 && m.err == nil {
			s.targets[i].free()
			s.targets = slices.Delete(s.targets, i, i+1)
		}
		return m.err
	}
	act, err := s.activation(m, id, offset, size)
	if err != nil || event < 0 || len(s.targets) == maxTargets {
		closeAll([]int{event})
		act.free()
		return cmp.Or(err, errPOD)
	}
	s.targets = append(s.targets, &target{node, act, event})
	return nil
}

func (s *stream) command(id uint32) {
	if s.act == nil {
		return
	}
	status := word(s.act.b, activationStatus)
	switch {
	case id == commandStart && !s.running:
		s.running = true
		status.Store(statusFinished) // the next turn can begin
	case (id == commandPause || id == commandSuspend) && s.running:
		s.running = false
		if status.Swap(statusInactive) <= statusAwake {
			s.pass(now()) // the others wait for this turn
		}
	}
}

func now() uint64 {
	var t unix.Timespec
	_ = unix.ClockGettime(unix.CLOCK_MONOTONIC, &t)
	return uint64(t.Nano())
}

// turns takes those of the node, until wake is closed. s.mu is not held.
func (s *stream) turns(act *mapping, wake *os.File) {
	var n [8]byte
	for {
		if _, err := wake.Read(n[:]); err != nil {
			return
		}
		s.mu.Lock()
		if s.act != act {
			s.mu.Unlock()
			return
		}
		s.turn()
		s.mu.Unlock()
	}
}

// turn takes the picture that the camera left, and wakes who comes after. The camera
// waits for it: nothing is converted here.
func (s *stream) turn() {
	a := s.act.b
	status := word(a, activationStatus)
	if !status.CompareAndSwap(statusTriggered, statusAwake) {
		return
	}
	*time64(a, activationAwakeTime) = now()
	if s.running {
		for _, l := range s.links {
			s.take(l)
		}
	}
	word(a, activationResult).Store(ioNeedData | ioHaveData)
	mine := status.CompareAndSwap(statusAwake, statusFinished)
	end := now()
	*time64(a, activationFinishTime) = end
	if mine { // else the server stopped waiting
		s.pass(end)
	}
}

// pass wakes the nodes that wait only for this one.
func (s *stream) pass(now uint64) {
	for _, t := range s.targets {
		a := t.act.b
		if word(a, activationPending).Add(^uint32(0)) != 0 {
			continue
		}
		status := word(a, activationStatus)
		if word(a, activationServerVersion).Load() == 0 {
			status.Store(statusTriggered)
		} else if !status.CompareAndSwap(statusNotTriggered, statusTriggered) {
			continue
		}
		*time64(a, activationSignalTime) = now
		_, _ = unix.Write(t.event, order.AppendUint64(nil, 1))
	}
}

// take takes the picture of a link, in place of one that was not converted. The camera
// fills the buffer again after those that it has left, so there is time to read it.
func (s *stream) take(l *link) {
	if l.io == nil {
		return
	}
	status, id := word(l.io.b, 0), word(l.io.b, 4)
	if status.Load() != ioHaveData {
		return
	}
	n := id.Load()
	status.Store(ioNeedData)
	if uint64(n) >= uint64(len(l.buffers)) {
		return
	}
	b := l.buffers[n]
	s.shot = shot{b: b}
	if b.turn >= 0 {
		s.shot.turn = word(b.chunks.b, b.turn).Load()
	}
	for i := range b.parts {
		at := b.at + i*chunkSize
		p := &s.shot.parts[i]
		p.offset = word(b.chunks.b, at).Load()
		p.size = word(b.chunks.b, at+4).Load()
		p.stride = int32(word(b.chunks.b, at+8).Load())
		s.shot.corrupted = s.shot.corrupted || word(b.chunks.b, at+12).Load()&chunkCorrupted != 0
	}
	select {
	case s.fresh <- struct{}{}:
	default:
	}
}

// link returns that of a number, and makes it if there is none.
func (s *stream) link(id uint32) (*link, error) {
	l := s.links[id]
	if l == nil {
		if len(s.links) == maxLinks {
			return nil, errors.New("too many links")
		}
		l = &link{}
		s.links[id] = l
	}
	return l, nil
}

func (s *stream) unlink(id uint32) {
	if l := s.links[id]; l != nil {
		s.clear(l)
		l.io.free()
		delete(s.links, id)
	}
}

// clear frees the buffers of a link, after the picture that is being converted.
func (s *stream) clear(l *link) {
	s.using.Lock()
	defer s.using.Unlock()
	s.shot = shot{}
	for _, b := range l.buffers {
		b.free()
	}
	l.buffers = nil
}

// setPosition follows another leader: the camera, when the link is made. A server waits
// for its nodes to say that they know it before it gives them turns.
func (s *stream) setPosition(m *message) error {
	kind, id, offset, size := m.id(), m.int(), m.int(), m.int()
	if m.err != nil || kind != ioPosition || id == none || s.act == nil {
		return m.err
	}
	if size < positionDriver+4 || offset%4 != 0 {
		return errPOD
	}
	p, err := s.c.memory(id, offset, size, false)
	if err != nil {
		return err
	}
	defer p.free()
	word(s.act.b, activationDriver).Store(word(p.b, positionDriver).Load())
	return nil
}

func (s *stream) setIO(m *message) error {
	_, _, to, kind := m.int(), m.int(), m.int(), m.id()
	id, offset, size := m.int(), m.int(), m.int()
	if m.err != nil || kind != ioBuffers {
		return m.err
	}
	l, err := s.link(to)
	if err != nil {
		return err
	}
	var io *mapping
	if id != none {
		if size < ioBuffersSize || offset%4 != 0 {
			return errPOD
		}
		if io, err = s.c.memory(id, offset, size, true); err != nil {
			return err
		}
	}
	l.io.free()
	l.io = io
	return nil
}

func (s *stream) setParam(m *message) error {
	_, _, id, _ := m.int(), m.int(), m.id(), m.int()
	raw := m.b
	o := m.object()
	if m.err != nil || id != paramFormat {
		return m.err
	}
	raw = raw[:len(raw)-len(m.b)]
	for _, l := range s.links {
		s.clear(l)
	}
	s.picture, s.set = convert.Picture{}, false
	if o.kind == 0 {
		s.port(nil)
		return nil
	}
	if s.picture, s.set = picture(o); !s.set {
		return fmt.Errorf("%w: a format that was not offered", device.ErrUnsupported)
	}
	s.port(raw)
	return nil
}

func (s *stream) useBuffers(m *message) error {
	_, _, to, flags, n := m.int(), m.int(), m.int(), m.int(), m.int()
	if m.err != nil {
		return m.err
	}
	l, err := s.link(to)
	if err != nil {
		return err
	}
	s.clear(l)
	if flags != 0 || n > maxBuffers {
		return fmt.Errorf("%d buffers with the flags %#x", n, flags)
	}
	for range n {
		b, err := s.buffer(m)
		if err != nil {
			return err
		}
		l.buffers = append(l.buffers, b)
	}
	return nil
}

// buffer maps the next one of an event: a memory with what is said of it (metas) and
// where each part is, and then the parts, in others.
func (s *stream) buffer(m *message) (_ *buffer, err error) {
	id, offset, size, metas := m.int(), m.int(), m.int(), m.int()
	if metas > maxMetas {
		return nil, errPOD
	}
	at, turn := uint64(0), -1
	for range metas {
		kind, size := m.id(), uint64(m.int())
		if kind == metaTurn && size >= 4 {
			turn = int(at)
		}
		at += (size + 7) &^ 7
	}
	n := m.int()
	if m.err != nil || n == 0 || n > maxParts || offset%8 != 0 || at+uint64(n)*chunkSize > uint64(size) {
		return nil, errPOD
	}
	b := &buffer{at: int(at), turn: turn}
	defer func() {
		if err != nil {
			b.free()
		}
	}()
	if b.chunks, err = s.c.memory(id, offset, size, false); err != nil {
		return nil, err
	}
	for range n {
		kind, id, _, offset, size := m.id(), m.int(), m.int(), m.int(), m.int()
		if m.err != nil || kind != dataMemID {
			return nil, cmp.Or(m.err, fmt.Errorf("a buffer in memory of the type %d", kind))
		}
		p, err := s.c.memory(id, offset, size, false)
		if err != nil {
			return nil, err
		}
		b.parts = append(b.parts, p)
	}
	return b, nil
}

// run converts the pictures and gives them, until Close or until the stream fails, and
// then frees everything. s.mu is not held, as in what follows.
func (s *stream) run() {
	came := false
	err := s.give(func() {
		came = true
		close(s.first)
	})
	s.c.close()
	<-s.c.done // no event comes any more
	s.mu.Lock()
	s.leave()
	for id := range s.links {
		s.unlink(id)
	}
	for _, t := range s.targets {
		t.free()
	}
	s.targets = nil
	s.mu.Unlock()
	if !came {
		s.ended = err
	}
	close(s.done)
	// After done, as Failed may call Close.
	if came && !s.isClosing() {
		s.cfg.Failed(err)
	}
}

func (s *stream) isClosing() bool {
	select {
	case <-s.closing:
		return true
	default:
		return false
	}
}

// give returns why the stream ends. It calls came before the first picture.
func (s *stream) give(came func()) error {
	var pool convert.Pool
	quiet := time.NewTimer(s.silent)
	defer quiet.Stop()
	bad, any := 0, false
	for {
		select {
		case <-s.closing:
			return nil
		case <-s.broken:
			return s.why()
		case <-s.c.done:
			return s.why()
		case <-quiet.C:
			return s.mute()
		case <-s.fresh:
		}
		s.mu.Lock()
		taken, p := s.shot, s.picture
		s.shot = shot{}
		if taken.b == nil || !s.set {
			s.mu.Unlock()
			continue
		}
		s.using.Lock()
		s.mu.Unlock()
		f, err := taken.frame(&pool, &p)
		s.using.Unlock()
		quiet.Reset(s.silent)
		if err != nil {
			if bad++; bad == device.MaxBad {
				return device.Unreadable(s.info.Name, err)
			}
			continue
		}
		bad = 0
		if s.isClosing() {
			f.Done()
			return nil
		}
		if !any {
			any = true
			came()
		}
		s.cfg.Frame(f)
	}
}

// why is the error of a stream that is broken, or whose connection ended.
func (s *stream) why() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	return refusal(s.info.Name, s.c.err)
}

// mute is the error of a camera that gives nothing.
func (s *stream) mute() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.set {
		return device.Advice{
			Err: fmt.Errorf("camera: PipeWire does not connect the app to %s", s.info.Name),
			Do:  "check that its session manager runs (systemctl --user status wireplumber), or close what else uses the camera, and open it again",
		}
	}
	return device.Advice{Err: fmt.Errorf("camera: %s gives no pictures", s.info.Name), Do: "connect it again, or close what else uses it, and open it again"}
}

// frame converts the picture.
func (s *shot) frame(pool *convert.Pool, p *convert.Picture) (f device.Frame, err error) {
	if s.corrupted {
		return f, errors.New("parts of them are lost on their way")
	}
	var parts [maxParts][]byte
	for i, m := range s.b.parts {
		m.begin()
		defer m.end()
		at := min(int64(s.parts[i].offset), int64(len(m.b)))
		b := m.b[at:]
		parts[i] = b[:min(int64(s.parts[i].size), int64(len(b)))]
	}
	stride := int(s.parts[0].stride)
	if s.turn < uint32(len(upright)) {
		p.Turn = upright[s.turn]
	}
	p.SetPlanes(parts[0], stride)
	if len(s.b.parts) > 1 { // each plane in its own
		copy(p.Planes[:], parts[:])
	}
	if p.Format == convert.RGBx || p.Format == convert.BGRx {
		f.RGBA, f.Release, err = pool.RGBA(p)
		return f, err
	}
	f.Frame, err = pool.Frame(p)
	return f, err
}

// Info implements device.Stream.
func (s *stream) Info() device.Info { return s.info }

// Close implements device.Stream. The app leaves the camera at once, and waits for the
// picture that is being converted, some milliseconds. The light goes out when PipeWire
// turns the camera off: if nothing else uses it, its session manager waits some seconds.
func (s *stream) Close() {
	s.once.Do(func() { close(s.closing) })
	<-s.done
}
