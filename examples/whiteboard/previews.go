//go:build !js

package main

import (
	"context"
	"sync"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// Previews are the screens with a board that never changes, for tela snapshot,
// tela check and the goldens.
var Previews = map[string]tela.Preview{
	"board": preview("/b/"+previewID, "Ana"),
	"name":  preview("/b/"+previewID, ""),
	"start": preview("/", "Ana"),
	"empty": preview("/b/"+previewEmpty, "Ana"),
	"wrong": preview("/nowhere", "Ana"),
}

const previewID, previewEmpty = "SAMPLE", "EMPTY"

func preview(path, name string) tela.Preview {
	here := &device{Name: name, Server: "https://whiteboard.example.com", Boards: []opened{{previewID, sampleTitle}, {previewEmpty, "Kitchen wall"}}}
	root := tela.C(func() tela.Node {
		// What makes a picture waits for a UseAsync, and not for a stream.
		came := tela.UseOnce(func() chan struct{} { return make(chan struct{}) })
		tela.UseAsync(func(ctx context.Context) (none struct{}, err error) {
			if path == "/b/"+previewID || path == "/b/"+previewEmpty {
				select {
				case <-came:
				case <-ctx.Done():
				}
			}
			return
		})
		seen := tela.UseOnce(func() *sync.Once { return new(sync.Once) })
		return web.WithFakes(previewDevice.Provider(here, router.Router{Initial: path, Children: routes}),
			MakeBoard.Fake(func(context.Context, NewBoard) (string, error) { return previewID, nil }),
			FindBoard.Fake(func(_ context.Context, id string) (BoardInfo, error) { return BoardInfo{previewTitle(id)}, nil }),
			Join.Fake(func(ctx context.Context, v Visit, send func(Event) error) error {
				err := send(Event{Snapshot: previewBoard(v), People: []Person{
					{ID: 2, Name: "Ben", Tone: Blue, Doing: Doing{X: 1130, Y: 292, Here: true}},
					{ID: 3, Name: "Chloe", Tone: Green, Doing: Doing{X: 640, Y: 480, Here: true}},
				}})
				if err != nil {
					return err
				}
				<-ctx.Done()
				return ctx.Err()
			}),
			Post.Fake(func(context.Context, Update) (Answer, error) {
				seen.Do(func() { close(came) }) // a client first posts when it has the board
				return Answer{}, nil
			}),
		)
	})
	return tela.Preview{Root: root, Theme: &theme}
}

func previewTitle(id string) string {
	if id == previewEmpty {
		return "Kitchen wall"
	}
	return sampleTitle
}

func previewBoard(v Visit) *Snapshot {
	s := &Snapshot{Me: Person{ID: 1, Name: v.Name, Tone: Red}, Token: "token", Title: previewTitle(v.Board)}
	if v.Board == previewID {
		s.Items = sample()
	}
	return s
}
