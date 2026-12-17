//go:build teladev

package audio

import "github.com/kuronosu/tela/internal/core"

// The codec of a player for tela dev (ADR-113, ADR-309): a reload keeps its
// place, whether it plays, and the volume. The next build's player loads its
// source as any other, and goes on if it is the same.
//
// Compiled only with the teladev build tag: release builds do not have
// these methods.

func (p *Player) GobEncode() ([]byte, error) {
	t := p.t.Load()
	if t == nil {
		return core.DevEncode(saved{Paused: true, Volume: p.volume})
	}
	s := t.status()
	p.mu.Lock()
	defer p.mu.Unlock()
	return core.DevEncode(saved{Source: t.src.identity(), Time: s.time, Paused: s.paused, Ended: s.ended, Volume: p.volume, Muted: p.muted})
}

func (p *Player) GobDecode(b []byte) error {
	var s saved
	if err := core.DevDecode(b, &s); err != nil {
		return err
	}
	p.saved = &s
	return nil
}
