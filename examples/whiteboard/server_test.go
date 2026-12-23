//go:build !js

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/web"
)

// testServer is the app's server, which can be cut off.
type testServer struct {
	*httptest.Server
	down atomic.Bool
}

func serve(t *testing.T) *testServer {
	t.Helper()
	s, h := &testServer{}, web.Handler()
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	}))
	must(t, web.SetServer(s.URL))
	t.Cleanup(func() {
		web.SetServer("")
		s.CloseClientConnections()
		s.Close()
	})
	return s
}

// connect runs a client until the test ends.
func connect(t *testing.T, board, name string) *Client {
	t.Helper()
	c := newClient(board, name)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); c.run(ctx) }()
	t.Cleanup(func() { cancel(); <-ended })
	return c
}

// waitFor asks again until something is so. A loaded computer may take long.
func waitFor(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !so(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("after a minute, still not: %s", what)
		}
	}
}

func online(c *Client) func() bool { return func() bool { return c.State().Phase == Online } }

// agree waits until the clients and the board have the same.
func agree(t *testing.T, h *hub, id string, clients ...*Client) {
	t.Helper()
	all := func(so func(*Client) bool) bool {
		return !slices.ContainsFunc(clients, func(c *Client) bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return !so(c)
		})
	}
	// First that nobody has anything to send: a change of the last one is news
	// for the others. The board does not change any more then.
	waitFor(t, "every change is confirmed", func() bool {
		return all(func(c *Client) bool { return c.state.Phase == Online && len(c.pending) == 0 })
	})
	var r *room
	waitFor(t, "everyone has the last change", func() bool {
		if r = roomOf(h, id); r == nil {
			return false // everybody was cut off, and nobody is back
		}
		r.mu.Lock()
		seq := r.seq
		r.mu.Unlock()
		return all(func(c *Client) bool { return c.state.Phase == Online && c.seq == seq })
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	want := contents(r.doc)
	for i, c := range clients {
		c.mu.Lock()
		if c.view.Title != r.doc.Title || !reflect.DeepEqual(contents(c.view), want) || !reflect.DeepEqual(contents(c.confirmed), want) {
			t.Errorf("client %d shows %d items and the board has %d", i, len(c.view.items), len(want))
		}
		c.mu.Unlock()
	}
}

// roomOf returns the open room of a board, nil for none.
func roomOf(h *hub, id string) *room {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rooms[id]
}

// act does something that a person might, by chance.
func act(c *Client, by *mathrand.Rand) error {
	items := c.Items()
	if len(items) == 0 {
		_, err := c.AddItem(note("", "first"))
		return err
	}
	it := *items[by.IntN(len(items))]
	place := func() float64 { return float64(by.IntN(20000))/10 - 1000 }
	switch by.IntN(12) {
	case 0, 1:
		_, err := c.AddItem(Item{Kind: KindRect, X: place(), Y: place(), W: 40, H: 30})
		return err
	case 2:
		return c.Do(remove(it.ID))
	case 3:
		it.Text = fmt.Sprint("text ", by.IntN(100))
		return c.DoMore(set(SetText, it))
	case 4:
		it.Tone, it.Z = Tone(by.IntN(int(tones))), place()
		return c.Do(set(SetTone|SetZ, it))
	case 5:
		return c.Undo()
	case 6:
		return c.Redo()
	case 7:
		c.Begin(Item{Kind: KindPen, X: place(), Y: place()})
		for range by.IntN(30) {
			c.Extend(place(), place())
		}
		_, err := c.Finish()
		return err
	case 8:
		return c.Do(Op{Do: Rename, Item: Item{Text: fmt.Sprint("Board ", by.IntN(100))}})
	case 9:
		c.Point(place(), place())
		return nil
	default:
		other := items[by.IntN(len(items))].ID
		c.Drag([]string{it.ID, other}, it.Box(), Box{place(), place(), it.W, it.H})
		return c.Drop()
	}
}

// People who do anything at the same time, over connections that are lost and a
// server that starts again, end up with the same board.
func TestConverge(t *testing.T) {
	for seed := range uint64(3) {
		t.Run(fmt.Sprint("seed", seed), func(t *testing.T) {
			dir := t.TempDir()
			var h atomic.Pointer[hub]
			h.Store(freshBoards(t, dir))
			boards = h.Load // freshBoards puts the old one back
			id := newBoard(t, h.Load(), new(note("a", "one")), new(note("b", "two")))
			server := serve(t)
			clients := []*Client{connect(t, id, "Ana"), connect(t, id, "Ben"), connect(t, id, "Chloe")}
			for _, c := range clients {
				waitFor(t, "the client is online", online(c))
			}
			// Each has its own numbers, and all act at once.
			burst := func(round uint64) {
				done := make(chan error)
				for i, c := range clients {
					by := mathrand.New(mathrand.NewPCG(seed, 10*round+uint64(i)))
					go func() {
						var err error
						for n := 0; n < 120 && err == nil; n++ {
							err = act(c, by)
							if by.IntN(4) == 0 {
								time.Sleep(time.Duration(by.IntN(3)) * time.Millisecond)
							}
						}
						done <- err
					}()
				}
				if round == 1 {
					server.CloseClientConnections() // in the middle of it
				}
				for range clients {
					if err := <-done; err != nil {
						t.Error(err)
					}
				}
			}
			burst(0)
			agree(t, h.Load(), id, clients...)
			burst(1)
			agree(t, h.Load(), id, clients...)

			// The server stops, once the board is saved, and another one starts.
			server.down.Store(true)
			server.CloseClientConnections()
			waitFor(t, "the board is let go", func() bool { return roomOf(h.Load(), id) == nil })
			burst(2) // without a server
			h.Store(newHub(openStore(dir)))
			server.down.Store(false)
			for _, c := range clients {
				waitFor(t, "the client is back", online(c))
			}
			agree(t, h.Load(), id, clients...)
			if n := clients[0].State().Refusals; n != 0 {
				t.Errorf("%d changes were refused", n)
			}
		})
	}
}

// Two people, over HTTP: each sees where the other points, a line before it is
// finished, and that they leave.
func TestLive(t *testing.T) {
	h := freshBoards(t, "")
	id := newBoard(t, h)
	serve(t)
	ana := connect(t, id, "Ana")
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	ben := newClient(id, "Ben")
	go ben.run(ctx)
	waitFor(t, "both are there", func() bool { return len(ana.Others()) == 1 && len(ben.Others()) == 1 })
	if o := ana.Others()[0]; o.Name != "Ben" || o.Tone != ben.State().Tone || o.Tone == ana.State().Tone {
		t.Errorf("Ana sees %+v", o)
	}
	ben.Point(12, 34)
	waitFor(t, "Ana sees where Ben points", func() bool { o := ana.Others()[0]; return o.Here && o.X == 12 && o.Y == 34 })
	ben.Begin(Item{Kind: KindPen})
	for i := range 100 {
		ben.Extend(float64(i+1), 0)
		if i == 50 {
			waitFor(t, "Ana sees half of the line", func() bool {
				items := ana.Items()
				return len(items) == 1 && items[0].Points.Len() == 52
			})
		}
	}
	waitFor(t, "Ana sees all of it", func() bool { return ana.Items()[0].Points.Len() == 101 })
	if len(ana.view.items) != 0 {
		t.Error("it is on the board before it is finished")
	}
	line, err := ben.Finish()
	must(t, err)
	waitFor(t, "it is on the board", func() bool { return ana.Item(line) != nil })
	leave()
	waitFor(t, "Ben is gone", func() bool { return len(ana.Others()) == 0 })
}

// What a client may not do ends in a State that says why.
func TestJoinRefused(t *testing.T) {
	freshBoards(t, "")
	serve(t)
	c := connect(t, newBoardID, "Ana")
	waitFor(t, "it failed", func() bool { return c.State().Phase == Failed })
	if s := c.State(); s.Err != errNoBoard.Message {
		t.Errorf("%+v", s)
	}
	for name, v := range map[string]Visit{
		"no name":    {Board: newBoardID, Name: " ", Session: rand.Text()},
		"long name":  {Board: newBoardID, Name: strings.Repeat("x", maxName+1), Session: rand.Text()},
		"no session": {Board: newBoardID, Name: "Ana", Session: "1"},
	} {
		for _, err := range Join.Call(t.Context(), v) {
			if !errors.Is(err, web.Invalid) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

func TestMakeBoards(t *testing.T) {
	h := freshBoards(t, "")
	serve(t)
	id, err := MakeBoard.Call(t.Context(), NewBoard{Sample: true})
	must(t, err)
	if info, err := FindBoard.Call(t.Context(), id); err != nil || info.Title != sampleTitle {
		t.Errorf("%+v, %v", info, err)
	}
	for n := 0; err == nil && n < 1000; n++ {
		_, err = MakeBoard.Call(t.Context(), NewBoard{})
	}
	if !errors.Is(err, web.TooMany) {
		t.Errorf("without end: %v", err)
	}
	h.store.count = maxBoards
	if err := h.store.add(rand.Text(), saved{}); !errors.Is(err, web.Unavailable) {
		t.Errorf("a full store: %v", err)
	}
}

func TestAddress(t *testing.T) {
	for _, c := range []struct{ from, forwarded, want string }{
		{"203.0.113.7:1234", "", "203.0.113.7"},
		{"203.0.113.7:1234", "198.51.100.1", "203.0.113.7"}, // no proxy of ours
		{"127.0.0.1:1234", "", "127.0.0.1"},
		{"127.0.0.1:1234", "1.1.1.1, 198.51.100.1", "198.51.100.1"}, // the visitor wrote the first
		{"[::1]:1234", "2001:db8:1:2:3::4", "2001:db8:1:2::/64"},
		{"10.0.0.2:1234", "nonsense", "10.0.0.2"},
		{"[::ffff:203.0.113.7]:1", "", "203.0.113.7"},
	} {
		r := &http.Request{RemoteAddr: c.from, Header: http.Header{}}
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := address(r); got != c.want {
			t.Errorf("%s for %q is %s, want %s", c.from, c.forwarded, got, c.want)
		}
	}
}

// Whatever a client sends, the board stays one that can be shown, sent and
// saved.
func FuzzPost(f *testing.F) {
	for _, body := range []string{
		`"Changes":[{"n":1,"ops":[{"do":"add","it":{"id":"b","k":"note","x":5}}]}]`,
		`"Changes":[{"n":1,"ops":[{"do":"set","set":1,"it":{"id":"a","x":"NaN"}}]}]`,
		`"Changes":[{"n":1,"ops":[{"do":"set","set":511,"it":{"id":"a","x":1e308,"t":"\u0000","p":[1,2]}}]}]`,
		`"Changes":[{"n":1,"ops":[{"do":"set","set":4,"it":{"id":"line","p":[1,2,3]}}]},{"n":2,"ops":[{"do":"del","it":{"id":"a"}}]}]`,
		`"Changes":[{"n":1,"ops":[{"do":"name","it":{"t":"  "}},{"do":"what"}]}]`,
		`"Now":{"x":"Infinity","here":true}`,
		`"Now":{"draw":{"it":{"id":"new","k":"pen"},"more":[0,0,1,1]}}`,
		`"Now":{"draw":{"it":{"id":"new","k":"pen"},"from":-1,"more":[0]}}`,
		`"Now":{"draw":{"it":{"id":"new","k":"pen","p":[1,1]},"from":1,"more":[5,5,5]}}`,
		`"Now":{"drag":{"ids":["a",""],"from":{"w":0},"to":{"w":-1}}}`,
	} {
		f.Add(body)
	}
	server := web.Handler()
	f.Fuzz(func(t *testing.T, body string) {
		h := freshBoards(t, "")
		id := newBoard(t, h, new(note("a", "one")), &Item{ID: "line", Kind: KindPen, Points: Points{0, 0, 10, 10}})
		r, err := h.open(id)
		must(t, err)
		defer h.close(r)
		ana, ben := enter(t, r, "Ana"), enter(t, r, "Ben")
		next(t, r, ben)
		for range 2 { // what comes twice too
			req := httptest.NewRequest("POST", "/_tela/fn/board.post", strings.NewReader(
				fmt.Sprintf(`{"Board":%q,"Token":%q,%s}`, id, ana.token, body)))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			server.ServeHTTP(w, req)
			if w.Code == http.StatusInternalServerError {
				t.Fatalf("%s", w.Body)
			}
		}
		r.mu.Lock()
		weight := 0
		for _, it := range r.doc.Items() {
			if err := it.check(); err != nil {
				t.Errorf("%+v: %v", it, err)
			}
			weight += it.weight()
		}
		if weight != r.doc.weight {
			t.Errorf("it weighs %d and says %d", weight, r.doc.weight)
		}
		r.mu.Unlock()
		// Ben's client takes it, and has the same.
		c := joined(note("a", "one"), Item{ID: "line", Kind: KindPen, Points: Points{0, 0, 10, 10}})
		ev := next(t, r, ben)
		if _, err := json.Marshal(ev); err != nil { // it has no NaN
			t.Fatal(err)
		}
		c.receive(ev)
		c.Items()
		if !reflect.DeepEqual(contents(c.confirmed), contents(r.doc)) {
			t.Errorf("Ben has %+v, and the board %+v", contents(c.confirmed), contents(r.doc))
		}
	})
}
