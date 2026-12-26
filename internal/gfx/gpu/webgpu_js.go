package gpu

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"strings"
	"syscall/js"
	"unsafe"

	"github.com/kuronosu/tela/internal/gfx/gpu/webjs"
)

// The WebGPU device of a browser (ADR-354). It executes the frames the
// Vulkan device does, with the shaders of shaders/*.wgsl, and has two
// halves. This one follows the Encoder's resources (which texture is in
// which slot, what it holds) and writes a frame as one block of bytes: what
// the shaders read, then the commands, as words. The other, webjs/webgpu.js,
// is a loop over those words that calls the browser. A call from Go costs
// 0.4 µs, 1 with four arguments and 4 more when it returns an object (which
// gets a finalizer), and a batch needs four; so a frame crosses twice: the
// block is copied out, and the loop is called.
//
// Nothing here waits for the GPU. Draw and Shift leave their commands
// pending until something needs them done: the next Draw (whose data takes
// the place of the last one's), Present, ReadPixels. What the browser finds
// wrong it says later, so an error comes with a call after the one that
// caused it, or, when none follows, through Config.Lost. Any error loses the
// device: nothing is known of what it drew since.

var (
	//go:embed shaders/quad.vert.wgsl
	vertexWGSL string
	//go:embed shaders/quad.frag.wgsl
	quadWGSL string
	//go:embed shaders/plain.frag.wgsl
	plainWGSL string
	//go:embed shaders/filter.frag.wgsl
	filterWGSL string
	//go:embed shaders/blit.wgsl
	blitWGSL string
)

// The commands of webgpu.js, each followed by its operands.
const (
	opEnd        = iota
	opBuffer         // buffer, offset, size
	opTexture        // slot, width, height, layers, format
	opDestroy        // slot
	opWrite          // slot, layer, x, y, width, height, offset, bytes per row
	opCopy           // from slot, x, y, to slot, x, y, width, height, layers
	opPass           // slot, uniforms, clear, color
	opPipeline       // pipeline
	opNewGroup       // group, three slots
	opGroup          // group
	opScissor        // x, y, width, height
	opDraw           // first, count
	opMove           // from slot, to slot
	opPresent        // surface, slot
	pipelineF16  = 5 // the filter pipeline into FormatRGBA16F
	uniformBytes = 16
)

// The buffers, in the order of webgpu.js.
const (
	bufInstances = iota
	bufSegments
	bufTaps
	bufEdges
	bufUniforms
)

// The first slots of the textures. The others come and go.
const (
	slotNone     = iota // one pixel, for what a batch does not read
	slotRamps           // the gradient ramps
	slotAtlas           // the atlases, one each
	slotFree     = slotAtlas + NumAtlases
	formatR8     = 2 // after the TargetFormats
	formatRG8    = 3
	directUpload = 1 << 22 // the bytes of an image copied out at once
)

// webDevice is a Device over a GPUDevice.
type webDevice struct {
	obj js.Value // what webgpu.js returns
	// The functions of obj called for every frame: a call by name also
	// carries the name across.
	run  js.Value
	name string
	max  int
	// align is the distance between the uniforms of two passes.
	align int
	funcs []js.Func
	lost  func(error)

	// staging is the JavaScript array of room bytes that run reads.
	staging js.Value
	room    int
	// buf is the pending block: data, then cmds are appended.
	buf  []byte
	cmds []int32

	// slots holds the freed slots, next the first never used.
	slots []int32
	next  int32

	rampRows int
	uploaded []byte // the ramps the texture holds
	atlases  [NumAtlases]AtlasInfo
	copies   uploadPlan
	images   map[uint64]webTexture
	spare    []webTexture // released by the frame being drawn
	targets  map[int]*webSurface
	scratch  webTexture // of the shifts
	gen      int
	made     int // counts the textures of images, for tests

	// groups are the bind groups of the textures batches read, by their
	// slots; a group goes with the first of its textures.
	groups     map[[3]int32]int32
	groupSlots []int32
	groupNext  int32

	resID, resSerial uint64
	err              error // why nothing more is drawn
	closed           bool
}

// webTexture is a texture of an image, or the scratch surface: its slot, 0
// for none, and what it was made as.
type webTexture struct {
	slot, w, h, format int32
}

