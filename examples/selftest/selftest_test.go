package main

import (
	"runtime"
	"slices"
	"testing"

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

func runGroup(t *testing.T, group string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	b := headless.New(headless.Options{Size: platform.Size{W: 412, H: 860}, Scale: 2, RealTime: true})
	h, err := core.NewHost(b, core.Options{Root: App.Root, RootClass: App.RootClass})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Tree().ReceivePosts()()
	setModel.Store(nil) // the last group's
	r := newRunner(func() *core.Host { return h })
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
		r.run(func(c check) bool { return !c.hand && c.group == group })
	}()
	if err := b.Run(h); err != nil {
		t.Fatal(err)
	}
	h.End()
}
