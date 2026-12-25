package main

import (
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// How far the camera goes: for a pixel of the mouse and of the wheel, and in a
// second of a key, a stick or a trigger.
const (
	mouseTurn = 0.0025
	wheelNear = 0.003
	keyTurn   = 1.2
	keyNear   = 0.9
)

// steer moves the camera of the scene by what the user did, in the time since
// the frame before, and reports whether it moved. The arrows and the right stick
// turn it, as the mouse does; W, A, S and D, the left stick and the triggers move
// it.
func (c *controls) steer(f tela.GameFrame, dt time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.pic.scene
	if !s.hasCamera() {
		return false
	}
	cam := &c.cams[s]
	from := *cam
	m, k, pad := f.Mouse, f.Keys, f.Pad(0)
	turn, near := keyTurn*dt.Seconds(), keyNear*dt.Seconds()
	cam.turn(s,
		float64(m.MovementX)*mouseTurn+float64(k.Axis("ArrowLeft", "ArrowRight")+pad.RightX)*turn,
		float64(m.MovementY)*mouseTurn+float64(k.Axis("ArrowUp", "ArrowDown")+pad.RightY)*turn)
	cam.move(s,
		float64(k.Axis("KeyA", "KeyD")+pad.LeftX)*turn,
		float64(k.Axis("KeyS", "KeyW")-pad.LeftY+pad.RightTrigger-pad.LeftTrigger)*near-float64(m.WheelY)*wheelNear)
	return *cam != from
}

// isCameraKey reports whether steer reads the key of e.
func isCameraKey(e tela.KeyboardEvent) bool {
	switch e.Code {
	case "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "KeyW", "KeyA", "KeyS", "KeyD":
		return !e.Ctrl && !e.Alt && !e.Meta
	}
	return false
}

// grip is whether the view has the mouse, for the hint.
type grip int

const (
	free grip = iota
	held
	refused // by the system
)

func (g grip) hint() string {
	switch g {
	case held:
		return "Move the mouse to look around. Esc gives it back"
	case refused:
		return "The system keeps the mouse: use W A S D and the arrows"
	}
	return "Click to look around, or use W A S D and the arrows"
}

// useCamera gives the element with the props it returns the camera of the
// scene, and says what in reads. It is a hook. The loop (stream) reads the
// input, and waits for it while the camera rests. A still has no loop: start
// makes one, whose first Read has what happened before.
func useCamera(on bool, start func()) (in *tela.GameInput, props tela.Prop, g grip) {
	view := tela.UseElementRef()
	in = tela.UseGameInput(view)
	g, setGrip := tela.UseState(free)
	if !on {
		return in, Ref(view), g
	}
	return in, tela.MergeProps(
		Ref(view),
		TabIndex(0),
		OnClick(view.RequestPointerLock),
		OnPointerLockChange(func(locked bool) {
			if locked {
				start()
			}
			setGrip.Update(func(g grip) grip {
				switch {
				case locked:
					return held
				case g == held:
					return free
				}
				return refused
			})
		}),
		OnWheel(func(e tela.WheelEvent) {
			if view.Focused() { // else the page scrolls
				e.PreventDefault()
				start()
			}
		}),
		OnKeyDown(func(e tela.KeyboardEvent) {
			if isCameraKey(e) {
				e.PreventDefault() // a loop that reads the key does it
				start()
			}
		}),
	), g
}
