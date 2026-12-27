package audio

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/audio/system"
)

// What package video uses of the player (internal/audio/link): a video plays
// its sound on a Player, whose clock its frames follow.
//
// The init sets only what video calls before its first audio.UsePlayer, which
// reaches nothing but a Source's fields and an option. The functions that
// reach the player, its system and the decoders are set by the first player
// (linkPlayer): an app that imports this package, or package video through
// kit, and plays nothing does not link them, since the linker keeps what an
// init reaches.
func init() {
	link.With = func(src any, m *link.Maker) any {
		s := src.(Source)
		s.maker = m
		return s
	}
	link.Streamed = func(src any) bool { return src.(Source).streamed() }
	link.Live = func(src any) bool { return src.(Source).kind == sourceLive }
	link.Muted = func(muted bool) any {
		return PlayerOption(func(o *playerOptions) { o.muted = muted })
	}
}

var linkOnce sync.Once

// linkPlayer sets the functions of link that reach a player, before the
// first one is made: video uses them on the Player that UsePlayer returns.
func linkPlayer() {
	linkOnce.Do(func() {
		link.Open = func(src any, ctx context.Context, sys *system.System) (io.ReadCloser, error) {
			return src.(Source).open(ctx, sys)
		}
		link.Time = func(p any) time.Duration { return p.(*Player).Time() }
		link.Playing = func(p any) bool {
			t := p.(*Player).t.Load()
			t.mu.Lock()
			defer t.mu.Unlock()
			return t.play && !t.closed
		}
		link.Observe = func(p any, f func()) func() { return p.(*Player).observe(f) }
		link.Fail = func(p, src any, err error) {
			if t := p.(*Player).t.Load(); t.src == src.(Source) {
				t.fail(err, true)
			}
		}
		link.System = func(p any) *system.System { return p.(*Player).t.Load().sys }
	})
}
