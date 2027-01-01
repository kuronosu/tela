//go:build !telacpu

package gpu

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/metal"
)

// The Metal device of a phone (ADR-395). It executes the frames the other
// devices do, with the shaders of shaders/*.metal, which are the Vulkan
// device's translated (shaders/metal.sh) and are compiled when it opens.
//
// Like the browser's, it does not wait for the GPU. What Draw and Shift
// encode is pending, in one command buffer, until something needs it done:
// a present (metal_layer_ios.go) or ReadPixels. The data of a frame crosses in
// memory that both share (staging), used again once the submission that read
// it is done; everything else is ordered by the command buffer, copies into
// the atlases and the images included, so a texture may change while the GPU
// still draws the frame before with it.
//
// Metal reports what went wrong when a command buffer ends. A goroutine waits
// for each in turn; an error loses the device, since nothing is known of what
// it drew since, and Config.Lost says so to a program at rest.
//
// A program in the background may give the GPU nothing: iOS fails the
// command buffer, or ends the program. The layer tells the device
// (Layer.Suspend), which then keeps what is encoded.

var (
	//go:embed shaders/quad.vert.metal
	quadVertexMSL string
	//go:embed shaders/quad.frag.metal
	quadMSL string
	//go:embed shaders/plain.frag.metal
	plainMSL string
	//go:embed shaders/filter.frag.metal
	filterMSL string
	//go:embed shaders/blit.metal
	blitMSL string
)

// The functions of the shaders.
const (
	mslVertex = iota
	mslQuad
	mslPlain
	mslFilter
	mslBlitVertex
	mslBlit
	mslFunctions
)

var metalSources = [mslFunctions]struct{ name, function, source string }{
	mslVertex:     {"quad.vert", "main0", quadVertexMSL},
	mslQuad:       {"quad.frag", "main0", quadMSL},
	mslPlain:      {"plain.frag", "main0", plainMSL},
	mslFilter:     {"filter.frag", "main0", filterMSL},
	mslBlitVertex: {"blit", "blitVertex", blitMSL},
	mslBlit:       {"blit", "blitFragment", blitMSL},
}

// The pipelines after those of Pipeline.
const (
	metalFilterF16 = PipelineShadowTurned + 1 + iota // the filter into FormatRGBA16F
	metalShow                                        // a target into a drawable
	metalPipelines
)

var metalPipelineOf = [metalPipelines]struct {
	vertex, fragment int
	format           metal.PixelFormat
	over             bool // source-over, else the output replaces the pixel
}{
	PipelineQuad:   {mslVertex, mslQuad, metal.RGBA8Unorm, true},
	PipelineBlend:  {mslVertex, mslQuad, metal.RGBA8Unorm, false},
	PipelineFilter: {mslVertex, mslFilter, metal.RGBA8Unorm, false},
	PipelinePlain:  {mslVertex, mslPlain, metal.RGBA8Unorm, true},
	PipelineOpaque: {mslVertex, mslPlain, metal.RGBA8Unorm, false},
	metalFilterF16: {mslVertex, mslFilter, metal.RGBA16Float, false},
	metalShow:      {mslBlitVertex, mslBlit, metal.BGRA8Unorm, false},
}

// metalSame are the pipelines that draw with that of another: the quad's
// shader is not compiled again for the kinds that Vulkan has apart.
var metalSame = map[Pipeline]Pipeline{PipelineImage: PipelineQuad, PipelineShadow: PipelineQuad, PipelineShadowTurned: PipelineQuad}

const (
	// metalFlight is the number of submissions the GPU may be behind.
	metalFlight = 3
	// metalPatience is how long the UI thread waits for one before the
	// device counts as lost.
	metalPatience = 2 * time.Second
	// metalSuspend is how long the program goes on in the background for the
	// GPU to finish.
	metalSuspend = 500 * time.Millisecond
)

// metalDevice is a Device over an MTLDevice.
type metalDevice struct {
	dev, queue metal.ID
	name       string
	pipes      [metalPipelines]metal.ID
	none       metalTexture // one pixel, for what a batch does not read

	// cmd is the pending command buffer, and blit or enc its open encoder; 0
	// for none. to is what enc draws into, and set what it was told.
	cmd, blit, enc metal.ID
	to             metalTexture
	set            metalState
	// data is where the buffers of the frame being drawn are, by the index
	// the shaders read them at, and frame its number.
	data  [mslTarget]struct{ buf, at int }
	frame uint64

	staging staging
	// flight are the submissions not known to be done, oldest first, and
	// watch those that the goroutine waits for.
	flight    []*metalSubmission
	watch     chan *metalSubmission
	suspended bool
	took      atomic.Int64 // the GPU's time of the last submission done

	ramps    metalTexture
	uploaded []byte // the ramps the texture holds
	atlases  [NumAtlases]metalAtlas
	images   map[uint64]metalTexture
	spare    []metalTexture // released by the frame being drawn
	targets  map[int]*metalSurface
	scratch  metalTexture // of the shifts
	live     map[*metalTarget]struct{}
	gen      int
	made     int // counts the textures of images, for tests

	resID, resSerial uint64
	lost             func(error)
	failure          atomic.Pointer[error] // why nothing more is drawn
	closed           atomic.Bool
}

