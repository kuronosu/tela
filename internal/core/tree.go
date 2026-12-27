package core

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// EnvDev is the environment variable that turns dev mode on ("1") or off
// ("0") whatever the build and the app choose (ADR-085).
const EnvDev = "TELA_DEV"

// Config configures a Tree.
type Config struct {
	// Fonts shapes the text. Nil means the default font set a package
	// registered (text.NewDefaultCollection: internal/stdfonts, the
	// deterministic fonts that tests and telatest link), else the
	// process's collection of the installed system fonts
	// (text.NewSystemCollection; empty under go test, so text draws
	// nothing there unless the test links internal/stdfonts). An app's
	// binary embeds no font unless it imports one (ADR-244).
	Fonts *text.Collection
	// Parser compiles the classes, bound to a theme. Nil means the
	// parser of Theme and ClassAliases (NewParser), style.DefaultParser()
	// when both are empty.
	Parser *style.Parser
	// Theme holds the color tokens, radius and fonts (theme.go); nil is
	// DefaultTheme.
	Theme *Theme
	// ClassAliases are class names that expand to class strings
	// (style.NewParserAliases).
	ClassAliases map[string]string
	// RootClass are classes for the root box, which fills the window. Its
	// background is the window's; without one the window is white, the
	// browser canvas default (transparent under a client-area backdrop,
	// SetTransparentCanvas). The root is the viewport: it scrolls on
	// both axes (overflow auto) unless these classes set an overflow
	// (scroll.go).
	RootClass string
	// Dark and ReducedMotion are the system's initial preferences (a
	// Host takes them from the platform): the dark: variants, unless
	// ColorScheme overrides the scheme, and motion-reduce: (env.go).
	Dark, ReducedMotion bool
	// Light reports that the system states a light preference; with
	// neither Dark nor Light it states none (platform.SystemSettings
	// LightMode), and ColorSchemeSystem gives the process's
	// SetNoPreferenceScheme.
	Light bool
	// DoubleClickInterval is the system's double-click time for mice and
	// pens (a Host takes it from the platform's settings, then
	// SetDoubleClickInterval on every change); zero is
	// platform.DefaultDoubleClickInterval (ADR-192).
	DoubleClickInterval time.Duration
	// HighContrast is the system's high-contrast preference (the
	// contrast-more: variants), TextScale its text scale (0 is 1), and
	// AccentColor, with HasAccentColor, its accent color: a Host takes
	// them from the platform's settings, then SetSystemSettings on every
	// change (env.go).
	HighContrast   bool
	TextScale      float64
	AccentColor    gfx.Color
	HasAccentColor bool
	// Pointers is what the user points with (the pointer-coarse: variants).
	Pointers platform.PointerDevices
	// accessKeyCues is the system's platform.SystemSettings.AccessKeyCues.
	accessKeyCues bool
	// IgnoreTextScale keeps 1rem at the theme's size whatever the
	// system's text scale (tela.App.IgnoreTextScale).
	IgnoreTextScale bool
	// EdgeToEdge lays the content out under the bars of the system and the
	// cutouts of the screen (tela.App.EdgeToEdge, insets.go).
	EdgeToEdge bool
	// ThemeTransitions keeps the transitions of a change of the theme,
	// the color scheme or the text scale (tela.App.ThemeTransitions);
	// by default such a change applies without them (ADR-276).
	ThemeTransitions bool
	// ColorScheme is the app's color scheme; the zero value follows the
	// system (Dark).
	ColorScheme ColorScheme
	// Dev turns dev mode on: the hook checks, class errors on stderr when
	// Log is nil, and the dev warnings. TELA_DEV=1 turns it on and
	// TELA_DEV=0 off whatever Dev says; callers resolve the default with
	// ResolveDev (on unless the binary is a release build, ADR-085).
	Dev bool
	// Log receives dev errors (unknown classes, an image that cannot be
	// loaded...), one per call. Nil means stderr in dev mode, and nothing
	// otherwise.
	Log func(msg string)
	// Warn receives dev warnings: code that works as written but is
	// likely a mistake (a list without keys, dependencies that cannot be
	// compared, a Value read while changes are queued...). It may be called from any
	// goroutine. Nil means Log.
	Warn func(msg string)
	// StartPath is the path that a router.Router starts at instead of its
	// Initial: the page of an address (ADR-352). "" is none.
	StartPath string
	// PageData is what the server that made the page of the app sent with it
	// for package web (Owner.PageData); a browser's program finds it in the
	// page itself.
	PageData []byte
	// IDPrefix starts the strings of UseID. Empty means "t<n>-", where
	// <n> numbers the Trees of the process in base 36 (Render uses "r-"),
	// so IDs are unique within the process.
	IDPrefix string
	// ClassicScrollbars draws always-visible classic scrollbars in a
	// reserved gutter (a Windows look) instead of overlay bars; the
	// classes scrollbar-classic and scrollbar-overlay override it per
	// element (scrollbar.go).
	ClassicScrollbars bool
	// InstantScroll makes user scrolling jump, without animation or
	// kinetic flings, except in containers with scroll-smooth
	// (scroll.go).
	InstantScroll bool
	// NativeMenus asks kit's menus to use the OS's menus where the
	// platform has them (tela.App.NativeMenus); read with UseNativeMenus.
	NativeMenus bool
	// Flavor is the platform whose key conventions the tree follows
	// (ADR-221): the key bindings and word rules of its text fields, and
	// the primary modifier its events report (KeyboardEvent.CmdOrCtrl).
	// The zero value, platform.FlavorHost, is the OS the program runs on;
	// telatest.PlatformKeys sets another so any platform's conventions are
	// tested on any OS. The trees of child windows inherit it.
	Flavor platform.Flavor
	// Debug selects the debug overlays drawn over the application
	// (debug.go). Zero means unset: NewHost then reads TELA_DEBUG;
	// DebugOff means none and ignores the environment.
	Debug DebugFlags
	// DebugClock is the clock the fps overlay times frames with (the
	// work of a frame is the difference of two readings). Nil means a
	// monotonic wall clock (QueryPerformanceCounter on Windows); tests pass a
	// deterministic one.
	DebugClock func() time.Duration
}

