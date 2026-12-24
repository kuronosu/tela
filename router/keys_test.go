package router

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/platform"
)

func TestBrowserKeysGoBackAndForward(t *testing.T) {
	for _, fl := range []platform.Flavor{platform.FlavorMac, platform.FlavorLinux, platform.FlavorWindows} {
		for _, c := range []struct {
			e    tela.KeyboardEvent
			want int
		}{
			{tela.KeyboardEvent{Key: tela.KeyBrowserBack}, -1},
			{tela.KeyboardEvent{Key: tela.KeyBrowserForward}, 1},
			{tela.KeyboardEvent{Key: tela.KeyBrowserBack, Shift: true}, 0},
			{tela.KeyboardEvent{Key: tela.KeyBrowserBack, Ctrl: true}, 0},
		} {
			if got := keyDelta(fl, c.e); got != c.want {
				t.Errorf("flavor %v, %+v: %d, want %d", fl, c.e, got, c.want)
			}
		}
	}
}