// metalTexture is a texture, 0 for none, and what it was made as.
type metalTexture struct {
	id     metal.ID
	w, h   int
	format metal.PixelFormat
}

func (t metalTexture) bounds() image.Rectangle { return image.Rect(0, 0, t.w, t.h) }

type metalAtlas struct {
	metalTexture
	AtlasInfo
}

// metalSurface is an offscreen target.
type metalSurface struct {
	metalTexture
	gen int
}

// metalState is what a render encoder was told. The structs it is told by
// address are here so that telling allocates nothing.
type metalState struct {
	pipeline metal.ID
	textures [3]metal.ID
	frame    uint64
	target   [4]float32
	scissor  image.Rectangle
	rect     metal.ScissorRect
}

type metalSubmission struct {
	cmd  metal.ID
	bufs []stagingBuffer
	done chan struct{}
}

// Open opens the phone's GPU.
func Open(cfg Config) (Device, error) { return Start(cfg).Wait(cfg.Lost) }

// Opening is a device that is being opened.
type Opening struct {
	d    *metalDevice
	done chan struct{}
	err  error
}

// Start opens the device on another goroutine: its shaders take a while to
// compile, the first time a program runs.
func Start(Config) *Opening {
	o := &Opening{done: make(chan struct{}), d: &metalDevice{
		images: map[uint64]metalTexture{}, targets: map[int]*metalSurface{}, live: map[*metalTarget]struct{}{},
		watch: make(chan *metalSubmission, 2*metalFlight),
	}}
	go func() {
		defer close(o.done)
		metal.Autoreleased(func() { o.err = o.d.open() })
	}()
	return o
}

// Ready reports that Wait does not wait.
func (o *Opening) Ready() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}

// Wait returns the device. lost is Config.Lost.
func (o *Opening) Wait(lost func(error)) (Device, error) {
	<-o.done
	if o.err != nil {
		o.d.Close()
		return nil, o.err
	}
	o.d.lost = lost
	return o.d, nil
}

func (d *metalDevice) open() (err error) {
	go d.watchFlight()
	if d.dev, err = metal.NewDevice(); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	d.name = metal.Name(d.dev)
	if !metal.Supports(d.dev, metal.FamilyApple3) {
		return fmt.Errorf("%w: the %s is older than Tela draws with", ErrUnavailable, d.name)
	}
	if d.queue = metal.NewQueue(d.dev); d.queue == 0 {
		return fmt.Errorf("%w: the %s gives no command queue", ErrUnavailable, d.name)
	}
	d.staging.make = func(n int) (uintptr, []byte) {
		b, mem := metal.NewBuffer(d.dev, n)
		return uintptr(b), mem
	}
	d.staging.free = func(b uintptr) { metal.ID(b).Release() }
	if err := d.compile(); err != nil {
		return err
	}
	if d.none, err = d.newTexture(metal.RGBA8Unorm, 1, 1, 0); err != nil {
		return err
	}
	if err := d.growRamps(1); err != nil {
		return err
	}
	for i := range d.atlases {
		if err := d.sizeAtlas(i, AtlasInfo{}); err != nil {
			return err
		}
	}
	d.end()
	return nil
}