// Stats counts the work of a Tree, for tests and benchmarks.
type Stats struct {
	Frames     int // Frame calls that ran the pipeline
	Builds     int // component builds
	Skips      int // component builds skipped (equal props, or the same node)
	Mounts     int // Elements mounted
	Unmounts   int // Elements unmounted
	Styles     int // style computations
	Structures int // box structure passes
	Shapes     int // paragraphs shaped (text.NewLayout)
	Breaks     int // paragraph line breakings (text.Layout.BreakLines)
	Layouts    int // layout passes (layout.Engine.Compute)
	Paints     int // paint passes
	// LaidOut counts the boxes laid out: the layout requests of a box
	// (full layouts and size queries) that missed its caches
	// (layout.Engine.Runs). Remapped counts the layout styles mapped
	// from computed styles, and Placed the boxes the paint phase placed
	// (paint.go).
	LaidOut  int
	Remapped int
	Placed   int
}

// Tree is a mounted UI: the Element tree, the box tree and the frame
// pipeline (ARCHITECTURE section 8). Everything except the state setters
// (and SetWake) must be used from one goroutine, the UI thread.
type Tree struct {
	fonts *text.Collection
	// fontsGen counts the times the fonts resolved the same styles to
	// other faces (reshapeText): SVG documents lay their text out again.
	fontsGen uint64
	// layoutCS holds the style mapLayoutStyle resolves the layout-phase
	// deferred props in, while it maps it (stylemap.go).
	layoutCS style.ComputedStyle
	// ringScratch holds the paths painter.ringPath builds (decorate.go).
	ringScratch [2]gfx.Path
	bgTiles     []bgTile // blocks of background tiles in use (bgtiles.go)
	// parser compiles the classes: parserBase (the theme's and the class
	// aliases') at the text scale textScale (theme.go, env.go).
	parser     *style.Parser
	parserBase *style.Parser
	textScale  float64
	// restyles counts the walks that queue every element for the style
	// phase (markAllStyle), for tests.
	restyles    int
	cx          style.Context
	rootClasses []string
	dev         bool
	log         func(string)
	warn        func(string)
	// onceMu guards onceSeen, the keys of the messages already given once
	// (Tree.once: warnings, image and animation errors), which may come
	// from any goroutine.
	onceMu   sync.Mutex
	onceSeen map[string]bool
	// svgRecords counts the SVG documents recorded for Img and Icon
	// boxes (media.go; tests).
	svgRecords int
	// devLabels are the Labels mounted since the last check (dev mode,
	// form.go).
	devLabels []*Element
	// devIDs are the IDs given to elements since the last check (dev
	// mode, form.go).
	devIDs []string
	// intervals are the running UseInterval and UseTimeout slots
	// (interval.go).
	intervals []*intervalSlot
	// asyncRuns are the UseAsync slots with a run in flight (asyncwait.go);
	// asyncMu guards it, as goroutines end runs.
	asyncMu   sync.Mutex
	asyncRuns map[asyncRun]struct{}
	// goRuns are the UseGo goroutines that have not returned (pending.go),
	// guarded by asyncMu.
	goRuns map[*goRun]struct{}
	// locals are the values of TreeLocal (engine.go).
	locals map[any]any
	// shared are the values of Owner.Shared (owner.go), in the main
	// window's tree; any goroutine, under sharedMu.
	sharedMu sync.Mutex
	shared   map[any]any
	// autoDirs are the elements with Dir("auto") and whether their text
	// was right to left when they were last styled (direction.go).
	autoDirs map[*Element]bool
	// autoStale: some element of autoDirs is marked autoStale;
	// autoWalks counts the walks of autoRTL (tests).
	autoStale bool
	autoWalks int
	// dirHooks: some component called UseDirection (direction.go);
	// dirRebuild: the style phase marked its readers to build again;
	// inStyle: the style phase runs.
	dirHooks, dirRebuild, inStyle bool
	// lock is the pointer lock (pointerlock.go), and games are the mounted
	// UseGameInput slots (gameinput.go).
	lock  lockState
	games []*GameInput
	// flavor is Config.Flavor resolved: never platform.FlavorHost.
	flavor platform.Flavor

	root     *Element
	rootBox  *Box
	viewport gfx.Size
	// transCanvas: the window background keeps its alpha instead of being
	// composed over white (SetTransparentCanvas, ADR-187).
	transCanvas bool
	// scale is the display scale the paint phase snaps box edges for
	// (device pixels per logical pixel).
	scale float32

	engine layout.Engine
	// asm holds the paragraph assemblers: the structure of an atomic
	// inline is built while its paragraph is assembled.
	asm []*paraAssembler

	// Work queues of the phases (UI thread).
	buildQ, styleQ, boxQ []*Element
	// styles are the shared styles of the style phase that runs (computeStyle).
	styles             map[styleKey]*style.ComputedStyle
	restyled           []*Box
	remapQ, remapSelfQ []*Box
	remapGen           uint64 // numbers the remap passes (Box.mappedAt)
	frame              uint64 // frame counter: the validity of per-frame scratch state
	// frameStart is frame at the start of the current Frame: the passes
	// inside it (a rerun, a virtual list's relayout) advance frame so that
	// their structure is built again, and a box styled for the first time
	// in any of them has styledFrame >= frameStart.
	frameStart uint64

	// changed reports work since the last Frame; onDirty requests a frame
	// (once until the next Frame), except while a Frame runs.
	changed bool
	inFrame bool
	asked   bool
	onDirty func()
	// builds counts the component functions of this tree running on its
	// UI thread (build): current is one of its elements while it is above
	// zero. Code that may run outside a build reads it instead of current,
	// which another tree's build sets (Trees in parallel tests).
	builds int
	// handlerDepth counts the event dispatches that are running handlers:
	// a click made from a handler (ElementRef.Click) leaves applying the
	// updates and building to the event that is being handled.
	handlerDepth int
	// unhandledKeys and unhandledButtons are the listeners of the
	// window's unhandled input (windowdefault.go).
	unhandledKeys    unhandled[KeyboardEvent]
	unhandledButtons unhandled[MouseButton]
	// inputUsed reports whether the last key, wheel or side button event
	// was used, and tabLeaves that a Tab past the last tab stop leaves the
	// window instead of wrapping around (inputused.go).
	inputUsed bool
	tabLeaves bool

	// State updates from any goroutine.
	mu      sync.Mutex
	updates []update
	wake    func()

	// classReported are the class strings whose errors were reported
	// (UI thread); a new theme clears it (setParser).
	classReported map[string]bool

	// Scratch slices: of reconcile's flattening, and of the box phase.
	flatFree freeList[flatEntry]
	itemFree freeList[*Element]
	boxFree  freeList[*Box]

	// Effects (UI thread): queued by builds for the layout commit
	// (layoutFx, passiveFx, with the cleanups of unmounted components),
	// and passive ones committed and waiting for FlushEffects (ready*).
	layoutFx, passiveFx, readyFx       []*effectSlot
	layoutGone, passiveGone, readyGone []func()

	// UseID.
	idPrefix string
	// startPath is Config.StartPath, and markup is set in a tree of
	// BuildMarkup (markup.go).
	startPath string
	markup    *markupMode
	pageData  []byte // Config.PageData
	idNext    uint64

	// Value reads (value.go). trackDepth is the depth of the evaluations
	// whose reads are tracked (builds, deferred props); Get reads it from
	// any goroutine and appends to reads under trackMu. trk is the Tree
	// whose tracking fields are used: the Tree itself, or for the Tree of
	// a child window the main window's (window.go), so the windows of an
	// app track their reads together.
	trk        *Tree
	trackDepth atomic.Int32
	trackMu    sync.Mutex
	reads      []*valueCore
	readsTmp   []*valueCore // UI thread scratch of endTrack
	evalID     uint64       // UI thread: numbers resubscriptions
	// relayoutQ are the boxes whose layout-phase reads changed; paintQ
	// those whose paint-phase reads changed. repaint reports paint work
	// with no other work (a paint-only frame).
	relayoutQ []*Box
	paintQ    []*Box
	repaint   bool

	// Pointer input (input.go), focus (focus.go) and scrolling
	// (scroll.go).
	in inputState
	// tsel is the selection of static text (textsel.go).
	tsel textSel
	foc  focusState
	scr  scrollState
	// nativeMenus is Config.NativeMenus.
	nativeMenus bool
	// virt holds the virtual lists (virtual.go).
	virt virtState

	// bnd holds the UseBounds slots (bounds.go).
	bnd boundsState
	// tex holds the textures its elements show (texture_tree.go), cnv its
	// canvases (canvas.go), nil for none.
	tex texTree
	cnv canvasSet

	// sem is the semantics tree built last (semantics.go).
	sem semState

	// Text fields (field.go, fieldime.go, form.go): the clipboard, the
	// blinking caret, the IME state, the caret reveals waiting for the
	// frame's layout, the mounted elements by Id and the mounted Labels by
	// For (form.go).
	clip   platform.Clipboard
	caret  caretState
	ime    imeState
	frev   revealState
	ids    map[string][]*Element
	labels map[string][]*Element
	// stGen counts the field-state updates (fieldStates), so that
	// disabledChanged skips the fields the reconciliation updated already.
	stGen uint64

	// lay holds the layers and the composed frames (layer.go), plc the
	// state of the partial places (place.go).
	lay layerState
	plc placeState
	// stickies are the sticky boxes of the last place, in tree order
	// (sticky.go).
	stickies []*Box
	// portals are the mounted Portal elements, in mount order (portal.go).
	portals []*Element
	// flt is the float pass state (floating.go), ovl the overlays and the
	// modality (overlay.go), and pubs the Values published in the frame
	// (PublishValue).
	flt floatTree
	// rerun is set while a frame builds again after its float pass
	// published what builds read (Frame).
	rerun bool
	ovl   overlayState
	// loneAlt is set by an Alt keydown with no other key since, and
	// altHeld while Alt is down alone (menubarkeys.go).
	loneAlt bool
	altHeld bool
	// menuBars are the mounted elements with MenuBarKeys, and altBar the
	// one told that Alt is held (menubarkeys.go).
	menuBars []*Element
	altBar   *Element
	pubs     []*valueCore
	// env is the color scheme and reduced motion (env.go).
	env envState

	// anim is the state of the transitions and keyframe animations
	// (anim.go).
	anim animState
	// la is the state of the layout animations (layoutanim.go).
	la layoutState
	// pres holds the exits of Presence children (presence.go).
	pres presenceState
	// imagesAwaited counts the images that a browser decodes for the tree, and
	// bgAwaited has those of backgrounds; bgHere, those that came since the last
	// paint, so that they are in the cache for the next one (webimage.go).
	imagesAwaited int
	bgAwaited     map[*imageAsset]bool
	bgHere        []*imageAsset
	// textColorFns counts the mounted boxes with a TextColorFn: while it
	// is 0 paragraphs paint their styles' colors as laid out (paint.go).
	textColorFns int

	// dbg is the state of the debug overlays (debug.go).
	dbg debugState
	// ins is the DevTools instrumentation, nil while it is off
	// (instrument.go); insNext is the last ElementID given, kept across
	// sessions so that IDs are never reused; insLog is the log ring, read
	// from any goroutine (instrument_log.go).
	ins     *instrument
	insNext ElementID
	insLog  atomic.Pointer[logRing]

	// Windows (window.go). wv is the window the tree is shown in (nil
	// for a tree without one: Render, tela snapshot); outer is, for the
	// tree of a child window, the Window element that opened it, where
	// context lookups go on above the root. wins are the Window
	// components mounted in this tree and winQ those whose window must be
	// opened, updated or closed once the build lock is released; wstate
	// is the Value UseWindow's State reads (owned by the root).
	wv     *winView
	outer  *Element
	wins   []*windowSlot
	winQ   []*windowSlot
	wstate *Value[WindowState]
	// onState are the functions of Owner.OnWindowState (owner.go).
	onState []*requestListener[WindowState]
	// reg counts the mounted elements with custom title bar props
	// (winregion.go); chrome is the fallback title bar (chrome.go).
	reg    regionState
	chrome chromeState
	// touch is the selection made with a finger (touchsel.go).
	touch touchSel
	// insets is what the system puts over the window (insets.go).
	insets insetState
	// dnd is the state of drag and drop (dnd.go).
	dnd dndState

	// pr is the state of a tree laid out on pages (print.go), nil for any
	// other.
	pr *printState

	lastDL *gfx.DisplayList
	stats  Stats
}

