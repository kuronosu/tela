//go:build darwin && !ios

package auto

import (
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/gamecontroller"
)

func open(sink gamepad.Sink) gamepad.Driver { return gamecontroller.Open(sink) }