// compile makes the pipelines, side by side.
func (d *metalDevice) compile() error {
	var functions [mslFunctions]metal.ID
	defer func() {
		for _, f := range functions {
			f.Release()
		}
	}()
	err := beside(mslFunctions, func(i int) error {
		s := metalSources[i]
		lib, err := metal.NewLibrary(d.dev, s.source)
		if err != nil {
			return fmt.Errorf("gpu: Metal does not compile %s: %w", s.name, err)
		}
		defer lib.Release()
		if functions[i] = metal.NewFunction(lib, s.function); functions[i] == 0 {
			return fmt.Errorf("gpu: Metal finds no function %s in %s", s.function, s.name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = beside(len(d.pipes), func(i int) (err error) {
		if _, ok := metalSame[Pipeline(i)]; ok {
			return nil
		}
		p := metalPipelineOf[i]
		if d.pipes[i], err = metal.NewPipeline(d.dev, functions[p.vertex], functions[p.fragment], p.format, p.over); err != nil {
			return fmt.Errorf("gpu: Metal makes no pipeline of %s and %s: %w", metalSources[p.vertex].name, metalSources[p.fragment].name, err)
		}
		return nil
	})
	for p, as := range metalSame {
		d.pipes[p] = d.pipes[as].Retain()
	}
	return err
}

// beside runs f(0) to f(n-1), each on a goroutine, and returns the first of
// their errors.
func beside(n int, f func(i int) error) error {
	errs := make(chan error, n)
	for i := range n {
		go metal.Autoreleased(func() { errs <- f(i) })
	}
	var first error
	for range n {
		if err := <-errs; first == nil {
			first = err
		}
	}
	return first
}

func (d *metalDevice) Name() string       { return d.name }
func (d *metalDevice) MaxTargetSize() int { return metal.MaxTextureSize }

// DeviceID implements Identified.
func (d *metalDevice) DeviceID() DeviceID { return DeviceID{Name: d.name} }

var _ Identified = (*metalDevice)(nil) // Texture.Device asks for it

func (d *metalDevice) usable() error {
	if d.closed.Load() {
		return errors.New("gpu: the device is closed")
	}
	if err := d.failure.Load(); err != nil {
		return *err
	}
	return nil
}

// lose ends the device after an error.
func (d *metalDevice) lose(err error) error {
	err = fmt.Errorf("%w: %w", ErrDeviceLost, err)
	if d.failure.CompareAndSwap(nil, &err) {
		return err
	}
	return *d.failure.Load()
}

// Close destroys the device, with everything it has. Metal keeps what the
// GPU still reads.
func (d *metalDevice) Close() {
	if d.closed.Swap(true) {
		return
	}
	d.end()
	d.cmd.Release()
	close(d.watch)
	d.releaseResources()
	d.dropSpare()
	for t := range d.live {
		t.surf.id.Release()
		t.surf.id = 0
	}
	d.live = nil
	for i := range d.atlases {
		d.atlases[i].id.Release()
	}
	for _, t := range []metalTexture{d.none, d.ramps, d.scratch} {
		t.id.Release()
	}
	for _, s := range d.flight {
		d.staging.give(s.bufs)
	}
	d.staging.give(d.staging.take())
	d.staging.drop()
	for _, p := range d.pipes {
		p.Release()
	}
	d.queue.Release()
	d.dev.Release()
	d.cmd, d.flight, d.pipes, d.queue, d.dev = 0, nil, [metalPipelines]metal.ID{}, 0, 0
}

// watchFlight waits for the submissions, in their order.
func (d *metalDevice) watchFlight() {
	for s := range d.watch {
		var took time.Duration
		var err error
		metal.Autoreleased(func() {
			took, err = metal.WaitCompleted(s.cmd)
			s.cmd.Release()
		})
		d.took.Store(int64(took))
		if err != nil && d.failure.Load() == nil {
			err = d.lose(err)
			if d.lost != nil && !d.closed.Load() {
				d.lost(err)
			}
		}
		close(s.done)
	}
}

// commands returns the pending command buffer.
func (d *metalDevice) commands() metal.ID {
	if d.cmd == 0 {
		d.cmd = metal.CommandBuffer(d.queue)
	}
	return d.cmd
}

// end ends the open encoder.
func (d *metalDevice) end() {
	for _, e := range []*metal.ID{&d.blit, &d.enc} {
		if *e != 0 {
			metal.EndEncoding(*e)
			e.Release()
			*e = 0
		}
	}
	d.to = metalTexture{}
}

// copies returns an encoder of copies, which come after what is encoded.
func (d *metalDevice) copies() metal.ID {
	if d.blit == 0 {
		d.end()
		d.blit = metal.BlitEncoder(d.commands()).Retain()
	}
	return d.blit
}

// into makes enc one that draws into t, going on with the open one when it can:
// each loads the whole texture into the memory of the tiles, and stores it.
func (d *metalDevice) into(t metalTexture, load metal.LoadAction, color [4]float64) {
	if d.enc != 0 && d.to.id == t.id && load == metal.Load {
		return
	}
	d.end()
	d.enc = metal.RenderEncoder(d.commands(), t.id, 0, load, color).Retain()
	d.to = t
	d.set = metalState{scissor: t.bounds()}
}

// submit gives the GPU what is pending, unless the program is in the
// background.
func (d *metalDevice) submit() error {
	d.end()
	if d.cmd == 0 || d.suspended {
		return d.usable()
	}
	if err := d.reap(metalFlight - 1); err != nil {
		return err
	}
	s := &metalSubmission{cmd: d.cmd, bufs: d.staging.take(), done: make(chan struct{})}
	d.cmd = 0
	metal.Commit(s.cmd)
	d.flight = append(d.flight, s)
	d.watch <- s // which has room for them all
	return nil
}

// reap takes back the memory of the submissions that are done, after waiting
// for all but the last left.
func (d *metalDevice) reap(left int) error {
	n := 0
	for ; n < len(d.flight); n++ {
		if s := d.flight[n]; len(d.flight)-n > left {
			if !s.wait(metalPatience) {
				return d.lose(fmt.Errorf("the GPU did not finish a submission in %v", metalPatience))
			}
		} else if !s.wait(0) {
			break
		}
		d.staging.give(d.flight[n].bufs)
	}
	d.flight = append(d.flight[:0], d.flight[n:]...)
	return d.usable()
}

// wait reports whether the submission ends within a time.
func (s *metalSubmission) wait(most time.Duration) bool {
	if most > 0 {
		t := time.NewTimer(most)
		defer t.Stop()
		select {
		case <-s.done:
			return true
		case <-t.C:
		}
	}
	// A program that was stopped meanwhile finds both.
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// suspend finishes what is pending and keeps what follows, or goes on.
func (d *metalDevice) suspend(on bool) {
	if d.usable() != nil || d.suspended == on {
		return
	}
	if on && d.submit() == nil && len(d.flight) > 0 {
		d.flight[len(d.flight)-1].wait(metalSuspend)
	}
	d.suspended = on
}

// newTexture makes a texture. Its pixels are unknown.
func (d *metalDevice) newTexture(format metal.PixelFormat, w, h, layers int) (metalTexture, error) {
	id := metal.NewTexture(d.dev, format, w, h, layers)
	if id == 0 {
		return metalTexture{}, fmt.Errorf("gpu: Metal makes no texture of %dx%d", w, h)
	}
	return metalTexture{id: id, w: w, h: h, format: format}, nil
}

func (t *metalTexture) release() {
	t.id.Release()
	*t = metalTexture{}
}

var errStaging = errors.New("gpu: Metal has no memory for a frame's data")

// upload copies rows of pixels, stride bytes apart, into a layer of a
// texture.
func (d *metalDevice) upload(t metalTexture, layer int, pix []byte, x, y, w, h, stride, row int) error {
	if w < 1 || h < 1 {
		return nil
	}
	buf, at, mem, ok := d.staging.block(row * h)
	if !ok {
		return errStaging
	}
	if stride == row {
		copy(mem, pix)
	} else {
		for i := range h {
			copy(mem[i*row:(i+1)*row], pix[i*stride:])
		}
	}
	metal.CopyFromBuffer(d.copies(), metal.ID(buf), at, row, t.id, layer, metal.Origin{X: uint(x), Y: uint(y)}, metal.Size{Width: uint(w), Height: uint(h)})
	return nil
}

// copyTexture copies the first pixels of a layer, or those from a point on to
// another.
func (d *metalDevice) copyTexture(from, to metalTexture, src, dst, size image.Point, layer int) {
	metal.CopyTexture(d.copies(), from.id, metal.Origin{X: uint(src.X), Y: uint(src.Y)}, metal.Size{Width: uint(size.X), Height: uint(size.Y)},
		to.id, metal.Origin{X: uint(dst.X), Y: uint(dst.Y)}, layer)
}

func (d *metalDevice) growRamps(rows int) error {
	if rows <= d.ramps.h {
		return nil
	}
	n := max(d.ramps.h, 8)
	for n < rows {
		n *= 2
	}
	t, err := d.newTexture(metal.RGBA8Unorm, RampWidth, min(n, metal.MaxTextureSize), 0)
	if err != nil {
		return err
	}
	d.ramps.release()
	d.ramps, d.uploaded = t, d.uploaded[:0]
	return nil
}

// sizeAtlas makes atlas i what a frame needs, keeping the pages it had
// (vulkan.go).
func (d *metalDevice) sizeAtlas(i int, want AtlasInfo) error {
	if want.Pages == 0 {
		want = AtlasInfo{PageSize: 1, Pages: 1}
	}
	have := &d.atlases[i]
	if have.AtlasInfo == want {
		return nil
	}
	format := metal.R8Unorm
	if i == AtlasColor {
		format = metal.RGBA8Unorm
	}
	t, err := d.newTexture(format, want.PageSize, want.PageSize, want.Pages)
	if err != nil {
		return err
	}
	keep := 0
	if have.PageSize == want.PageSize {
		keep = min(have.Pages, want.Pages)
	}
	for page := range keep {
		d.copyTexture(have.metalTexture, t, image.Point{}, image.Point{}, image.Pt(t.w, t.h), page)
	}
	d.end()
	for page := keep; page < want.Pages; page++ {
		metal.EndEncoding(metal.RenderEncoder(d.commands(), t.id, page, metal.LoadClear, [4]float64{}))
	}
	have.release()
	*have = metalAtlas{t, want}
	return nil
}

// syncTargets makes the offscreen targets those of a frame's list.
func (d *metalDevice) syncTargets(list []TargetInfo) error {
	d.gen++
	for _, info := range list {
		format := metal.RGBA8Unorm
		if info.Format == FormatRGBA16F {
			format = metal.RGBA16Float
		}
		s := d.targets[info.ID]
		if s == nil {
			s = &metalSurface{}
			d.targets[info.ID] = s
		}
		if s.w != info.Width || s.h != info.Height || s.format != format {
			s.release()
			var err error
			if s.metalTexture, err = d.newTexture(format, info.Width, info.Height, 0); err != nil {
				return err
			}
		}
		s.gen = d.gen
	}
	for id, s := range d.targets {
		if s.gen != d.gen {
			s.release()
			delete(d.targets, id)
		}
	}
	return nil
}

// addImage makes the texture of an image, or takes a spare one of its kind.
func (d *metalDevice) addImage(up *ImageUpload) error {
	want := metalTexture{w: up.Width, h: up.Height, format: metal.RGBA8Unorm}
	switch {
	case up.Width < 1 || up.Height < 1 || up.Width > metal.MaxTextureSize || up.Height > metal.MaxTextureSize || up.From != nil || up.YUV == nil && len(up.Pix) != 4*up.Width*up.Height:
		return fmt.Errorf("gpu: an image of %dx%d with %d bytes: the size must be between 1 and %d", up.Width, up.Height, len(up.Pix), metal.MaxTextureSize)
	case up.YUV != nil:
		if w, h, _, _ := YUVTexture(up.YUV); w != up.Width || h != up.Height || up.YUV.Check() != nil {
			return fmt.Errorf("gpu: the planes of a %dx%d picture in a texture of %dx%d", up.YUV.Width, up.YUV.Height, up.Width, up.Height)
		}
		want.format = metal.R8Unorm
		if up.YUV.SampleBytes() == 2 {
			want.format = metal.RG8Unorm
		}
	}
	var t metalTexture
	for i, s := range d.spare {
		if s.w == want.w && s.h == want.h && s.format == want.format {
			t = s
			d.spare = append(d.spare[:i], d.spare[i+1:]...)
			break
		}
	}
	if t.id == 0 {
		var err error
		if t, err = d.newTexture(want.format, want.w, want.h, 0); err != nil {
			return err
		}
		d.made++
	}
	d.images[up.ID] = t
	if up.YUV == nil {
		return d.upload(t, 0, up.Pix, 0, 0, up.Width, up.Height, 4*up.Width, 4*up.Width)
	}
	p := up.YUV
	_, _, crX, crY := YUVTexture(p)
	at := [3]image.Point{{}, {Y: p.Height}, {X: crX, Y: crY}}
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		if err := d.upload(t, 0, p.Planes[i], at[i].X, at[i].Y, w, h, p.Stride[i], w*p.SampleBytes()); err != nil {
			return err
		}
	}
	return nil
}

func (d *metalDevice) releaseResources() {
	for id, t := range d.images {
		t.release()
		delete(d.images, id)
	}
	for id, s := range d.targets {
		s.release()
		delete(d.targets, id)
	}
	d.resID, d.resSerial = 0, 0
}

// Trim: see Device.
func (d *metalDevice) Trim() {
	if d.usable() != nil {
		return
	}
	d.releaseResources()
	metal.Autoreleased(func() {
		for i := range d.atlases {
			if err := d.sizeAtlas(i, AtlasInfo{}); err != nil {
				d.lose(err) // the next call says so
			}
		}
		d.dropTransient()
	})
}

// dropTransient releases what only saves an allocation.
func (d *metalDevice) dropTransient() {
	d.scratch.release()
	if d.submit() == nil && d.reap(metalFlight) == nil {
		d.staging.drop()
	}
}

// Rest: see Device.
func (d *metalDevice) Rest(f *Frame) error {
	if err := d.usable(); err != nil {
		return err
	}
	if f == nil || len(f.Passes) > 0 || f.Res.ID != d.resID || f.Res.Base != d.resSerial {
		d.Trim()
		return ErrResourcesLost
	}
	metal.Autoreleased(func() {
		err := d.syncTargets(f.Targets)
		for i := range f.Atlases {
			err = errors.Join(err, d.sizeAtlas(i, f.Atlases[i]))
		}
		if err != nil {
			d.lose(err)
			return
		}
		d.release(f.Releases)
		d.dropSpare()
		d.resSerial = f.Res.Next
		d.dropTransient()
	})
	return d.usable()
}

func (d *metalDevice) release(ids []uint64) {
	for _, id := range ids {
		if t, ok := d.images[id]; ok {
			d.spare = append(d.spare, t)
			delete(d.images, id)
		}
	}
}

func (d *metalDevice) dropSpare() {
	for i := range d.spare {
		d.spare[i].release()
	}
	d.spare = d.spare[:0]
}

// metalTarget is a Target.
type metalTarget struct {
	d      *metalDevice
	surf   metalTexture
	closed bool
}

// NewTarget: see Device.
func (d *metalDevice) NewTarget(width, height int) (Target, error) {
	if err := d.usable(); err != nil {
		return nil, err
	}
	if width < 1 || height < 1 || width > metal.MaxTextureSize || height > metal.MaxTextureSize {
		return nil, fmt.Errorf("gpu: a target of %dx%d: the size must be between 1 and %d", width, height, metal.MaxTextureSize)
	}
	t := &metalTarget{d: d}
	var err error
	metal.Autoreleased(func() {
		if t.surf, err = d.newTexture(metal.RGBA8Unorm, width, height, 0); err == nil {
			d.into(t.surf, metal.LoadClear, [4]float64{})
		}
	})
	if err != nil {
		return nil, err
	}
	d.live[t] = struct{}{}
	return t, nil
}

func (t *metalTarget) Size() image.Point { return image.Pt(t.surf.w, t.surf.h) }
func (t *metalTarget) Device() Device    { return t.d }

// Close: see Target.
func (t *metalTarget) Close() {
	t.closed = true
	delete(t.d.live, t)
	t.surf.id.Release()
	t.surf.id = 0
}

func (t *metalTarget) usable() error {
	if t.closed || t.d.closed.Load() {
		return errors.New("gpu: the target is closed")
	}
	return t.d.usable()
}

// surfaceOf returns the surface of a target of a frame drawn into t.
func (t *metalTarget) surfaceOf(id int) (metalTexture, bool) {
	if id == 0 {
		return t.surf, true
	}
	s := t.d.targets[id]
	if s == nil {
		return metalTexture{}, false
	}
	return s.metalTexture, true
}

// Draw: see Target. The commands of the frame stay pending.
func (t *metalTarget) Draw(f *Frame) error {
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
	var err error
	metal.Autoreleased(func() { err = t.draw(f) })
	if err != nil {
		// What the textures hold is not known any more.
		return d.lose(err)
	}
	d.resID, d.resSerial = f.Res.ID, f.Res.Next
	return nil
}

func (t *metalTarget) draw(f *Frame) error {
	d := t.d
	if len(f.Imports) > 0 {
		return errors.New("gpu: the Metal device imports no memory")
	}
	for i := range f.Atlases {
		if f.Atlases[i].PageSize > metal.MaxTextureSize {
			return fmt.Errorf("gpu: atlas pages of %d pixels: the device's textures are at most %d", f.Atlases[i].PageSize, metal.MaxTextureSize)
		}
		if err := d.sizeAtlas(i, f.Atlases[i]); err != nil {
			return err
		}
	}
	if err := d.syncTargets(f.Targets); err != nil {
		return err
	}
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
	if rows := len(f.Ramps) / (4 * RampWidth); rows > 0 && !bytes.Equal(f.Ramps, d.uploaded) {
		if rows > metal.MaxTextureSize {
			return fmt.Errorf("gpu: a frame with %d gradient ramp rows: the device's textures are at most %d high", rows, metal.MaxTextureSize)
		}
		if err := d.growRamps(rows); err != nil {
			return err
		}
		if err := d.upload(d.ramps, 0, f.Ramps, 0, 0, RampWidth, rows, 4*RampWidth, 4*RampWidth); err != nil {
			return err
		}
		d.uploaded = append(d.uploaded[:0], f.Ramps...)
	}
	clears, err := t.share(f)
	if err != nil {
		return err
	}

	// The pictures new in the atlases, all at once: nothing the frame draws
	// before them is where they go, unless an atlas was emptied between.
	pixels, at, mem, ok := d.staging.block(len(f.Data))
	if !ok {
		return errStaging
	}
	copy(mem, f.Data)
	if !f.Flushed {
		for i := range f.Passes {
			d.uploads(f.Passes[i].Uploads, metal.ID(pixels), at)
		}
	}
	for i := range f.Passes {
		p := &f.Passes[i]
		if f.Flushed {
			d.uploads(p.Uploads, metal.ID(pixels), at)
		}
		if err := t.pass(p, clears); err != nil {
			return err
		}
		if t.partial(p) {
			clears++
		}
	}
	return nil
}

// share puts what the shaders read where they do, and returns the first
// instance of those that clear: Metal only clears a whole target, so a clear
// of a part of one is an instance more.
func (t *metalTarget) share(f *Frame) (clears int, err error) {
	d := t.d
	var in instance
	n := 0
	for i := range f.Passes {
		if t.partial(&f.Passes[i]) {
			n++
		}
	}
	parts := [...]struct {
		index int
		data  []byte
		more  int
	}{
		{mslInstances, f.Instances, n * InstanceSize},
		{mslSegments, floatBytes(f.RampSegments), 0},
		{mslTaps, floatBytes(f.Taps), 0},
		{mslEdges, floatBytes(f.Edges), 0},
	}
	size := 0
	for _, p := range parts {
		size += (len(p.data) + p.more + stagingAlign - 1) &^ (stagingAlign - 1)
	}
	buf, at, mem, ok := d.staging.block(size + stagingAlign) // so that what is empty has a place too
	if !ok {
		return 0, errStaging
	}
	off := 0
	for _, p := range parts {
		d.data[p.index] = struct{ buf, at int }{int(buf), at + off}
		end := off + copy(mem[off:], p.data)
		if p.index == mslInstances {
			for i := range f.Passes {
				if p := &f.Passes[i]; t.partial(p) {
					r := p.Clear.Rect
					in.floats(SlotBounds, float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y))
					in[SlotHead] = [4]uint32{FlagFull, 0, packRGBA8(p.Clear.Color), 0}
					end += copy(mem[end:], in.appendTo(nil))
				}
			}
		}
		off = (end + stagingAlign - 1) &^ (stagingAlign - 1)
	}
	d.frame++
	return len(f.Instances) / InstanceSize, nil
}

// floatBytes returns the memory of s, whose values are little-endian on every
// system with Metal.
func floatBytes(s []float32) []byte {
	if len(s) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&s[0])), 4*len(s))
}