// treeSerial numbers the Trees of the process (default UseID prefixes).
var treeSerial atomic.Uint64

// NewTree returns an empty Tree; Mount gives it content and SetViewport a
// size.
func NewTree(cfg Config) *Tree {
	t := &Tree{
		fonts:         cfg.Fonts,
		parserBase:    cfg.Parser,
		dev:           configDev(cfg.Dev),
		log:           cfg.Log,
		warn:          cfg.Warn,
		classReported: map[string]bool{},
		viewport:      gfx.Size{W: 800, H: 600},
		scale:         1,
	}
	t.trk = t
	t.foc.window = true
	t.insets.edgeToEdge = cfg.EdgeToEdge
	if hasDebug {
		t.dbg.flags = cfg.Debug & DebugAll
	}
	t.dbg.clock = cfg.DebugClock
	t.scr.classic, t.scr.instant = cfg.ClassicScrollbars, cfg.InstantScroll
	t.nativeMenus = cfg.NativeMenus
	t.anim.keepFade = cfg.ThemeTransitions
	t.flavor = cfg.Flavor.Resolve()
	t.in.clicks.Interval = cfg.DoubleClickInterval
	if t.fonts == nil {
		t.fonts, _ = defaultFonts() // fonts.go; Run reports the error
	}
	if t.parserBase == nil {
		t.parserBase = themeParser(&cfg)
	}
	if cfg.RootClass != "" {
		t.rootClasses = []string{cfg.RootClass}
	}
	if t.log == nil && t.dev {
		t.log = func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	}
	if t.warn == nil {
		t.warn = t.log
	}
	noteTreeDev(t.dev)
	t.idPrefix = cfg.IDPrefix
	t.startPath, t.pageData = cfg.StartPath, cfg.PageData
	if t.idPrefix == "" {
		t.idPrefix = "t" + strconv.FormatUint(treeSerial.Add(1)-1, 36) + "-"
	}
	checkScheme(cfg.ColorScheme)
	t.env = envState{sysDark: cfg.Dark, sysLight: cfg.Light, noPref: noPreferenceScheme(), sysReduced: cfg.ReducedMotion, sysContrast: cfg.HighContrast, sysCues: cfg.accessKeyCues, sysPointers: cfg.Pointers, scheme: cfg.ColorScheme,
		sysTextScale: textScaleFactor(cfg.TextScale), ignoreText: cfg.IgnoreTextScale,
		accent: accentOf(cfg.HasAccentColor, cfg.AccentColor)}
	t.textScale = t.env.effectiveTextScale()
	t.parser = scaledParser(t.parserBase, t.textScale)
	t.cx = style.Context{Theme: t.parser.Theme(), Viewport: t.viewport, Dark: t.env.effectiveDark(),
		ReducedMotion: cfg.ReducedMotion, HighContrast: cfg.HighContrast, Pointers: cfg.Pointers, Lang: DefaultLang()}
	return t
}

