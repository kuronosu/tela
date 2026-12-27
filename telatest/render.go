package telatest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"runtime/debug"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
)

// The functions below are the public headless entry point: they mount a
// tree without a window and a test, and need no *testing.T. `tela
// snapshot` and `tela inspect` are built on them, so the CLI works on any
// module that requires github.com/kuronosu/tela (amends ADR-047). They
// accept the options [Size], [Scale], [Dark], [ColorScheme], [ReducedMotion],
// [HighContrast], [CoarsePointer], [TextScale], [AccentColor],
// [ClassicScrollbars], [InstantScroll], [EdgeToEdge], [WithInsets],
// [RootClass], [Theme], [ClassAliases], [NoDev] (they run in
// dev mode by default, reporting dev errors and warnings on standard error)
// and [Debug] (overlays are drawn into the image); the others concern
// mounted apps and are ignored. A [tela.Preview] root's Theme and
// ColorScheme apply after the options, as with [Mount].
//
// Each call builds a new tree, runs frames at the given size until the
// tree has no more work (a few at most, for what the first one measures,
// such as tela.UseBounds) and unmounts it. They wait, up to [Timeout] of
// real time, for the tela.UseAsync runs in flight, so a screen that loads
// data is captured loaded; a run still going then is named in a dev
// warning and the capture shows it loading (ADR-307). They use the fonts given with
// [Fonts] and then Tela's standard fonts (the ones of fonts/standard: Inter,
// JetBrains Mono, Source Serif 4, Noto Sans Arabic and Noto Color Emoji),
// never the system's, so the results are the same on every machine. A panic in the tree (a hook misuse, say) is
// returned as an error.

// headlessSetup resolves the options of the headless entry points for
// root (a tela.Preview's settings apply after them).
func headlessSetup(root tela.Component, opts []Option) (cfg config, size gfx.Size, err error) {
	cfg = newConfig(withPreview(root, opts))
	if err = cfg.validate(); err != nil {
		return cfg, size, err
	}
	size = gfx.Size{W: cfg.width, H: cfg.height}
	if size.W == 0 && size.H == 0 {
		size = gfx.Size{W: platform.DefaultWindowSize.W, H: platform.DefaultWindowSize.H}
	}
	if phys := platform.PhysicalSize(platform.Size{W: size.W, H: size.H}, cfg.scale); phys.X <= 0 || phys.Y <= 0 {
		return cfg, size, fmt.Errorf("empty image: %gx%g at scale %g; use telatest.Size and telatest.Scale to give the window a size", size.W, size.H, cfg.scale)
	}
	return cfg, size, nil
}

// recovered turns a panic into an error.
func recovered(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("the UI panicked: %v\n%s", r, debug.Stack())
	}
}

// rootOf returns the node of a root given as a component: a node is
// itself, a struct component becomes its component node, and a Prop,
// which renders nothing, is an error.
func rootOf(root tela.Component) (n tela.Node, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return core.NodeOf(root), nil
}

// Render mounts root, lays it out and paints it at the configured size and
// scale (default 800x600 at scale 1) and returns the image, in physical
// pixels over the root's background (white by default). Effects run as in
// a window and then clean up; state passive effects set is rendered only
// when the tree needs further frames. root is a node or a component, as
// for [Mount]; a Prop is an error.
func Render(root tela.Component, opts ...Option) (img *image.RGBA, err error) {
	cfg, size, err := headlessSetup(root, opts)
	if err != nil {
		return nil, err
	}
	defer recovered(&err)
	_, img = core.Render(core.NodeOf(root), core.RenderOptions{
		Config: cfg.coreConfig(),
		Width:  size.W, Height: size.H,
		Scale:       float32(cfg.scale),
		Transparent: cfg.win.transparent,
		AsyncLimit:  cfg.timeout,
		Safe:        cfg.insets.safe(), Keyboard: cfg.insets.Keyboard,
	})
	return img, nil
}

// AriaSnapshot mounts root and returns its semantics tree as a Playwright
// aria snapshot, without a trailing newline: the YAML `tela inspect --aria`
// prints, without its [src=...].
func AriaSnapshot(root tela.Component, opts ...Option) (yaml string, err error) {
	cfg, size, err := headlessSetup(root, opts)
	if err != nil {
		return "", err
	}
	defer recovered(&err)
	t := framed(root, cfg, size)
	defer t.Unmount()
	return semantics.Snapshot(t.Semantics()), nil
}

// LayoutJSON mounts root and returns its layout tree as indented JSON, one
// object per box with its border box, edges, text and computed style
// (paragraphs also with the fragments of their inline elements; atomic
// inlines with inlineBox), ending with a newline: the output of `tela
// inspect --layout`. rect is the box as layout placed it; a box that is
// painted elsewhere, because of a transform or scrolled content, also has
// bounds, the same shape: the bounding box of its transformed border box in
// window coordinates, as tela.ElementRef.Bounds returns it.
func LayoutJSON(root tela.Component, opts ...Option) (js []byte, err error) {
	cfg, size, err := headlessSetup(root, opts)
	if err != nil {
		return nil, err
	}
	defer recovered(&err)
	t := framed(root, cfg, size)
	defer t.Unmount()
	return layoutJSON(t.Inspect())
}

// layoutJSON encodes a layout node.
func layoutJSON(n core.InspectNode) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(n.JSON())
	return buf.Bytes(), err
}

// framed mounts root in a new tree of the given size and settles it.
func framed(root tela.Component, cfg config, size gfx.Size) *core.Tree {
	cc := cfg.coreConfig()
	cc.IDPrefix = "r-"
	t := core.NewTree(cc)
	t.SetViewport(size)
	t.SetScale(float32(cfg.scale))
	t.SetInsets(cfg.insets.safe(), cfg.insets.Keyboard)
	t.Mount(core.NodeOf(root))
	t.Settle()
	t.AwaitAsync(cfg.timeout)
	return t
}
