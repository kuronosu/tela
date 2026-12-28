package main

import (
	"runtime"
	"slices"
	"testing"

	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	_ "github.com/kuronosu/tela/internal/stdfonts"
)

// TestChecks runs the checks as the app does, in a window without a screen the
// size of a phone's: a new one for each group, so -run TestChecks/kit runs one.
// What it cannot try (a camera, a keyboard on the screen) the checks skip.
func TestChecks(t *testing.T) {
	groups := []string{}
	for _, c := range checks {
		if !slices.Contains(groups, c.group) {
			groups = append(groups, c.group)
		}
	}
	for _, g := range groups {
		t.Run(g, func(t *testing.T) { runGroup(t, g) })
	}
}

// notHere are the checks that a window without a screen says nothing about.
var notHere = map[string]string{
	"motion: an animation keeps the frame pace":             "it is the computer's, busy with other tests; Tela's is in TestAnimationShowsAtEachRefresh of internal/core",
	"services: a name answers over HTTPS":                   "tests do not use the network",
	"services: what cannot be opened or shared is an error": "the desktop of the tests writes down what it is asked and looks for no file",
}

func runGroup(t *testing.T, group string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// The files of the checks go to a temporary folder, and the headless
	// backend plays the system's services.
	t.Setenv(desktop.DirEnv, t.TempDir())
	t.Cleanup(func() { _ = desktop.FlushAll() })
	b := headless.New(headless.Options{Size: platform.Size{W: 412, H: 860}, Scale: 2, RealTime: true,
		// Large text, as chosen in an iPhone: a check that counts on the lengths
		// of the scale (w-10) being of 4 pixels a step fails here first.
		Settings: platform.SystemSettings{TextScale: 23.0 / 17}})
	h, err := core.NewHost(b, core.Options{Config: core.Config{Dev: true, RootClass: App.RootClass}, Root: App.Root})
	if err != nil {
		t.Fatal(err)
	}
	b.SetLocation(platform.Location{Latitude: 51.48, Accuracy: 20})
	defer h.Tree().ReceivePosts()()
	setModel.Store(nil) // the last group's
	r := newRunner(func() *core.Host { return h })
	// The first video, which loads the decoders of the system, took over 8 s on
	// GitHub's Windows with other packages beside it.
	r.patience = 4
	r.report = func(res result) {
		switch res.how {
		case failed:
			t.Errorf("%s: %q", res.check, res.lines)
		default:
			t.Logf("%s %s %q (%v)", res.how, res.check, res.lines, res.took)
		}
	}
	go func() {
		defer b.Quit()
		r.waitReady()
		h.Between(func() { h.HandleEvent(h.Window(), platform.FocusEvent{Focused: true}) })
		r.run(func(c check) bool { return !c.hand && c.group == group && notHere[c.String()] == "" })
	}()
	if err := b.Run(h); err != nil {
		t.Fatal(err)
	}
	h.End()
}