// Flavor returns the platform flavor the tree follows: Config.Flavor
// resolved, never platform.FlavorHost (ADR-221).
func (t *Tree) Flavor() platform.Flavor { return t.flavor }

// SetWake sets the function a state setter calls after queueing an update
// (a backend's Wake), so that the UI thread applies it. Safe from any
// goroutine.
func (t *Tree) SetWake(wake func()) {
	t.mu.Lock()
	t.wake = wake
	t.mu.Unlock()
}

// SetRequestFrame sets the function called on the UI thread when the
// tree needs a frame (a window's RequestFrame). It is called at most once
// between two Frames, and never while Frame runs.
func (t *Tree) SetRequestFrame(f func()) { t.onDirty = f }

// dirty records that the next Frame has work, and requests it.
func (t *Tree) dirty() {
	t.changed = true
	if t.inFrame || t.asked || t.onDirty == nil {
		return
	}
	t.asked = true
	t.onDirty()
}

// Dirty reports whether the next Frame has work to do: state updates,
// changed elements, a new viewport, boxes to repaint.
func (t *Tree) Dirty() bool {
	return t.changed || t.repaint || t.updatesQueued()
}

// updatesQueued reports whether state or Value updates or posted
// functions wait for ApplyUpdates.
func (t *Tree) updatesQueued() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.updates) > 0
}

