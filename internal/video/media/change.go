package media

import "fmt"

// changing is the decoder of a track whose packets may be of others
// (Packet.Config): one for each part of it.
type changing struct {
	track Track
	// d is that of now, nil for none: before the first key frame of a part
	// (wait), and in one that nothing decodes.
	d    Decoder
	now  *Track // of the part, nil for track
	wait bool
}

func (c *changing) Decode(p Packet) (frames []Frame, err error) {
	if p.Config != c.now {
		if c.d != nil {
			// What fails at the end of a part does not stop the next one.
			frames, _ = c.d.Flush()
			c.d.Close()
			c.d = nil
		}
		c.now, c.wait = p.Config, true
	}
	if c.wait && p.Key {
		c.wait = false
		t := c.track
		if c.now != nil {
			t = *c.now
		}
		if c.d, err = decoderFor(t); err != nil {
			c.d = nil
			if t.Codec == CodecUnknown {
				err = ErrUnsupported
			}
			return frames, fmt.Errorf("the video goes on in %s: %w", t.CodecName, err)
		}
	}
	if c.d == nil {
		return frames, nil
	}
	if frames == nil {
		return c.d.Decode(p)
	}
	more, err := c.d.Decode(p)
	return append(frames, more...), err
}

func (c *changing) Flush() ([]Frame, error) {
	if c.d == nil {
		return nil, nil
	}
	return c.d.Flush()
}

func (c *changing) Reset() {
	if c.d == nil {
		c.wait = true
		return
	}
	c.d.Reset()
}

func (c *changing) Close() error {
	if c.d == nil {
		return nil
	}
	return c.d.Close()
}