// webSurface is a texture passes draw into.
type webSurface struct {
	webTexture
	gen int
}

// ErrUnavailable is returned by Open when the browser gives the program no
// GPU device, or one whose frames a page does not show.
var ErrUnavailable = errors.New("gpu: no GPU")

// Open opens the browser's GPU device. It waits for the browser, so it must
// not be called inside one of its callbacks.
func Open(cfg Config) (Device, error) { return Start(cfg).Wait(cfg.Lost) }

// Opening is a device that the browser is asked for.
type Opening struct {
	d    *webDevice
	done chan error // the answer of the browser, nil when it is not waited for
	err  error
}

// Start asks the browser for its device, and has it compile the shaders as
// soon as it gives one: at once, when the page asked before the program was
// here.
func Start(cfg Config) *Opening {
	o := &Opening{d: &webDevice{next: slotFree, images: map[uint64]webTexture{}, targets: map[int]*webSurface{}, groups: map[[3]int32]int32{}}}
	o.err = o.start(cfg)
	return o
}

func (o *Opening) start(cfg Config) (err error) {
	defer caught(&err)
	d := o.d
	script := js.Global().Get(webjs.Name)
	if !script.Truthy() {
		doc := js.Global().Get("document")
		if !doc.Truthy() {
			return fmt.Errorf("%w: there is no page", ErrUnavailable)
		}
		el := doc.Call("createElement", "script")
		el.Set("text", webjs.Script())
		doc.Get("head").Call("append", el) // which runs it
		el.Call("remove")
		if script = js.Global().Get(webjs.Name); !script.Truthy() {
			return fmt.Errorf("%w: the page's Content-Security-Policy refuses the renderer's script: add the hash that the browser's error names to its script-src", ErrUnavailable)
		}
	}
	code, opts := js.Global().Get("Object").New(), js.Global().Get("Object").New()
	for i, src := range [...]string{vertexWGSL, quadWGSL, plainWGSL, filterWGSL, blitWGSL} {
		code.Set([...]string{"vertex", "quad", "plain", "filter", "blit"}[i], src)
	}
	opts.Set("code", code)
	opts.Set("force", !cfg.HardwareOnly)
	if cfg.Device != "" {
		opts.Set("power", cfg.Device)
	}
	opts.Set("changed", d.fn(func(js.Value, []js.Value) any {
		if d.run.Truthy() && d.err == nil {
			if err := d.lose(d.obj.Get("error").String()); d.lost != nil {
				d.lost(err)
			}
		}
		return nil
	}))
	d.obj = script.Invoke(opts)
	p := d.obj.Call("open")
	if d.obj.Get("ready").Bool() {
		return nil
	}
	o.done = make(chan error, 1)
	p.Call("then", d.fn(func(js.Value, []js.Value) any { o.done <- nil; return nil }),
		d.fn(func(_ js.Value, args []js.Value) any {
			o.done <- errors.New(args[0].Get("message").String())
			return nil
		}))
	return nil
}

// Ready reports that Wait does not wait.
func (o *Opening) Ready() bool { return o.done == nil }

// Wait returns the device. lost is Config.Lost.
func (o *Opening) Wait(lost func(error)) (Device, error) {
	d := o.d
	if o.err == nil && o.done != nil {
		if err := <-o.done; err != nil {
			if o.err = fmt.Errorf("%w: %w", ErrUnavailable, err); err.Error() == "software" {
				o.err = ErrSoftwareDevice
			}
		}
	}
	if o.err == nil {
		d.lost = lost
		o.err = d.opened()
	}
	if o.err != nil {
		d.Close()
		return nil, o.err
	}
	return d, nil
}

func (d *webDevice) opened() (err error) {
	defer caught(&err)
	d.run = d.obj.Get("run")
	d.name, d.max, d.align = d.obj.Get("info").String(), d.obj.Get("limit").Int(), d.obj.Get("uniform").Int()
	d.growRamps(1)
	for i := range d.atlases {
		d.sizeAtlas(i, AtlasInfo{})
	}
	return d.flush()
}

func (d *webDevice) fn(f func(js.Value, []js.Value) any) js.Func {
	fn := js.FuncOf(f)
	d.funcs = append(d.funcs, fn)
	return fn
}