func (t *Tree) logf(format string, args ...any) {
	// The errors also go to the tee of ADR-297, in a release build too,
	// where t.log is nil: the app's log file keeps them, and to the log of
	// an instrumented tree (instrument_log.go).
	if t.log != nil || logTee.Load() != nil || t.insLog.Load() != nil {
		msg := fmt.Sprintf(format, args...)
		if t.log != nil {
			t.log(msg)
		}
		tee(LogError, msg)
		t.noteLog(LogError, msg)
	}
}

// Stats returns the work counters.
func (t *Tree) Stats() Stats { return t.stats }

// Mount sets the content of the tree: root becomes the child of the root
// box, which fills the viewport. root is a node or a struct component
// (nil shows nothing); a Prop panics. Mounting again reconciles the new
// root with the old one (state is kept where types and keys match). The
// components are built immediately; the other phases run in Frame, and
// the effects of these builds run with the next Frame's commit. Passive
// effects of a previous frame that were not flushed run first.
func (t *Tree) Mount(root Node) {
	t.FlushEffects()
	t.mountLocked(root)
	if len(t.winQ) > 0 {
		t.flushWindows() // window.go: after the build lock is released
	}
}

// mountLocked is Mount under the build lock.
func (t *Tree) mountLocked(root Node) {
	t.withBuildLock(func() { t.mountRoot(root) })
}

// mountRoot mounts or updates the root (mountLocked).
func (t *Tree) mountRoot(root Node) {
	t.chrome.content = nodeOf(root, "the root is")
	n := t.rootNode() // with the fallback title bar while it is shown (chrome.go)
	if t.root == nil {
		el := &Element{tree: t, kind: elemPrimitive, node: n, mounted: true}
		el.box = newBox(t, el, style.KindRoot)
		t.root, t.rootBox = el, el.box
		t.initEnv()
		t.markStyle(el)
		t.markBoxes(el)
		t.reconcile(el, n.d.children)
		t.syncChrome()
		if devStateEnabled {
			t.devMounted() // tela dev: fields and focus of the saved state
		}
		t.syncModal()
		return
	}
	t.update(t.root, n)
	t.syncChrome()
	t.syncModal()
}

