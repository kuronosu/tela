//go:build !linux && !windows && !darwin && !js

package auto

import "github.com/kuronosu/tela/internal/gamepad"

func open(gamepad.Sink) gamepad.Driver { return nil }
