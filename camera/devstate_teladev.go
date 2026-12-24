//go:build teladev

package camera

import "github.com/kuronosu/tela/internal/core"

// The codec of a camera for tela dev (ADR-113): a reload keeps whether it is open.
// Release builds do not have these methods.

func (c *Camera) GobEncode() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return core.DevEncode(saved{On: c.on})
}

func (c *Camera) GobDecode(b []byte) error {
	var s saved
	if err := core.DevDecode(b, &s); err != nil {
		return err
	}
	c.saved = &s
	return nil
}
