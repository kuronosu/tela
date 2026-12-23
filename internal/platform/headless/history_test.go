package headless

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestHistory(t *testing.T) {
	b := New(Options{History: "/a"})
	h := b.FakeHistory()
	var got []platform.HistoryEvent
	step := func() {
		b.Drain(platform.HandlerFunc(func(w platform.Window, e platform.Event) {
			if he, ok := e.(platform.HistoryEvent); ok {
				if w != nil {
					t.Error("HistoryEvent with a window")
				}
				got = append(got, he)
			}
		}))
	}
	check := func(want []string, index int, events ...platform.HistoryEvent) {
		t.Helper()
		step()
		es, i := h.Entries()
		if !slices.Equal(es, want) || i != index || !slices.Equal(got, events) {
			t.Errorf("entries %q at %d, events %v; want %q at %d, %v", es, i, got, want, index, events)
		}
		got = nil
	}
	h.Push("/b")
	h.Push("/c")
	check([]string{"/a", "/b", "/c"}, 2)
	h.Go(-2)
	check([]string{"/a", "/b", "/c"}, 0, platform.HistoryEvent{Location: "/a", Index: 0})
	h.Go(-1) // never out of the app
	check([]string{"/a", "/b", "/c"}, 0)
	h.Go(1)
	h.Push("/d") // after the move
	check([]string{"/a", "/b", "/d"}, 2, platform.HistoryEvent{Location: "/b", Index: 1})
	h.Replace("/e")
	check([]string{"/a", "/b", "/e"}, 2)
	h.Visit("/e#x")
	check([]string{"/a", "/b", "/e", "/e#x"}, 3, platform.HistoryEvent{Location: "/e#x", Index: 3})
	h.SetBase("/site")
	if got := h.Href("/a"); got != "/site/a" {
		t.Errorf("Href = %q", got)
	}
	if New(Options{}).History() != nil {
		t.Error("a backend without Options.History has one")
	}
}