// Unmount removes the content of the tree, running the cleanups of its
// effects now (after the passive effects not flushed yet). Effects that
// never ran are dropped. Mount can give the tree content again.
func (t *Tree) Unmount() {
	t.FlushEffects()
	t.resetInput()
	if t.root != nil {
		t.withBuildLock(func() {
			t.update(t.root, node{&desc{kind: nodeElement, elem: style.KindRoot, classes: t.rootClasses}})
			t.resetChrome()
		})
		t.syncModal()
		t.closeDetached() // the windows opened by code close too (desktop.go)
		if len(t.winQ) > 0 {
			t.flushWindows() // the child windows close (window.go)
		}
	}
	t.dropTextures()
	t.resetFocus()
	t.dropEffects()
}

// Viewport returns the logical size of the viewport.
func (t *Tree) Viewport() gfx.Size { return t.viewport }

// SetViewport sets the logical size of the window: the root box's size,
// the vw and vh units and the breakpoint variants (those of the content
// area below the fallback title bar while it is shown, chrome.go).
func (t *Tree) SetViewport(size gfx.Size) {
	if size == t.viewport {
		return
	}
	t.viewport = size
	// A resize while Alt is down (the window manager's Alt+drag) is no
	// lone Alt (menubarkeys.go).
	t.loneAlt = false
	t.cx.Viewport = t.contentSize()
	t.restyleAll() // perf: only elements whose classes use vw, vh or breakpoints
}

// Scale returns the display scale the tree paints for.
func (t *Tree) Scale() float32 { return t.scale }

// SetScale sets the display scale (device pixels per logical pixel; zero
// or less means 1). The display list stays in logical pixels, but the
// paint phase snaps box edges to device pixels at this scale, so a new
// scale repaints the tree; and line boxes are quantized in device pixels
// (text.Paragraph.Scale, ADR-159), so it lays out every paragraph and text
// field again (without shaping them again); border widths are snapped to
// device pixels in layout (snapLineWidth, ADR-273), so it maps the layout
// styles of bordered boxes again and assembles again the paragraphs whose
// inline elements have borders.
func (t *Tree) SetScale(scale float32) {
	if !(scale > 0) || math.IsInf(float64(scale), 0) {
		scale = 1
	}
	if scale == t.scale {
		return
	}
	t.scale = scale
	t.rescaleText()
	t.dirty()
}

// rescaleText quantizes the line boxes of every paragraph and text field
// for the tree's scale and queues their boxes for layout.
func (t *Tree) rescaleText() { t.eachTextBox(t.rescaleBox) }

// reshapeText shapes the text of every paragraph and text field again
// and queues their boxes for layout, and draws every canvas: the fonts
// resolve the same styles to other faces (the desktop's families changed,
// fonts.go).
func (t *Tree) reshapeText() {
	t.fontsGen++ // SVG documents lay their text out again (svgOptions)
	t.eachTextBox(func(b *Box) {
		if p := b.para; p != nil {
			p.reshape(t, b)
		}
		if f := b.fld; f != nil {
			f.reshape()
		}
		if b.med != nil && b.med.cnv != nil {
			b.med.cnv.fontsChanged()
		}
	})
}

// eachTextBox calls f with every box of the tree and their anonymous
// boxes, the boxes that hold paragraphs and text fields.
func (t *Tree) eachTextBox(f func(b *Box)) {
	if t.root == nil {
		return
	}
	var walk func(el *Element)
	walk = func(el *Element) {
		if b := el.box; b != nil {
			f(b)
			for _, a := range b.anon {
				f(a)
			}
		}
		for _, c := range el.children {
			walk(c)
		}
	}
	walk(t.root)
}

// rescaleBox quantizes the line boxes of box b's paragraph or text field
// for the tree's scale, and queues b for remapping when it has borders.
func (t *Tree) rescaleBox(b *Box) {
	if cs := b.cs; cs != nil && hasBorderWidth(cs) {
		b.queueRemap() // its layout style has the widths snapped at the old scale
	}
	if p := b.para; p != nil {
		p.rescale(t, b)
	}
	if f := b.fld; f != nil {
		f.rescale()
	}
}

// restyleAll queues every primitive for the style phase.
func (t *Tree) restyleAll() {
	t.dirty()
	t.markAllStyle(false)
}

// markAllStyle queues every primitive for the style phase, compiling its
// classes again first when recompile is set (a new parser).
func (t *Tree) markAllStyle(recompile bool) {
	if t.root == nil {
		return
	}
	t.restyles++
	var walk func(el *Element)
	walk = func(el *Element) {
		if el.kind == elemPrimitive {
			if recompile {
				el.box.classesDirty = true
			}
			t.markStyle(el)
		}
		for _, c := range el.children {
			walk(c)
		}
	}
	walk(t.root)
}

