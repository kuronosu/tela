//go:build linux && !android

package auto

import (
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/evdev"
)

func open(sink gamepad.Sink) gamepad.Driver { return evdev.Open(sink) }