// caught turns a JavaScript exception into an error.
func caught(err *error) {
	switch r := recover().(type) {
	case nil:
	case js.Error:
		*err = fmt.Errorf("%w: %s", ErrUnavailable, r.Get("message").String())
	default:
		panic(r)
	}
}

func (d *webDevice) Name() string       { return d.name }
func (d *webDevice) MaxTargetSize() int { return d.max }

// DeviceID implements Identified: a browser says no more than a name.
func (d *webDevice) DeviceID() DeviceID { return DeviceID{Name: d.name} }

var _ Identified = (*webDevice)(nil) // Texture.Device asks for it

func (d *webDevice) usable() error {
	if d.closed {
		return errors.New("gpu: the device is closed")
	}
	return d.err
}

// Close destroys the device, with everything it has.
func (d *webDevice) Close() {
	if d.closed {
		return
	}
	d.closed = true
	if d.obj.Truthy() {
		d.obj.Call("close")
	}
	for _, f := range d.funcs {
		f.Release()
	}
	*d = webDevice{closed: true, name: d.name, max: d.max}
}

// lose ends the device after an error.
func (d *webDevice) lose(why string) error {
	if d.err == nil {
		d.err = fmt.Errorf("%w: %s", ErrDeviceLost, strings.TrimSpace(why))
		if d.obj.Get("blind").Bool() {
			d.err = fmt.Errorf("%w, and another would do no better: %w", d.err, ErrUnavailable)
		}
		d.buf, d.cmds = nil, nil
	}
	return d.err
}

// try runs f, whose JavaScript exception loses the device.
func (d *webDevice) try(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(js.Error)
			if !ok {
				panic(r)
			}
			err = d.lose(e.Error())
		}
	}()
	f()
	return nil
}

// flush executes the pending commands.
func (d *webDevice) flush() error {
	if err := d.usable(); err != nil {
		return err
	}
	if len(d.cmds) == 0 {
		return nil
	}
	d.cmds = append(d.cmds, opEnd)
	at := len(d.buf)
	d.buf = append(d.buf, bytesOf(d.cmds)...)
	d.cmds = d.cmds[:0]
	return d.try(func() {
		d.grow(len(d.buf))
		js.CopyBytesToJS(d.staging, d.buf)
		d.buf = d.buf[:0]
		if d.run.Invoke(at/4).Int() != 0 {
			panic(js.Error{Value: d.obj.Get("why")})
		}
	})
}

// grow makes the staging array hold n bytes.
func (d *webDevice) grow(n int) {
	if n > d.room {
		d.staging = d.obj.Call("room", n)
		d.room = d.staging.Length()
	}
}

// cmd writes a command. Inlined, its 30 calls are 50 KB of the program.
//
//go:noinline
func (d *webDevice) cmd(words ...int32) { d.cmds = append(d.cmds, words...) }

// data appends b to the pending block and returns where it is.
//
//go:noinline
func (d *webDevice) data(b []byte) int32 {
	at := len(d.buf)
	d.buf = append(d.buf, b...)
	for len(d.buf)&3 != 0 {
		d.buf = append(d.buf, 0)
	}
	return int32(at)
}

// upload fills a buffer with b.
func (d *webDevice) upload(buf int32, b []byte) {
	if len(b) > 0 {
		at := d.data(b)
		d.cmd(opBuffer, buf, at, int32(len(d.buf))-at)
	}
}

// bytesOf returns the memory of s, whose values are little-endian, as
// WebAssembly's are.
func bytesOf[T int32 | float32](s []T) []byte {
	if len(s) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&s[0])), 4*len(s))
}

// newTexture makes the texture t, transparent, in a free slot.
//
//go:noinline
func (d *webDevice) newTexture(t webTexture) webTexture {
	if n := len(d.slots); n > 0 {
		t.slot, d.slots = d.slots[n-1], d.slots[:n-1]
	} else {
		t.slot = d.next
		d.next++
	}
	d.cmd(opTexture, t.slot, t.w, t.h, 0, t.format)
	return t
}

// destroy destroys a texture, if there is one.
//
//go:noinline
func (d *webDevice) destroy(t *webTexture) {
	if t.slot == 0 {
		return
	}
	for k, g := range d.groups {
		if k[0] == t.slot || k[1] == t.slot || k[2] == t.slot {
			delete(d.groups, k)
			d.groupSlots = append(d.groupSlots, g)
		}
	}
	d.cmd(opDestroy, t.slot)
	d.slots = append(d.slots, t.slot)
	*t = webTexture{}
}