// Frame runs the pipeline (ARCHITECTURE section 8) up to paint: the
// passive effects of a previous frame that were not flushed, state and
// Value updates and posted functions, Build (components marked
// needsBuild, in tree order), Style (dirty primitives; inherited changes
// propagate), box structure and paragraphs, Layout (dirty boxes), the
// layout effects and Paint. When the only work is repainting (Values read
// by paint-phase deferred props changed), the phases before paint are
// skipped. It returns the display list of the whole tree, in logical
// pixels, and whether it changed since the previous Frame (when nothing
// was dirty the previous list is returned). The passive effects of the
// frame wait for FlushEffects.
func (t *Tree) Frame() (dl *gfx.DisplayList, changed bool) {
	t.inFrame = true
	if t.ins != nil {
		t.ins.prof.begin() // the frame profile (instrument_prof.go)
	}
	defer t.afterFrame()
	t.asked = false
	// Caret reveals wait for the layout of the frame (field.go), also those
	// of the passive effects, posted functions and scroll handlers that run
	// first: the build applies their updates.
	t.frev.hold = true
	t.FlushEffects()
	t.phase(PhaseBuild)
	t.ApplyUpdates()
	// The scroll events of the offsets changed since the previous frame
	// (the DOM's scroll steps, before the frame's build).
	if t.fireScrollEvents() {
		t.ApplyUpdates()
	}
	t.syncTouch() // touchsel.go
	if !t.changed && !t.repaint && t.lastDL != nil {
		// Nothing to build or lay out. The layout effects of builds that
		// changed nothing (a Mount of the same content) run, then the caret
		// reveals held above or asked for by those effects, with the
		// current layout. The frame stays idle unless a reveal scrolls a
		// field or the effects left work (ElementRef.Focus), which it does
		// now: a paint pass, or the whole frame, whose layout the reveals
		// then wait for.
		t.commitLayout()
		t.lostWork() // after the layout effects (focus.go)
		if !t.changed {
			t.runReveals()
			if !t.repaint {
				return t.lastDL, false
			}
		}
	}
	t.frame++
	t.frameStart = t.frame
	t.stats.Frames++
	// A frame that builds, restyles or lays out places the boxes whose
	// place can have changed (place.go); either kind records again only the
	// layers that changed (layer.go, record.go).
	full := t.changed || t.lastDL == nil
	t.flt.published = nil
	for again := false; ; again = true {
		if full {
			t.phase(PhaseBuild)
			t.buildPhase()
			if len(t.devLabels) > 0 {
				t.checkLabels()
			}
			if len(t.devIDs) > 0 {
				t.checkIDs()
			}
			t.phase(PhaseStyle)
			t.stylePhase()
			if t.dirRebuild {
				// A dir="auto" element resolved other than what the
				// UseDirection readers below it read (direction.go): they
				// build again before anything is laid out.
				t.dirRebuild = false
				t.phase(PhaseBuild)
				t.buildPhase()
				t.phase(PhaseStyle)
				t.stylePhase()
			}
			if t.presencePhase() {
				t.stylePhase() // the structural variants of the siblings
			}
			if t.focusPending() {
				// Focus fix-up, AutoFocus and scope restoration need the new
				// styles; the states they change are styled now.
				t.focusWork()
				t.stylePhase()
			}
			t.phase(PhaseLayout)
			t.boxPhase()
			t.layoutPhase()
		}
		t.commitLayout()
		// A focus lost inside a containing scope comes back once the layout
		// effects had their chance to focus (focus.go), before paint.
		t.lostWork()
		if len(t.styleQ) > 0 || len(t.boxQ) > 0 {
			// A layout effect moved the focus (ElementRef.Focus), or the
			// lost focus came back: style and lay out again before
			// painting.
			t.phase(PhaseStyle)
			t.stylePhase()
			t.fixFocus()
			t.stylePhase()
			t.phase(PhaseLayout)
			t.boxPhase()
			t.layoutPhase()
			full = true
		}
		t.phase(PhaseLayout)
		full = t.scrollPhase(full)
		t.revealFields()
		if devStateEnabled {
			full = t.devFrame(full) // tela dev: scroll offsets of the saved state
		}
		if full {
			t.syncSizes()        // UseSize (bounds.go): paint-phase readers see it now
			t.syncTextureSizes() // OnResize (texture_tree.go): what it submits is painted now
			t.checkSel()         // the static selection follows the tree (textsel.go)
		}
		t.phase(PhasePaint)
		if len(t.tex.views) > 0 {
			// The frames of the textures (texture_tree.go); a window that
			// presents nothing takes none.
			t.bindTextures(!again && (t.wv == nil || !t.wv.paused()))
		}
		t.lastDL = t.paintPhase(full)
		if len(t.tex.views) > 0 {
			t.releaseTextures()
		}
		if t.ins != nil {
			t.ins.prof.layers += t.lay.recorded
		}
		// What the float pass published and builds read (the placement
		// after a flip) is applied before anything is shown: the frame
		// builds, styles and lays out once more, and the boxes mounted in
		// it start again from their starting style (floating.go).
		if again || !t.rebuildPublished() {
			break
		}
		t.rerun = true
		full = true
		// A new pass, as virtualRelayout's: the per-frame marks of the
		// structure phase (boxFrame, inlineFrame, sibFrame) do not take
		// what the first pass built for current, so a box whose display or
		// children the second pass changed gets its structure again.
		t.frame++
	}
	t.rerun = false
	t.changed, t.repaint = false, false
	return t.lastDL, true
}

