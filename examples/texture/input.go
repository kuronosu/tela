package main

import (
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// How far the camera goes: for a pixel of the mouse and of the wheel, in a
// second of a key, and at least for a key that is let go at once.
const (
	mouseTurn = 0.0025
	wheelNear = 0.003
	keyTurn   = 1.2
	keyNear   = 0.9
	keyLeast  = 0.05 // seconds
)

// cameraKeys are the keys of the camera, by their place on the keyboard: the
// arrows turn it, as the mouse does, and W A S D move it.
var cameraKeys = [...]struct {
	code        tela.KeyCode
	right, down float64 // turned
	along, near float64 // moved
}{
	{code: tela.CodeArrowLeft, right: -keyTurn},
	{code: tela.CodeArrowRight, right: keyTurn},
	{code: tela.CodeArrowUp, down: -keyTurn},
	{code: tela.CodeArrowDown, down: keyTurn},
	{code: tela.CodeKeyA, along: -keyTurn},
	{code: tela.CodeKeyD, along: keyTurn},
	{code: tela.CodeKeyW, near: keyNear},
	{code: tela.CodeKeyS, near: -keyNear},
}

func isCameraKey(e tela.KeyboardEvent) bool {
	for _, k := range cameraKeys {
		if e.Code == k.code {
			return !e.Ctrl && !e.Alt && !e.Meta
		}
	}
	return false
}

// steer moves the camera of the scene by what the user did, in the time since
// the frame before, and reports whether it moved.
func (c *controls) steer(f tela.GameFrame, dt time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.pic.scene
	if !s.hasCamera() {
		return false
	}
	cam := &c.cams[s]
	from := *cam
	if c.locked { // else the pointer only passes over the view
		cam.turn(s, float64(f.MouseX)*mouseTurn, float64(f.MouseY)*mouseTurn)
	}
	cam.move(s, 0, -float64(f.WheelY)*wheelNear)
	for i, k := range cameraKeys {
		sec := 0.0
		if f.Pressed(k.code) {
			c.held[i], sec = true, keyLeast
		}
		if c.held[i] = c.held[i] && f.Down(k.code); c.held[i] {
			sec += dt.Seconds()
		}
		cam.turn(s, k.right*sec, k.down*sec)
		cam.move(s, k.along*sec, k.near*sec)
	}
	return *cam != from
}

// lock says whether the view has the mouse. Without it the keys that are down
// do nothing until they are pressed again.
func (c *controls) lock(locked bool) {
	c.mu.Lock()
	c.locked = locked
	if !locked {
		clear(c.held[:])
	}
	c.mu.Unlock()
	c.changed()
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
// input once a frame; while it sleeps, the handlers here wake it, and start
// tells that there is input.
func useCamera(ctl *controls, on bool, start func()) (in *tela.GameInput, props tela.Prop, g grip) {
	view := tela.UseElementRef()
	in = tela.UseGameInput(view)
	g, setGrip := tela.UseState(free)
	if !on {
		return in, Ref(view), g
	}
	wake := func() {
		start()
		ctl.changed()
	}
	return in, tela.MergeProps(
		Ref(view),
		TabIndex(0),
		OnClick(view.RequestPointerLock),
		OnPointerLockChange(func(locked bool) {
			if locked {
				in.Read() // what the pointer did over the view before is not for the camera
			}
			ctl.lock(locked)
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
		OnBlur(view.ExitPointerLock), // with Tab
		OnPointerMove(func() {
			if view.PointerLocked() {
				wake()
			}
		}),
		OnWheel(func(e tela.WheelEvent) {
			if view.Focused() { // else the page scrolls
				e.PreventDefault()
				wake()
			}
		}),
		OnKeyDown(func(e tela.KeyboardEvent) {
			if isCameraKey(e) {
				e.PreventDefault()
				wake()
			}
		}),
	), g
}