func (d *webDevice) growRamps(rows int) {
	if rows <= d.rampRows {
		return
	}
	n := max(d.rampRows, 8)
	for n < rows {
		n *= 2
	}
	n = min(n, d.max)
	if d.rampRows > 0 {
		d.cmd(opDestroy, slotRamps)
	}
	d.cmd(opTexture, slotRamps, RampWidth, int32(n), 0, int32(FormatRGBA8))
	d.rampRows, d.uploaded = n, d.uploaded[:0]
}

// sizeAtlas makes atlas i what a frame needs, keeping the pages it had
// (vulkan.go).
func (d *webDevice) sizeAtlas(i int, want AtlasInfo) {
	if want.Pages == 0 {
		want = AtlasInfo{PageSize: 1, Pages: 1}
	}
	have := d.atlases[i]
	if have == want {
		return
	}
	format, slot := int32(formatR8), int32(slotAtlas+i)
	if i == AtlasColor {
		format = int32(FormatRGBA8)
	}
	size := int32(want.PageSize)
	if keep := min(have.Pages, want.Pages); keep > 0 && have.PageSize == want.PageSize {
		tmp := d.next // not taken: the texture moves on
		d.cmd(opTexture, tmp, size, size, int32(want.Pages), format)
		d.cmd(opCopy, slot, 0, 0, tmp, 0, 0, size, size, int32(keep))
		d.cmd(opDestroy, slot)
		d.cmd(opMove, tmp, slot)
	} else {
		if have.Pages > 0 {
			d.cmd(opDestroy, slot)
		}
		d.cmd(opTexture, slot, size, size, int32(want.Pages), format)
	}
	d.atlases[i] = want
}

// syncTargets makes the offscreen targets those of a frame's list.
func (d *webDevice) syncTargets(list []TargetInfo) {
	d.gen++
	for _, info := range list {
		want := webTexture{w: int32(info.Width), h: int32(info.Height), format: int32(info.Format)}
		s := d.targets[info.ID]
		if s == nil {
			s = &webSurface{}
			d.targets[info.ID] = s
		}
		if s.slot == 0 || s.w != want.w || s.h != want.h || s.format != want.format {
			d.destroy(&s.webTexture)
			s.webTexture = d.newTexture(want)
		}
		s.gen = d.gen
	}
	for id, s := range d.targets {
		if s.gen != d.gen {
			d.destroy(&s.webTexture)
			delete(d.targets, id)
		}
	}
}

// addImage makes the texture of an image, or takes a spare one of its kind.
func (d *webDevice) addImage(up *ImageUpload) error {
	want := webTexture{w: int32(up.Width), h: int32(up.Height), format: int32(FormatRGBA8)}
	switch {
	case up.Width < 1 || up.Height < 1 || up.Width > d.max || up.Height > d.max || up.From != nil || up.YUV == nil && len(up.Pix) != 4*up.Width*up.Height:
		return fmt.Errorf("gpu: an image of %dx%d with %d bytes: the size must be between 1 and %d", up.Width, up.Height, len(up.Pix), d.max)
	case up.YUV != nil:
		if w, h, _, _ := YUVTexture(up.YUV); w != up.Width || h != up.Height || up.YUV.Check() != nil {
			return fmt.Errorf("gpu: the planes of a %dx%d picture in a texture of %dx%d", up.YUV.Width, up.YUV.Height, up.Width, up.Height)
		}
		want.format = formatR8
		if up.YUV.SampleBytes() == 2 {
			want.format = formatRG8
		}
	}
	var t webTexture
	for i, s := range d.spare {
		if s.w == want.w && s.h == want.h && s.format == want.format {
			t = s
			d.spare = append(d.spare[:i], d.spare[i+1:]...)
			break
		}
	}
	if t.slot == 0 {
		t = d.newTexture(want)
		d.made++
	}
	d.images[up.ID] = t
	// The pixels go to the texture now, past the pending block, which
	// would hold a second copy of them. The draws before them are done
	// first: the texture may be one they read.
	if err := d.flush(); err != nil {
		return err
	}
	if up.YUV == nil {
		return d.writeRows(t.slot, up.Pix, 0, 0, up.Width, up.Height, 4*up.Width, 4*up.Width)
	}
	p := up.YUV
	_, _, crX, crY := YUVTexture(p)
	at := [3]image.Point{{}, {Y: p.Height}, {X: crX, Y: crY}}
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		if err := d.writeRows(t.slot, p.Planes[i], at[i].X, at[i].Y, w, h, p.Stride[i], w*p.SampleBytes()); err != nil {
			return err
		}
	}
	return nil
}

