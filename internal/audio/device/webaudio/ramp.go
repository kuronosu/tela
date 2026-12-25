package webaudio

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
