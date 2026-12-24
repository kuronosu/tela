package core

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// TestKeepAwakeFailsLater: a system that answers late that it cannot tells
// every caller, whose release then does nothing, and is asked again by the next.
func TestKeepAwakeFailsLater(t *testing.T) {
	x := newWinHarness(t, Options{Root: Component(func() Node { return div() })})
	d := Desktop{x.h}
	var told []string
	hold := func(name string) func() {
		t.Helper()
		release, err := d.KeepAwake(func(err error) {
			if !errors.Is(err, platform.ErrUnsupported) {
				t.Error(err)
			}
			told = append(told, name)
		})
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	one, two := hold("one"), hold("two")
	hold("gone")()
	x.b.FailAwake(platform.ErrUnsupported)
	x.drain()
	if len(told) != 2 || told[0] != "one" || told[1] != "two" {
		t.Errorf("told %v", told)
	}
	three := hold("three")
	one()
	two()
	if !x.b.KeptAwake() {
		t.Error("a release after the failure ends another's")
	}
	three()
	x.b.FailAwake(platform.ErrUnsupported)
	x.drain()
	if x.b.KeptAwake() || len(told) != 2 {
		t.Errorf("kept %v, told %v", x.b.KeptAwake(), told)
	}
}