// writeRows writes rows of pixels, stride bytes apart, into a texture.
func (d *webDevice) writeRows(slot int32, pix []byte, x, y, w, h, stride, row int) error {
	return d.try(func() {
		rows := max(1, directUpload/stride)
		for at := 0; at < h; at += rows {
			n := min(rows, h-at)
			part := pix[at*stride : (at+n-1)*stride+row]
			d.grow(len(part))
			js.CopyBytesToJS(d.staging, part)
			d.obj.Call("write", slot, d.staging, x, y+at, w, n, stride)
		}
	})
}

func (d *webDevice) releaseResources() {
	for id, t := range d.images {
		d.destroy(&t)
		delete(d.images, id)
	}
	for id, s := range d.targets {
		d.destroy(&s.webTexture)
		delete(d.targets, id)
	}
	d.resID, d.resSerial = 0, 0
}

// Trim: see Device.
func (d *webDevice) Trim() {
	if d.usable() != nil {
		return
	}
	d.releaseResources()
	for i := range d.atlases {
		d.sizeAtlas(i, AtlasInfo{})
	}
	d.dropTransient()
}

// dropTransient releases what only saves an allocation.
func (d *webDevice) dropTransient() {
	d.destroy(&d.scratch)
	_ = d.flush() // the next call says what is wrong
	if d.err != nil {
		return
	}
	d.obj.Call("rest")
	d.staging, d.room = js.Undefined(), 0
	if cap(d.buf) > 1<<20 {
		d.buf = nil
	}
}

// Rest: see Device.
func (d *webDevice) Rest(f *Frame) error {
	if err := d.usable(); err != nil {
		return err
	}
	if f == nil || len(f.Passes) > 0 || f.Res.ID != d.resID || f.Res.Base != d.resSerial {
		d.Trim()
		return ErrResourcesLost
	}
	for i := range f.Atlases {
		d.sizeAtlas(i, f.Atlases[i])
	}
	d.syncTargets(f.Targets)
	d.release(f.Releases)
	d.dropSpare()
	d.resSerial = f.Res.Next
	d.dropTransient()
	return d.err
}

func (d *webDevice) release(ids []uint64) {
	for _, id := range ids {
		if t, ok := d.images[id]; ok {
			d.spare = append(d.spare, t)
			delete(d.images, id)
		}
	}
}

func (d *webDevice) dropSpare() {
	for i := range d.spare {
		d.destroy(&d.spare[i])
	}
	d.spare = d.spare[:0]
}

// webTarget is a Target.
type webTarget struct {
	d    *webDevice // nil once closed
	own  *webDevice
	surf webTexture
}

// NewTarget: see Device.
func (d *webDevice) NewTarget(width, height int) (Target, error) {
	if err := d.usable(); err != nil {
		return nil, err
	}
	if width < 1 || height < 1 || width > d.max || height > d.max {
		return nil, fmt.Errorf("gpu: a target of %dx%d: the size must be between 1 and %d", width, height, d.max)
	}
	return &webTarget{d: d, own: d, surf: d.newTexture(webTexture{w: int32(width), h: int32(height)})}, nil
}

func (t *webTarget) Size() image.Point { return image.Pt(int(t.surf.w), int(t.surf.h)) }
func (t *webTarget) Device() Device    { return t.own }

// Close: see Target.
func (t *webTarget) Close() {
	if t.d != nil && t.d.usable() == nil {
		size := t.surf
		t.d.destroy(&t.surf)
		t.surf = webTexture{w: size.w, h: size.h}
	}
	t.d = nil
}

func (t *webTarget) usable() error {
	if t.d == nil || t.d.closed {
		return errors.New("gpu: the target is closed")
	}
	return t.d.err
}

