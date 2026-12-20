package audio

import (
	"context"
	"io"
	"time"

	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/audio/system"
)

// What package video uses of the player (internal/audio/link): a video plays
// its sound on a Player, whose clock its frames follow.
func init() {
	link.With = func(src any, m *link.Maker) any {
		s := src.(Source)
		s.maker = m
		return s
	}
	link.Open = func(src any, ctx context.Context, sys *system.System) (io.ReadCloser, error) {
		return src.(Source).open(ctx, sys)
	}
	link.Streamed = func(src any) bool { return src.(Source).kind == sourceStream }
	link.Time = func(p any) time.Duration { return p.(*Player).Time() }
	link.Playing = func(p any) bool {
		t := p.(*Player).t.Load()
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.play && !t.closed
	}
	link.Observe = func(p any, f func()) func() { return p.(*Player).observe(f) }
	link.System = func(p any) *system.System { return p.(*Player).t.Load().sys }
	link.Muted = func(muted bool) any {
		return PlayerOption(func(o *playerOptions) { o.muted = muted })
	}
}