// partial reports whether a pass clears a part of its target only. The
// pixels of an offscreen one outside what a pass clears are no one's,
// unless the clear says otherwise.
func (t *metalTarget) partial(p *Pass) bool {
	if p.Clear == nil || p.Target != 0 && !p.Clear.Part {
		return false
	}
	s, ok := t.surfaceOf(p.Target)
	return ok && !s.bounds().In(p.Clear.Rect.Sub(p.Origin))
}

func (d *metalDevice) uploads(list []Upload, pixels metal.ID, at int) {
	for _, u := range list {
		row := u.Rect.Dx()
		if u.Atlas == AtlasColor {
			row *= 4
		}
		metal.CopyFromBuffer(d.copies(), pixels, at+u.Offset, row, d.atlases[u.Atlas].id, u.Page,
			metal.Origin{X: uint(u.Rect.Min.X), Y: uint(u.Rect.Min.Y)}, metal.Size{Width: uint(u.Rect.Dx()), Height: uint(u.Rect.Dy())})
	}
}

// pass encodes a pass; clear is the instance that clears a part of its
// target, when it has one.
func (t *metalTarget) pass(p *Pass, clear int) error {
	d := t.d
	s, ok := t.surfaceOf(p.Target)
	if !ok {
		return fmt.Errorf("gpu: a pass draws into the target %d, which the frame does not list", p.Target)
	}
	load, color, partial := metal.Load, [4]float64{}, t.partial(p)
	if p.Clear != nil && !partial {
		load = metal.LoadClear
		for i, c := range p.Clear.Color {
			color[i] = float64(c) / 255
		}
	}
	if load == metal.Load && !partial && len(p.Batches) == 0 {
		return nil // uploads only
	}
	d.into(s, load, color)
	d.tell([4]float32{2 / float32(s.w), 2 / float32(s.h), float32(p.Origin.X), float32(p.Origin.Y)})
	if partial {
		if sc := p.Clear.Rect.Sub(p.Origin).Intersect(s.bounds()); !sc.Empty() {
			d.draw(PipelineOpaque, [3]metalTexture{}, sc, clear, 1)
		}
	}
	for i := range p.Batches {
		b := &p.Batches[i]
		sc := b.Scissor.Sub(p.Origin).Intersect(s.bounds())
		if sc.Empty() || b.Count == 0 {
			continue
		}
		pipe := b.Pipeline
		if s.format == metal.RGBA16Float {
			if pipe != PipelineFilter {
				return fmt.Errorf("gpu: a batch of the pipeline %d in a target of half floats", pipe)
			}
			pipe = metalFilterF16
		}
		var reads [3]metalTexture
		if b.Image != 0 {
			if reads[0], ok = d.images[b.Image]; !ok {
				return fmt.Errorf("gpu: a batch reads the image %d, which the device does not hold", b.Image)
			}
		}
		for k, src := range b.Sources {
			if src == 0 {
				continue
			}
			if reads[k], ok = t.surfaceOf(max(int(src), 0)); !ok || reads[k].id == s.id { // SourceDest is -1
				return fmt.Errorf("gpu: a pass into the target %d reads the target %d", p.Target, src)
			}
		}
		d.draw(pipe, reads, sc, b.First, b.Count)
	}
	return nil
}