// afterFrame ends Frame: the work that must request the next frame runs
// outside it (scroll.go's scrollAfterFrame).
func (t *Tree) afterFrame() {
	t.inFrame = false
	if t.anim.instantSeen {
		t.anim.instant, t.anim.instantSeen = false, false
	}
	t.scr.stale = false
	t.frev.hold = false
	if t.touch.again {
		t.touch.again = false
		t.requestRepaint()
	}
	if t.dirRebuild {
		// UseDirection readers marked by a late style phase: the next
		// frame builds them.
		t.dirRebuild = false
		t.dirty()
	}
	if len(t.frev.q) > 0 {
		// Reveals the frame left held (it panicked before running them):
		// the next frame.
		t.requestRepaint()
	}
	t.publishAfterFrame()
	t.boundsAfterFrame()
	t.scrollAfterFrame()
	t.animAfterFrame()
	t.floatAfterFrame()
	t.texturesAfterFrame()
	if t.lay.picWork {
		t.lay.picWork = false
		t.requestRepaint()
	}
	if t.cnv != nil {
		t.cnv.afterFrame()
	}
	if t.ins != nil {
		t.ins.prof.end()
	}
}

// buildPhase builds the components marked needsBuild in tree order,
// descending from the root along the dirtyKids marks (so a component is
// built before the components below it, also through components that
// skip their build, and effects run children first); building a
// component updates its subtree, so a descendant that was also marked is
// built once. The queue catches whatever the descent did not reach,
// shallowest first.
func (t *Tree) buildPhase() {
	if len(t.buildQ) == 0 && !t.chrome.check && !t.touch.check {
		return
	}
	t.buildLocked()
	if len(t.winQ) > 0 {
		// Windows open, change and close once the build lock is
		// released: a child window's tree builds under it (window.go).
		t.flushWindows()
	}
}

// buildLocked is the build phase under the build lock.
func (t *Tree) buildLocked() { t.withBuildLock(t.buildQueued) }

// buildQueued builds the queued components (buildLocked).
func (t *Tree) buildQueued() {
	// The builds may mount, unmount or exit overlays (overlay.go).
	defer t.syncModal()
	for len(t.buildQ) > 0 || t.chrome.check || t.touch.check {
		q := t.buildQ
		t.buildQ = nil
		if t.root != nil && t.root.dirtyKids {
			t.descend(t.root)
		}
		sortByDepth(q)
		for _, el := range q {
			if el.mounted && el.needsBuild {
				t.build(el)
			}
		}
		if len(t.buildQ) == 0 && (t.chrome.check || t.chrome.shown) {
			// The builds are done: the fallback title bar follows the
			// drag areas they mounted or unmounted (chrome.go), in this
			// frame.
			t.syncChrome()
		}
		if len(t.buildQ) == 0 && t.touch.check {
			t.applyTouch()
		}
	}
	t.gameFocus() // a view mounted or unmounted
}

// layoutPhase maps the changed layout styles and lays the tree out into
// the viewport.
func (t *Tree) layoutPhase() {
	if t.rootBox == nil {
		return
	}
	t.remapPhase()
	t.stats.Layouts++
	runs := t.engine.Runs()
	t.engine.KeepGrids = checkLayout // so the check covers small grids too
	t.engine.Compute(t.rootBox, layout.DefiniteSpace(t.viewport.W), layout.DefiniteSpace(t.viewport.H))
	t.stats.LaidOut += t.engine.Runs() - runs
	if checkLayout {
		st := t.stats
		t.checkLayoutResults()
		t.stats = st
	}
	// The extents follow in the scroll phase (or floatRelayout): the
	// programmatic scrolls of the layout effects wait for them (scroll.go).
	t.scr.stale = true
}

// CanvasColor returns the color of the window background: the root box's
// background over white (over nothing for a transparent canvas, which may
// have alpha).
func (t *Tree) CanvasColor() gfx.Color {
	c := gfx.White
	if t.transCanvas {
		c = gfx.Transparent
	}
	if t.rootBox == nil || t.rootBox.cs == nil {
		return c
	}
	bg := t.rootBox.cs.BackgroundColor.Clamp()
	if bg.A >= 1 || t.transCanvas {
		return bg
	}
	k := 1 - bg.A
	return gfx.Color{
		R: float32(bg.R*bg.A) + k,
		G: float32(bg.G*bg.A) + k,
		B: float32(bg.B*bg.A) + k,
		A: 1,
	}
}
