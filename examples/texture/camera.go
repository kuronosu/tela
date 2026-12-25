package main

import "math"

// camera is where a scene is looked at from: the zero one is where it starts.
// A scene without one (Satin) is not looked at from anywhere.
type camera struct {
	// yaw and pitch are how far it turned to the right and down, in radians.
	// Around the planet that is also where it stands, as it always looks at
	// it: a quarter of a turn of pitch is over its pole.
	yaw, pitch float64
	// near is how much larger things are, as a logarithm.
	near float64
	// along is how far it went along the mountains.
	along float64
}

// reach is how far the camera of a scene goes.
type reach struct{ yaw, up, down, far, near float64 }

var reaches = map[Scene]reach{
	Planet: {yaw: math.Inf(1), up: 1.4, down: 1.4, far: 0.7, near: 0.9},
	// The ranges are painted on a long curtain: past its ends the water would
	// show it.
	Mountains: {yaw: 1.2, up: 0.35, down: 0.15, near: 1.1},
}

// hasCamera reports whether the scene can be looked at from elsewhere.
func (s Scene) hasCamera() bool {
	_, ok := reaches[s]
	return ok
}

// turn looks to the right and down, by angles.
func (c *camera) turn(s Scene, right, down float64) {
	if s == Mountains { // what is larger goes by faster
		right, down = right/c.zoom(), down/c.zoom()
	}
	c.yaw += right
	c.pitch += down
	c.keep(s)
}

// move goes nearer, and to the right: around the planet, or along the
// mountains.
func (c *camera) move(s Scene, right, nearer float64) {
	if s == Mountains {
		c.along += 0.2 * right / c.zoom()
	} else {
		c.yaw -= right // it looks at the planet from further to the right
	}
	c.near += nearer
	c.keep(s)
}

func (c *camera) keep(s Scene) {
	r := reaches[s]
	c.yaw = min(max(c.yaw, -r.yaw), r.yaw)
	c.pitch = min(max(c.pitch, -r.up), r.down)
	c.near = min(max(c.near, -r.far), r.near)
}

// zoom is how many times larger things are.
func (c camera) zoom() float64 { return math.Exp(c.near) }

// see returns a direction of the scene as the camera sees it: to the right, up
// and toward the viewer.
func (c camera) see(v [3]float64) [3]float64 {
	sin, cos := math.Sincos(c.yaw)
	x, z := v[0]*cos+v[2]*sin, v[2]*cos-v[0]*sin
	sin, cos = math.Sincos(c.pitch)
	return [3]float64{x, v[1]*cos - z*sin, v[1]*sin + z*cos}
}
