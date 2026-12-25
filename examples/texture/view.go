package main

import (
	"cmp"
	"fmt"
	"runtime"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Demo is the window's content: the scene, and the controls beside it. How the
// scene gets into its texture is in frames.go.
type Demo struct {
	// Scene, Percent and Size are what the selectors start at: the scene, the
	// size of its frames (0 is startPercent, of the size they are shown at) and the
	// size of the card ("" is Medium).
	Scene   Scene
	Percent int
	Size    CardSize
	// At is where the scene's clock starts.
	At time.Duration
	// Paused starts it paused.
	Paused bool
	// Still draws the scene At in software, inside the frame that shows it,
	// and starts no loop until Play or the camera turns: for snapshots.
	Still bool
}

// CardSize is how wide the card is.
type CardSize string

const (
	Small  CardSize = "small"
	Medium CardSize = "medium"
	Full   CardSize = "full"
)

// cardWidths are the classes of the sizes. The scene is never taller than the
// window: it is 16:9, so its height bounds its width, less the window's margins
// (2rem) and the card's borders.
var cardWidths = map[CardSize]string{
	Small:  "max-w-[min(28rem,calc((100vh-2rem)*16/9))]",
	Medium: "max-w-[min(48rem,calc((100vh-2rem)*16/9))]",
	Full:   "max-w-[calc((100vh-2rem)*16/9)]",
}

// percents are the sizes of the frames to choose from.
var percents = []int{25, 50, 75, 100, 200}

// startPercent is what Percent is by default: a browser has one thread, and no
// GPU for the scene.
func startPercent() int {
	if runtime.GOOS == "js" {
		return 25
	}
	return 100
}

func (d Demo) Build() tela.Node {
	tex := tela.UseTexture()
	// With reduced motion too the scene starts as a still.
	still, setStill := tela.UseState(tela.UseReducedMotion() || d.Still)
	paused, setPaused := tela.UseState(d.Paused || still)
	speed, setSpeed := tela.UseState(1.0)
	mode, setMode := tela.UseState(Auto)
	scene, setScene := tela.UseState(d.Scene)
	percent, setPercent := tela.UseState(cmp.Or(d.Percent, startPercent()))
	size, setSize := tela.UseState(cmp.Or(d.Size, Medium))
	pic := picture{scene, percent}
	ctl := tela.UseOnce(func() *controls { return newControls(d.At, pic) })
	in, camera, grip := useCamera(ctl, scene.hasCamera(), func() { setStill.Set(false) })
	status := useFrames(tex, in, ctl, d, choice{pic: pic, mode: mode, paused: paused, speed: speed, still: still})
	hint := tela.UseElementRef()

	play := func() {
		setStill.Set(false)
		setPaused.Update(func(p bool) bool { return !p })
	}
	// A window under 640 px, which a tiling window manager can give, has the
	// controls under the scene, and scrolls.
	return Div(Class("flex h-screen items-stretch gap-4 overflow-hidden bg-background p-4 max-[640px]:flex-col max-[640px]:overflow-y-auto"),
		// The scene: the texture is an element like any other, which the card
		// around it clips.
		Div(Class("flex min-w-0 flex-1 items-center justify-center max-[640px]:flex-none"),
			Div(Class("w-full", cardWidths[size]),
				Div(Class("relative overflow-hidden rounded-3xl border border-border bg-black shadow-2xl"),
					Texture(tex, Class("peer block aspect-video w-full outline-none"), AriaLabel(scenes[scene].about),
						camera, If(scene.hasCamera(), AriaDescribedBy(hint))),
					// The focus ring, which the scene would cover.
					Div(Class("pointer-events-none absolute inset-0 rounded-3xl peer-focus-visible:ring-[3px] peer-focus-visible:ring-inset peer-focus-visible:ring-ring")),
					Div(Class("absolute left-4 top-4 rounded-full bg-black/60 px-3 py-1 text-xs font-medium text-white/85 tabular-nums"),
						TextFn(func() string { return status.Get().badge() })),
					If(scene.hasCamera(), Div(Class("pointer-events-none absolute inset-x-4 bottom-4 flex justify-center"),
						Div(Ref(hint), AriaLive("polite"), Class("rounded-2xl bg-black/60 px-3 py-1 text-center text-xs font-medium text-white/85"),
							Text(grip.hint()))))))),
		// The controls, and under them what the frames are like.
		Div(Class("flex w-88 shrink-0 flex-col overflow-hidden rounded-3xl border border-border bg-card text-sm text-card-foreground max-[640px]:w-full"),
			Div(Class("flex shrink-0 flex-col gap-4 p-5"),
				Div(Class("flex items-center gap-3"),
					kit.Button{Class: "w-20", OnClick: play, Text: either(paused, "Play", "Pause")},
					kit.Slider{Class: "flex-1", Value: &speed, OnValueChange: setSpeed.Set, Min: 0.25, Max: 4, Step: 0.25,
						AriaLabel: "Speed", FormatValue: times},
					Span(Class("w-12 text-right tabular-nums"), Text(times(speed)))),
				field("Scene", kit.ToggleGroup[Scene]{Variant: kit.Outline, Value: &scene, OnValueChange: setScene.Set, AriaLabel: "Scene",
					DisallowEmptySelection: true, Items: sceneItems()}),
				Div(Class("flex flex-wrap gap-4"),
					field("Size", kit.ToggleGroup[CardSize]{Variant: kit.Outline, Value: &size, OnValueChange: setSize.Set, AriaLabel: "Size",
						DisallowEmptySelection: true, Items: cardSizeItems}),
					field("Resolution", kit.Select[int]{Class: "w-24", Value: &percent, OnValueChange: setPercent.Set, AriaLabel: "Resolution",
						Items: percentItems(), Props: TestID("resolution")})),
				field("Drawn by", kit.ToggleGroup[Mode]{Variant: kit.Outline, Value: &mode, OnValueChange: setMode.Set, AriaLabel: "Drawn by",
					Items: modeItems})),
			Div(Class("flex min-h-0 flex-1 flex-col gap-3 overflow-hidden border-t border-border p-5 text-xs"),
				statusRow(status, "Tela draws on", func(s Status) string { return s.Device }),
				statusRow(status, "The scene on", Status.painter),
				statusRow(status, "Frames", Status.frames))))
}

// field is a control under its label.
func field(label string, control tela.Node) tela.Node {
	return Div(Class("flex flex-col gap-1.5"), Div(Class("text-xs text-muted-foreground"), Text(label)), control)
}

// statusRow is one line about the frames. Its value is read in a TextFn, so
// that new numbers build nothing.
func statusRow(status *tela.Value[Status], label string, value func(Status) string) tela.Node {
	return Div(
		Div(Class("text-muted-foreground"), Text(label)),
		Div(Class("tabular-nums wrap-break-word"), TextFn(func() string { return value(status.Get()) })))
}

var cardSizeItems = []kit.ToggleGroupItem[CardSize]{
	{Value: Small, Label: "Small"}, {Value: Medium, Label: "Medium"}, {Value: Full, Label: "Full"},
}

var modeItems = []kit.ToggleGroupItem[Mode]{
	{Value: Auto, Label: "Same GPU"}, {Value: Other, Label: "Another GPU"}, {Value: Software, Label: "Software"},
}

// either returns a when cond holds, else b.
func either(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func sceneItems() (out []kit.ToggleGroupItem[Scene]) {
	for i, s := range scenes {
		out = append(out, kit.ToggleGroupItem[Scene]{Value: Scene(i), Label: s.name})
	}
	return out
}

func percentItems() (out []kit.SelectItem[int]) {
	for _, p := range percents {
		out = append(out, kit.SelectItem[int]{Value: p, Label: fmt.Sprintf("%d%%", p)})
	}
	return out
}

// times writes a speed: 1.5×.
func times(v float64) string { return fmt.Sprintf("%g×", v) }
