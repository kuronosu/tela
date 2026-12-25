package main

import (
	"math"
	"testing"
)

// turned are cameras that look from elsewhere: around the planet, over its pole
// and from under its rings, along their plane, near and far; and to the ends of
// the mountains.
var turned = []struct {
	s   Scene
	cam camera
}{
	{Planet, camera{yaw: 0.8, pitch: 0.2}},
	{Planet, camera{yaw: 1.6, near: 0.9}},
	{Planet, camera{yaw: -40, pitch: -1.2, near: -0.7}},
	{Planet, camera{pitch: 1.4}},
	{Planet, camera{pitch: -0.275}},
	{Mountains, camera{yaw: 1.2, pitch: -0.35}},
	{Mountains, camera{yaw: -1.2, pitch: 0.15, near: 1.1, along: 3}},
}

// TestCamera: right and down are the user's, and each scene ends somewhere.
func TestCamera(t *testing.T) {
	front := [3]float64{0, 0, 1} // of the planet, toward the viewer
	if v := (camera{}).see(front); v != front {
		t.Errorf("the first camera sees the front at %v", v)
	}
	if v := (camera{yaw: 0.1, pitch: 0.1}).see(front); v[0] <= 0 || v[1] >= 0 {
		t.Errorf("turned to the right and down, the camera sees the front at %v, not to the right and down", v)
	}
	for s, r := range reaches {
		var c camera
		c.turn(s, 1e3, 1e3)
		c.move(s, 0, 1e3)
		if want := (camera{yaw: min(1e3, r.yaw), pitch: r.down, near: r.near}); c != want {
			t.Errorf("%s: %+v, want %+v", scenes[s].name, c, want)
		}
		c.turn(s, -1e6, -1e6)
		c.move(s, 0, -1e3)
		if c.pitch != -r.up || c.near != -r.far || !math.IsInf(r.yaw, 1) && c.yaw != -r.yaw {
			t.Errorf("%s: %+v, out of %+v", scenes[s].name, c, r)
		}
	}
}