// tell gives the encoder what all the draws of a pass read, unless it has it.
func (d *metalDevice) tell(target [4]float32) {
	if d.set.frame != d.frame {
		d.set.frame = d.frame
		b := d.data[mslInstances]
		metal.SetVertexBuffer(d.enc, metal.ID(b.buf), b.at, mslInstances)
		for _, i := range [...]int{mslInstances, mslSegments, mslTaps, mslEdges} {
			metal.SetFragmentBuffer(d.enc, metal.ID(d.data[i].buf), d.data[i].at, i)
		}
		for i := range d.atlases {
			metal.SetFragmentTexture(d.enc, d.atlases[i].id, mslAtlas+i)
		}
		metal.SetFragmentTexture(d.enc, d.ramps.id, mslRamps)
	}
	if d.set.target != target {
		d.set.target = target
		metal.SetUniforms(d.enc, &d.set.target, mslTarget)
	}
}

// draw draws instances, telling the encoder what changed since the last.
func (d *metalDevice) draw(p Pipeline, reads [3]metalTexture, sc image.Rectangle, first, count int) {
	d.use(p, reads)
	if d.set.scissor != sc {
		d.set.scissor = sc
		d.set.rect = metal.ScissorRect{X: uint(sc.Min.X), Y: uint(sc.Min.Y), Width: uint(sc.Dx()), Height: uint(sc.Dy())}
		metal.SetScissor(d.enc, &d.set.rect)
	}
	metal.DrawInstanced(d.enc, metal.TriangleStrip, 4, first, count)
}

