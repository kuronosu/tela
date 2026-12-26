//go:build windows

package auto

import (
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/hid"
	"github.com/kuronosu/tela/internal/gamepad/xinput"
)

// open returns XInput's driver and the one of the pads that XInput does not know
// (ADR-427).
func open(sink gamepad.Sink) gamepad.Driver {
	x, h := xinput.Open(sink), hid.Open(sink)
	switch {
	case h == nil:
		return x
	case x == nil:
		return h
	}
	return both{x, h}
}

type both struct{ xinput, hid gamepad.Driver }

func (b both) SetActive(active bool) {
	b.xinput.SetActive(active)
	b.hid.SetActive(active)
}

func (b both) Rumble(id gamepad.ID, low, high float32, d time.Duration) {
	if id&hid.Mark != 0 {
		b.hid.Rumble(id, low, high, d)
	} else {
		b.xinput.Rumble(id, low, high, d)
	}
}

func (b both) Close() {
	b.xinput.Close()
	b.hid.Close()
}
