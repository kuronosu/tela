//go:build windows

package auto

import (
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/xinput"
)

func open(sink gamepad.Sink) gamepad.Driver { return xinput.Open(sink) }