// surfaceOf returns the surface of a target of a frame drawn into t.
func (t *webTarget) surfaceOf(id int) (webTexture, bool) {
	if id == 0 {
		return t.surf, true
	}
	s := t.d.targets[id]
	if s == nil {
		return webTexture{}, false
	}
	return s.webTexture, true
}

// Draw: see Target. The commands of the frame stay pending.
func (t *webTarget) Draw(f *Frame) error {
	if err := t.usable(); err != nil {
		return err
	}
	d := t.d
	if f.Size != t.Size() {
		return fmt.Errorf("gpu: a frame encoded for %v drawn into a target of %v", f.Size, t.Size())
	}
	if f.Res.ID != d.resID || f.Res.Base != d.resSerial {
		if f.Res.Base != 0 {
			return ErrResourcesLost
		}
		d.releaseResources()
	}
	if err := d.flush(); err != nil {
		return err
	}
	if err := t.draw(f); err != nil {
		// What was encoded is dropped, and with it what the slots hold.
		if d.err == nil {
			return d.lose(err.Error())
		}
		return err
	}
	d.resID, d.resSerial = f.Res.ID, f.Res.Next
	return nil
}

func (t *webTarget) draw(f *Frame) error {
	d := t.d
	if len(f.Imports) > 0 {
		return errors.New("gpu: a browser imports no memory")
	}
	for i := range f.Atlases {
		if f.Atlases[i].PageSize > d.max {
			return fmt.Errorf("gpu: atlas pages of %d pixels: the device's textures are at most %d", f.Atlases[i].PageSize, d.max)
		}
		d.sizeAtlas(i, f.Atlases[i])
	}
	d.syncTargets(f.Targets)
	d.release(f.Releases)
	for i := range f.Images {
		if _, ok := d.images[f.Images[i].ID]; ok {
			continue // an image never changes
		}
		if err := d.addImage(&f.Images[i]); err != nil {
			return err
		}
	}
	d.dropSpare()

	// What the shaders read. A clear of a part of the destination is an
	// instance more: WebGPU only clears a whole target.
	at := d.data(f.Instances)
	clears := int32(len(f.Instances) / InstanceSize)
	for i := range f.Passes {
		if p := &f.Passes[i]; t.partial(p) {
			var in instance
			r := p.Clear.Rect
			in.floats(SlotBounds, float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y))
			in[SlotHead] = [4]uint32{FlagFull, 0, packRGBA8(p.Clear.Color), 0}
			d.buf = in.appendTo(d.buf)
		}
	}
	if n := int32(len(d.buf)) - at; n > 0 {
		d.cmd(opBuffer, bufInstances, at, n)
	}
	d.upload(bufSegments, bytesOf(f.RampSegments))
	d.upload(bufTaps, bytesOf(f.Taps))
	d.upload(bufEdges, bytesOf(f.Edges))
	if n := len(f.Passes); n > 0 {
		at := len(d.buf)
		d.buf = append(d.buf, make([]byte, (n-1)*d.align+uniformBytes)...)
		for i := range f.Passes {
			p := &f.Passes[i]
			s, ok := t.surfaceOf(p.Target)
			if !ok {
				return fmt.Errorf("gpu: a pass draws into the target %d, which the frame does not list", p.Target)
			}
			copy(d.buf[at+i*d.align:], bytesOf([]float32{2 / float32(s.w), 2 / float32(s.h), float32(p.Origin.X), float32(p.Origin.Y)}))
		}
		d.cmd(opBuffer, bufUniforms, int32(at), int32(len(d.buf)-at))
	}
	if rows := len(f.Ramps) / (4 * RampWidth); rows > 0 && !bytes.Equal(f.Ramps, d.uploaded) {
		if rows > d.max {
			return fmt.Errorf("gpu: a frame with %d gradient ramp rows: the device's textures are at most %d high", rows, d.max)
		}
		d.growRamps(rows)
		d.cmd(opWrite, slotRamps, 0, 0, 0, RampWidth, int32(rows), d.data(f.Ramps), 4*RampWidth)
		d.uploaded = append(d.uploaded[:0], f.Ramps...)
	}

	// The pictures new in the atlases, all at once: nothing the frame draws
	// before them is where they go, unless an atlas was emptied between.
	end := d.copies.plan(f, len(d.buf)) // data leaves len(d.buf) a multiple of 4
	d.buf = append(d.buf, make([]byte, end-len(d.buf))...)
	d.copies.stage(d.buf, f)
	if !f.Flushed {
		for i := range f.Passes {
			d.uploads(i)
		}
	}
	for i := range f.Passes {
		p := &f.Passes[i]
		if f.Flushed {
			d.uploads(i)
		}
		if t.partial(p) {
			clears++
		}
		if err := t.pass(f, i, clears-1); err != nil {
			return err
		}
	}
	return nil
}

