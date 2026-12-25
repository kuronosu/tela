//go:build js

package auto

import (
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/webpad"
)

func open(sink gamepad.Sink) gamepad.Driver { return webpad.Open(sink) }