func (d *metalDevice) use(p Pipeline, reads [3]metalTexture) {
	if pipe := d.pipes[p]; d.set.pipeline != pipe {
		d.set.pipeline = pipe
		metal.SetPipeline(d.enc, pipe)
	}
	for i, t := range reads {
		if t.id == 0 {
			t = d.none
		}
		if d.set.textures[i] != t.id {
			d.set.textures[i] = t.id
			metal.SetFragmentTexture(d.enc, t.id, mslImage+i)
		}
	}
}

// ReadPixels: see Target. It waits for the GPU.
func (t *metalTarget) ReadPixels(dst *image.RGBA, rects ...image.Rectangle) error {
	if err := t.usable(); err != nil {
		return err
	}
	d := t.d
	if d.suspended {
		return errors.New("gpu: no pixels are read in the background")
	}
	whole := t.surf.bounds().Intersect(dst.Rect)
	size := 0
	for _, r := range rects {
		r = r.Intersect(whole)
		size += (4*r.Dx()*r.Dy() + stagingAlign - 1) &^ (stagingAlign - 1)
	}
	if size == 0 {
		return nil
	}
	buf, at, mem, ok := d.staging.block(size)
	if !ok {
		return errStaging
	}
	var err error
	metal.Autoreleased(func() {
		off := 0
		for _, r := range rects {
			if r = r.Intersect(whole); r.Empty() {
				continue
			}
			metal.CopyToBuffer(d.copies(), t.surf.id, metal.Origin{X: uint(r.Min.X), Y: uint(r.Min.Y)}, metal.Size{Width: uint(r.Dx()), Height: uint(r.Dy())},
				metal.ID(buf), at+off, 4*r.Dx())
			off += (4*r.Dx()*r.Dy() + stagingAlign - 1) &^ (stagingAlign - 1)
		}
		err = d.submit()
	})
	if err != nil {
		return err
	}
	if !d.flight[len(d.flight)-1].wait(metalPatience) {
		return d.lose(fmt.Errorf("the GPU did not give the pixels in %v", metalPatience))
	}
	if err := d.usable(); err != nil {
		return err
	}
	for _, r := range rects {
		if r = r.Intersect(whole); r.Empty() {
			continue
		}
		row := 4 * r.Dx()
		for y := range r.Dy() {
			copy(dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+y):][:row], mem[y*row:])
		}
		mem = mem[(row*r.Dy()+stagingAlign-1)&^(stagingAlign-1):]
	}
	return nil
}

// Shift: see Target.
func (t *metalTarget) Shift(r image.Rectangle, dx, dy int) error {
	if err := t.usable(); err != nil {
		return err
	}
	d := t.d
	whole, delta := t.surf.bounds(), image.Pt(dx, dy)
	r = r.Intersect(whole).Intersect(whole.Add(delta))
	if r.Empty() || delta == (image.Point{}) {
		return nil
	}
	var err error
	metal.Autoreleased(func() {
		if d.scratch.w < r.Dx() || d.scratch.h < r.Dy() {
			w, h := max(r.Dx(), d.scratch.w), max(r.Dy(), d.scratch.h)
			d.scratch.release()
			if d.scratch, err = d.newTexture(metal.RGBA8Unorm, w, h, 0); err != nil {
				return
			}
		}
		d.copyTexture(t.surf, d.scratch, r.Min.Sub(delta), image.Point{}, r.Size(), 0)
		d.copyTexture(d.scratch, t.surf, image.Point{}, r.Min, r.Size(), 0)
	})
	return err
}