// partial reports whether a pass clears a part of its target only. The
// pixels of an offscreen one outside what a pass clears are no one's,
// unless the clear says otherwise.
func (t *webTarget) partial(p *Pass) bool {
	if p.Clear == nil || p.Target != 0 && !p.Clear.Part {
		return false
	}
	s, ok := t.surfaceOf(p.Target)
	return ok && !image.Rect(0, 0, int(s.w), int(s.h)).In(p.Clear.Rect.Sub(p.Origin))
}

// uploads writes the pictures of pass i, gathered (uploads.go).
func (d *webDevice) uploads(i int) {
	for _, r := range d.copies.pass(i) {
		w, h := int32(r.rect.Dx()), int32(r.rect.Dy())
		d.cmd(opWrite, int32(slotAtlas+r.atlas), int32(r.page), int32(r.rect.Min.X), int32(r.rect.Min.Y), w, h, int32(r.off), w*int32(bytesPerPixel(r.atlas)))
	}
}

// pipelines are the pipelines of webgpu.js by Pipeline.
var webPipelines = [...]int32{PipelineQuad: 0, PipelineBlend: 1, PipelineFilter: 2, PipelinePlain: 3, PipelineOpaque: 4, PipelineImage: 0, PipelineShadow: 0, PipelineShadowTurned: 0}

// pass writes the commands of pass i; clear is the instance that clears a
// part of the target, when the pass has one.
func (t *webTarget) pass(f *Frame, i int, clear int32) error {
	d, p := t.d, &f.Passes[i]
	s, _ := t.surfaceOf(p.Target)
	whole := image.Rect(0, 0, int(s.w), int(s.h))
	op, color, partial := int32(0), int32(0), t.partial(p)
	if p.Clear != nil && !partial {
		op, color = 1, int32(packRGBA8(p.Clear.Color))
	}
	if op == 0 && !partial && len(p.Batches) == 0 {
		return nil // uploads only
	}
	d.cmd(opPass, s.slot, int32(i), op, color)
	pipeline, group := int32(-1), int32(-1)
	scissor := whole // what a pass starts with
	set := func(pipe int32, slots [3]int32, sc image.Rectangle) {
		if pipe != pipeline {
			pipeline = pipe
			d.cmd(opPipeline, pipe)
		}
		if g := d.group(slots); g != group {
			group = g
			d.cmd(opGroup, g)
		}
		if sc != scissor {
			scissor = sc
			d.cmd(opScissor, int32(sc.Min.X), int32(sc.Min.Y), int32(sc.Dx()), int32(sc.Dy()))
		}
	}
	if partial {
		if sc := p.Clear.Rect.Sub(p.Origin).Intersect(whole); !sc.Empty() {
			set(webPipelines[PipelineOpaque], [3]int32{}, sc)
			d.cmd(opDraw, clear, 1)
		}
	}
	for bi := range p.Batches {
		b := &p.Batches[bi]
		sc := b.Scissor.Sub(p.Origin).Intersect(whole)
		if sc.Empty() || b.Count == 0 {
			continue
		}
		pipe := webPipelines[b.Pipeline]
		if TargetFormat(s.format) == FormatRGBA16F {
			if b.Pipeline != PipelineFilter {
				return fmt.Errorf("gpu: a batch of the pipeline %d in a target of the format %d", b.Pipeline, s.format)
			}
			pipe = pipelineF16
		}
		var slots [3]int32
		if b.Image != 0 {
			im, ok := d.images[b.Image]
			if !ok {
				return fmt.Errorf("gpu: a batch reads the image %d, which the device does not hold", b.Image)
			}
			slots[0] = im.slot
		}
		for k, src := range b.Sources {
			if src == 0 {
				continue
			}
			from, ok := t.surfaceOf(max(int(src), 0)) // SourceDest is -1
			if !ok || from.slot == s.slot {
				return fmt.Errorf("gpu: a pass into the target %d reads the target %d", p.Target, src)
			}
			slots[k] = from.slot
		}
		set(pipe, slots, sc)
		d.cmd(opDraw, int32(b.First), int32(b.Count))
	}
	return nil
}

