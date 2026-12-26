//go:build windows

package auto

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/hid"
)

type rumbles struct {
	gamepad.Driver
	ids []gamepad.ID
}

func (r *rumbles) Rumble(id gamepad.ID, _, _ float32, _ time.Duration) { r.ids = append(r.ids, id) }

func TestRumbleGoesToItsDriver(t *testing.T) {
	x, h := &rumbles{}, &rumbles{}
	b := both{x, h}
	b.Rumble(5, 1, 1, time.Second)
	b.Rumble(hid.Mark|5, 1, 1, time.Second)
	if len(x.ids) != 1 || x.ids[0] != 5 || len(h.ids) != 1 || h.ids[0] != hid.Mark|5 {
		t.Errorf("XInput's got %x, the other %x", x.ids, h.ids)
	}
}
