package webaudio

const (
	// rampTime is that of a change of volume, in seconds.
	rampTime = 0.01
	// rampAhead is how long after it is asked the change begins. The thread
	// of the page asks and the one of the sound obeys, so a page that is busy
	// in between is late: a ramp that began at once would be over by then,
	// and the volume would step, which is heard as a click.
	rampAhead = 0.05
)

// ramp is the last change of volume that was asked for, in the seconds of the
// context: from before start, to after end. What an AudioParam will be worth
// at a time to come cannot be asked, so it is worked out here.
type ramp struct {
	from, to   float64
	start, end float64
}

// at returns the volume at the time t.
func (r ramp) at(t float64) float64 {
	switch {
	case t >= r.end:
		return r.to
	case t <= r.start:
		return r.from
	}
	return r.from + (r.to-r.from)*(t-r.start)/(r.end-r.start)
}