// group returns the bind group of three textures.
func (d *webDevice) group(slots [3]int32) int32 {
	g, ok := d.groups[slots]
	if !ok {
		if n := len(d.groupSlots); n > 0 {
			g, d.groupSlots = d.groupSlots[n-1], d.groupSlots[:n-1]
		} else {
			g = d.groupNext
			d.groupNext++
		}
		d.groups[slots] = g
		d.cmd(opNewGroup, g, slots[0], slots[1], slots[2])
	}
	return g
}

// ReadPixels: see Target. The browser gives the pixels at once only through
// a canvas, which costs more than the frame: it is for tests, and for what
// reads a window's pixels once in a while.
func (t *webTarget) ReadPixels(dst *image.RGBA, rects ...image.Rectangle) error {
	if err := t.usable(); err != nil {
		return err
	}
	d := t.d
	if err := d.flush(); err != nil {
		return err
	}
	whole := image.Rectangle{Max: t.Size()}.Intersect(dst.Rect)
	return d.try(func() {
		for _, r := range rects {
			if r = r.Intersect(whole); r.Empty() {
				continue
			}
			got := d.obj.Call("read", t.surf.slot, r.Min.X, r.Min.Y, r.Dx(), r.Dy())
			color, alpha := make([]byte, 4*r.Dx()*r.Dy()), make([]byte, 4*r.Dx()*r.Dy())
			js.CopyBytesToGo(color, got.Index(0))
			js.CopyBytesToGo(alpha, got.Index(1))
			for i := 3; i < len(color); i += 4 {
				color[i] = alpha[i-1]
			}
			row := 4 * r.Dx()
			for y := range r.Dy() {
				copy(dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+y):][:row], color[y*row:])
			}
		}
	})
}

// Shift: see Target.
func (t *webTarget) Shift(r image.Rectangle, dx, dy int) error {
	if err := t.usable(); err != nil {
		return err
	}
	d := t.d
	whole := image.Rectangle{Max: t.Size()}
	delta := image.Pt(dx, dy)
	r = r.Intersect(whole).Intersect(whole.Add(delta))
	if r.Empty() || delta == (image.Point{}) {
		return nil
	}
	w, h := int32(r.Dx()), int32(r.Dy())
	if d.scratch.w < w || d.scratch.h < h {
		size := webTexture{w: max(w, d.scratch.w), h: max(h, d.scratch.h)}
		d.destroy(&d.scratch)
		d.scratch = d.newTexture(size)
	}
	from := r.Sub(delta)
	d.cmd(opCopy, t.surf.slot, int32(from.Min.X), int32(from.Min.Y), d.scratch.slot, 0, 0, w, h, 1)
	d.cmd(opCopy, d.scratch.slot, 0, 0, t.surf.slot, int32(r.Min.X), int32(r.Min.Y), w, h, 1)
	return nil
}

// Canvas presents targets on a canvas of the page.
type Canvas struct {
	d *webDevice
	n int32
}

// NewCanvas makes a canvas without a context one that dev presents on.
func NewCanvas(dev Device, canvas js.Value) (c *Canvas, err error) {
	d := dev.(*webDevice)
	if err := d.usable(); err != nil {
		return nil, err
	}
	defer caught(&err)
	return &Canvas{d: d, n: int32(d.obj.Call("surface", canvas).Int())}, nil
}

// Present shows t on the canvas, which takes its size: everything drawn
// into t so far, at the browser's next frame.
func (c *Canvas) Present(t Target) error {
	w := t.(*webTarget)
	if err := w.usable(); err != nil {
		return err
	}
	c.d.cmd(opPresent, c.n, w.surf.slot)
	return c.d.flush()
}

// Close ends the canvas's use. It keeps what it shows until it leaves the
// page.
func (c *Canvas) Close() {
	if c.d != nil && c.d.usable() == nil {
		c.d.obj.Call("drop", c.n)
	}
	c.d = nil
}
