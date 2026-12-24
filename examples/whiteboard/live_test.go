//go:build !js

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/web"
)

// The connection of a board, over a network in memory: in a bubble of synctest
// the minutes take no time, and a loaded computer changes nothing.

// network is where a test's server listens.
type network struct {
	conns chan net.Conn
	end   chan struct{}
	bytes atomic.Int64 // that crossed it

	mu    sync.Mutex
	wires []*wire // that were not cut
}

// wire is the client's end of a connection.
type wire struct {
	net.Conn
	n    *network
	dead atomic.Bool // nothing gets through, and nobody is told
}

func (n *network) Accept() (net.Conn, error) {
	select {
	case c := <-n.conns:
		return c, nil
	case <-n.end:
		return nil, net.ErrClosed
	}
}
func (n *network) Close() error   { return nil }
func (n *network) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (n *network) dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	w := &wire{Conn: client, n: n}
	select {
	case n.conns <- server:
	case <-n.end:
		return nil, net.ErrClosed
	}
	n.mu.Lock()
	n.wires = append(n.wires, w)
	n.mu.Unlock()
	return w, nil
}

// each does f with the connections there are, which are forgotten.
func (n *network) each(f func(*wire)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, w := range n.wires {
		f(w)
	}
	n.wires = nil
}

func (n *network) cut() { n.each(func(w *wire) { w.Close() }) }

func (w *wire) Read(p []byte) (int, error) {
	for {
		k, err := w.Conn.Read(p)
		if err != nil || !w.dead.Load() {
			w.n.bytes.Add(int64(k))
			return k, err
		}
	}
}

func (w *wire) Write(p []byte) (int, error) {
	if w.dead.Load() {
		return len(p), nil
	}
	w.n.bytes.Add(int64(len(p)))
	return w.Conn.Write(p)
}

// listen runs the app's server on a new network. stop ends it when the clients
// have left.
func listen() (n *network, stop func()) {
	n = &network{conns: make(chan net.Conn), end: make(chan struct{})}
	server := &http.Server{Handler: web.Handler()}
	go server.Serve(n)
	return n, func() { close(n.end); server.Close() }
}

// inBubble runs f with a board and a server without a clock of their own.
func inBubble(t *testing.T, f func(t *testing.T, n *network, h *hub, id string)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		h := freshBoards(t, "")
		n, stop := listen()
		t.Cleanup(stop)
		tr := &http.Transport{DialContext: n.dial}
		must(t, web.SetServer("http://test", web.HTTPClient(&http.Client{Transport: tr})))
		t.Cleanup(func() {
			tr.CloseIdleConnections()
			web.SetServer("")
		})
		f(t, n, h, newBoard(t, h, new(note("a", "one"))))
	})
}

// A connection that is cut in the middle of a stroke or of a drag, or whose
// server starts again: the others see it go on, and it ends on the board once.
func TestCutInTheMiddle(t *testing.T) {
	for _, what := range []string{"stroke", "drag"} {
		for _, how := range []string{"cut", "restart"} {
			t.Run(what+", "+how, func(t *testing.T) {
				inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
					ana, ben := connect(t, id, "Ana"), connect(t, id, "Ben")
					waitFor(t, "both are there", func() bool { return len(ana.Others()) == 1 && len(ben.Others()) == 1 })
					// move goes to x, and shown is where Ben sees that it is.
					move := func(x float64) { ana.Drag([]string{"a"}, Box{W: 10, H: 10}, Box{X: x, W: 10, H: 10}) }
					shown := func() float64 {
						for _, o := range ben.Others() {
							if o.Drag != nil {
								return o.Drag.To.X
							}
						}
						return 0
					}
					if what == "stroke" {
						ana.Begin(Item{Kind: KindPen, Line: 2})
						move = func(x float64) { ana.Extend(x, 0) }
						shown = func() float64 {
							for _, o := range ben.Others() {
								if o.Draw != nil {
									return float64(o.Draw.Item.Points.Len() - 1)
								}
							}
							return 0
						}
					}
					at := 0.0
					go_ := func(steps int) {
						for range steps {
							at++
							move(at)
							time.Sleep(16 * time.Millisecond)
						}
					}
					go_(50)
					waitFor(t, "Ben sees the first half", func() bool { return shown() == 50 })
					seen := h
					if how == "restart" {
						h.flush() // as the end of the program does
						seen = newHub(h.store)
						boards = func() *hub { return seen } // freshBoards puts the old one back
					}
					n.cut()
					waitFor(t, "Ana noticed", func() bool { return ana.State().Phase == Offline })
					go_(20) // without a connection
					waitFor(t, "both are back", func() bool { return online(ana)() && online(ben)() })
					waitFor(t, "Ben sees what was done meanwhile", func() bool { return shown() == at })
					go_(30)
					waitFor(t, "Ben sees all of it", func() bool { return shown() == 100 })
					var err error
					if what == "stroke" {
						_, err = ana.Finish()
					} else {
						err = ana.Drop()
					}
					must(t, err)
					agree(t, seen, id, ana, ben)
					items := ben.Items()
					if what == "stroke" && (len(items) != 2 || items[1].Points.Len() != 101) || what == "drag" && (len(items) != 1 || items[0].X != 100) {
						t.Errorf("Ben has %+v", contents(ben.view))
					}
				})
			})
		}
	}
}

// Another name, with and without a connection: the person keeps what was not sent
// and what there is to undo.
func TestAnotherName(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana, ben := connect(t, id, "Ana"), connect(t, id, "Ben")
		waitFor(t, "both are there", func() bool { return len(ana.Others()) == 1 && len(ben.Others()) == 1 })
		called := func(name string) func() bool {
			return func() bool {
				o := ben.Others()
				return len(o) == 1 && o[0].Name == name
			}
		}
		must(t, ana.Do(set(SetPlace, Item{ID: "a", X: 10})))
		ana.SetName("Eva")
		must(t, ana.Do(set(SetPlace, Item{ID: "a", X: 20})))
		waitFor(t, "Ben sees Eva", called("Eva"))
		agree(t, h, id, ana, ben)

		n.cut()
		waitFor(t, "she noticed", func() bool { return ana.State().Phase == Offline })
		must(t, ana.Do(set(SetPlace, Item{ID: "a", X: 30})))
		ana.SetName("Iris")
		if it := ana.Item("a"); it.X != 30 || ana.State().Name != "Iris" {
			t.Errorf("at once %+v", it)
		}
		waitFor(t, "Ben sees Iris", func() bool { return online(ben)() && called("Iris")() })
		agree(t, h, id, ana, ben)
		if x := ben.Item("a").X; x != 30 {
			t.Errorf("Ben has it at %v", x)
		}
		for range 3 {
			must(t, ana.Undo())
		}
		agree(t, h, id, ana, ben)
		if x := ben.Item("a").X; x != 0 {
			t.Errorf("undone, Ben has it at %v", x)
		}
	})
}

// Who was on a board and comes back to one that is full waits for a place, and
// what they did meanwhile with them.
func TestFullMeanwhile(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana := connect(t, id, "Ana")
		waitFor(t, "Ana is there", online(ana))
		r := openRoom(t, h, id)
		n.cut()
		waitFor(t, "she noticed", func() bool { return ana.State().Phase == Offline })
		must(t, ana.Do(add(note("work", ""))))
		var last *person
		for range maxPeople {
			last = enter(t, r, "Someone")
		}
		time.Sleep(time.Minute)
		if s := ana.State(); s.Phase != Offline || !s.Saving {
			t.Errorf("of a full board: %+v", s)
		}
		r.mu.Lock()
		r.drop(last)
		r.mu.Unlock()
		waitFor(t, "she is back", online(ana))
		agree(t, h, id, ana)
		if ana.Item("work") == nil {
			t.Error("what she did is gone")
		}
	})
}

// A computer that sleeps or loses its network says nothing. In less than a
// minute it is gone for the others, and later it is back with what it did.
func TestVanished(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana := connect(t, id, "Ana")
		waitFor(t, "Ana is there", online(ana))
		mine := ana.me
		n.each(func(w *wire) { w.dead.Store(true) })
		ben := connect(t, id, "Ben")
		waitFor(t, "Ben sees Ana", func() bool { return len(ben.Others()) == 1 })
		must(t, ana.Do(set(SetPlace, Item{ID: "a", X: 7})))
		begin := time.Now()
		waitFor(t, "Ben sees that she left, or came back", func() bool { o := ben.Others(); return len(o) == 0 || o[0].ID != mine || ben.Item("a").X == 7 })
		if d := time.Since(begin); d > time.Minute {
			t.Errorf("it took %v", d)
		}
		agree(t, h, id, ana, ben)
		if len(ben.Others()) != 1 || ben.Item("a").X != 7 {
			t.Errorf("Ben sees %+v and %+v", ben.Others(), ben.Item("a"))
		}
	})
}

// Two tabs of one person are two people on the board. Two connections with one
// session are one client that came back: the new one speaks, and the old one
// ends and is not heard.
func TestTwoSockets(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		one, two := connect(t, id, "Ana"), connect(t, id, "Ana")
		waitFor(t, "both are there", func() bool { return len(one.Others()) == 1 && len(two.Others()) == 1 })
		must(t, one.Do(set(SetPlace, Item{ID: "a", X: 5})))
		must(t, two.Do(set(SetText, Item{ID: "a", Text: "two"})))
		agree(t, h, id, one, two)
		must(t, one.Undo())
		agree(t, h, id, one, two)
		if a := two.Item("a"); a.X != 0 || a.Text != "two" || one.me == two.me {
			t.Errorf("one took back what the other did: %+v", a)
		}

		visit := Visit{Board: id, Name: "Chloe", Session: newBoardID}
		join := func(use func(c *web.Conn[Update, Event], me int)) error {
			return Live.Call(t.Context(), visit, func(_ context.Context, c *web.Conn[Update, Event]) error {
				for {
					ev, err := c.Receive()
					if err != nil {
						return err
					}
					if b, _ := json.Marshal(ev); strings.Contains(string(b), one.visit.Session) {
						t.Errorf("the session of someone else: %s", b)
					}
					if ev.Snapshot != nil {
						use(c, ev.Snapshot.Me.ID)
					}
				}
			})
		}
		var old *web.Conn[Update, Event]
		first, ended := 0, make(chan error, 2)
		go func() { ended <- join(func(c *web.Conn[Update, Event], me int) { old, first = c, me }) }()
		waitFor(t, "Chloe is there", func() bool { return len(one.Others()) == 2 })
		synctest.Wait()
		go join(func(c *web.Conn[Update, Event], me int) {
			if me != first {
				t.Errorf("Chloe is %d and was %d", me, first)
			}
			// While the old one may be ending still.
			_ = old.Send(Update{Changes: change(8, remove("a"))})
			must(t, c.Send(Update{Changes: change(1, set(SetTone, Item{ID: "a", Tone: Red}))}))
		})
		if err := <-ended; !errors.Is(err, web.Unavailable) {
			t.Errorf("the old connection ends with %v, and its client would not join again", err)
		}
		waitFor(t, "the new one is heard", func() bool { return one.Item("a") != nil && one.Item("a").Tone == Red })
		if len(one.Others()) != 2 {
			t.Errorf("there are %+v", one.Others())
		}
	})
}

// A client that sends without end is heard as often as anyone may be, takes no
// memory for the rest, and the others do not notice.
func TestFlood(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana, ben := connect(t, id, "Ana"), connect(t, id, "Ben")
		waitFor(t, "both are there", func() bool { return len(ana.Others()) == 1 && len(ben.Others()) == 1 })
		var sending atomic.Int64
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			_ = Live.Call(ctx, Visit{Board: id, Name: "Mallory", Session: newBoardID}, func(ctx context.Context, c *web.Conn[Update, Event]) error {
				go func() {
					for ctx.Err() == nil {
						if _, err := c.Receive(); err != nil {
							return
						}
					}
				}()
				for {
					i := sending.Add(1)
					if err := c.Send(Update{Changes: change(int(i), set(SetPlace, Item{ID: "a", X: float64(i)})), Now: &Doing{X: float64(i), Here: true}}); err != nil {
						return err
					}
				}
			})
		}()
		waitFor(t, "Mallory is there", func() bool { return len(ana.Others()) == 2 })
		const seconds = 20
		for i := range seconds {
			ben.Point(float64(i+1), 0)
			begin := time.Now()
			waitFor(t, "Ana sees Ben move", func() bool { return ana.Others()[0].X == float64(i+1) })
			if d := time.Since(begin); d > 2*(sendGap+eventGap) {
				t.Errorf("it took %v", d)
			}
			time.Sleep(time.Second - time.Since(begin))
		}
		r := roomOf(h, id)
		r.mu.Lock()
		if r.seq > sayBurst+sayRate*(seconds+1) || r.seq < sayRate*seconds {
			t.Errorf("%d changes in %d s", r.seq, seconds)
		}
		if most := int64(r.seq) + 300; sending.Load() > most {
			t.Errorf("%d messages were taken, and %d were heard", sending.Load(), r.seq)
		}
		r.mu.Unlock()
		stop()
		<-ended
		waitFor(t, "Mallory is gone", func() bool { return len(ana.Others()) == 1 })
		agree(t, h, id, ana, ben)
	})
}

// When nobody does anything, nothing is sent, and yet nobody is taken for gone.
func TestRest(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana, ben := connect(t, id, "Ana"), connect(t, id, "Ben")
		waitFor(t, "both are there", func() bool { return len(ana.Others()) == 1 && len(ben.Others()) == 1 })
		ana.Point(5, 5)
		must(t, ben.Do(set(SetPlace, Item{ID: "a", X: 5})))
		agree(t, h, id, ana, ben)
		time.Sleep(time.Second)
		before := n.bytes.Load()
		ana.Point(5, 5)                                     // where it was
		must(t, ben.Do(set(SetPlace, Item{ID: "a", X: 5}))) // as it is
		time.Sleep(10 * time.Second)                        // web itself asks each 15 s who is there
		if sent := n.bytes.Load() - before; sent != 0 {
			t.Errorf("%d bytes were sent", sent)
		}
		time.Sleep(time.Hour)
		if sent := n.bytes.Load() - before; sent > 100*2*3600/15 {
			t.Errorf("%d bytes were sent in an hour", sent)
		}
		if ana.me != 1 && ben.me != 1 || len(ana.Others()) != 1 || len(ben.Others()) != 1 {
			t.Error("someone left")
		}
	})
}

// A change that is too large as a message is refused, and what follows is not.
func TestTooLarge(t *testing.T) {
	inBubble(t, func(t *testing.T, n *network, h *hub, id string) {
		ana := connect(t, id, "Ana")
		waitFor(t, "Ana is there", online(ana))
		var ops []Op
		for i := range 600 { // each < takes six bytes in JSON
			ops = append(ops, add(note(fmt.Sprint("big", i), strings.Repeat("<", maxText))))
		}
		must(t, ana.Do(ops...))
		must(t, ana.Do(set(SetPlace, Item{ID: "a", X: 5})))
		must(t, ana.Do(add(note("small", ""))))
		agree(t, h, id, ana)
		if s := ana.State(); s.Refusals != 1 || s.Refused == "" || ana.Item("a").X != 5 || len(ana.Items()) != 2 {
			t.Errorf("%+v, with %d items", s, len(ana.Items()))
		}
	})
}

// frame is a message of a WebSocket's client, masked with zeros.
func frame(op byte, msg string) []byte {
	b := []byte{0x80 | op}
	switch n := len(msg); {
	case n < 126:
		b = append(b, 0x80|byte(n))
	case n < 1<<16:
		b = binary.BigEndian.AppendUint16(append(b, 0x80|126), uint16(n))
	default:
		b = binary.BigEndian.AppendUint64(append(b, 0x80|127), uint64(n))
	}
	return append(append(b, 0, 0, 0, 0), msg...)
}

// Whatever a client sends, the board stays one that can be shown, sent and
// saved.
func FuzzLive(f *testing.F) {
	for _, message := range []string{
		`{"ch":[{"n":1,"ops":[{"do":"add","it":{"id":"b","k":"note","x":5}}]}]}`,
		`{"ch":[{"n":1,"ops":[{"do":"set","set":1,"it":{"id":"a","x":"NaN"}}]}]}`,
		`{"ch":[{"n":1,"ops":[{"do":"set","set":511,"it":{"id":"a","x":1e308,"t":"\u0000","p":[1,2]}}]}]}`,
		`{"ch":[{"n":1,"ops":[{"do":"set","set":4,"it":{"id":"line","p":[1,2,3]}}]},{"n":2,"ops":[{"do":"del","it":{"id":"a"}}]}]}`,
		`{"ch":[{"n":1,"ops":[{"do":"name","it":{"t":"  "}},{"do":"what"}]}]}`,
		`{"now":{"x":"Infinity","here":true}}`,
		`{"now":{"x":1e300,"here":true,"draw":{"it":{"id":"new","k":"rect"}}}}`,
		`{"now":{"draw":{"it":{"id":"new","k":"pen"},"more":[0,0,1,1]}}}`,
		`{"now":{"draw":{"it":{"id":"new","k":"pen"},"from":-1,"more":[0]}}}`,
		`{"now":{"draw":{"it":{"id":"new","k":"pen","p":[1,1]},"from":1,"more":[5,5,5]}}}`,
		`{"now":{"drag":{"ids":["a",""],"from":{"w":0},"to":{"w":-1}}}}`,
		`null`, `{`, `[]`,
	} {
		f.Add(message)
	}
	n, stop := listen()
	f.Cleanup(stop)
	f.Fuzz(func(t *testing.T, message string) {
		if message == "" || !utf8.ValidString(message) {
			return // web refuses it
		}
		h := freshBoards(t, "")
		id := newBoard(t, h, new(note("a", "one")), &Item{ID: "line", Kind: KindPen, Points: Points{0, 0, 10, 10}})
		r, err := h.open(id)
		must(t, err)
		defer h.close(r)
		ben := enter(t, r, "Ben")
		next(t, r, ben)

		// Ana, without a client.
		conn, err := n.dial(t.Context(), "", "")
		must(t, err)
		defer conn.Close()
		visit, _ := json.Marshal(Visit{Board: id, Name: "Ana", Session: newBoardID})
		fmt.Fprintf(conn, "GET /_tela/fn/board.live?q=%s HTTP/1.1\r\nHost: test\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r\n\r\n", url.QueryEscape(string(visit)))
		in := bufio.NewReader(conn)
		if resp, err := http.ReadResponse(in, nil); err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
			t.Fatal(resp, err)
		}
		go func() {
			for range 2 { // what comes twice too
				_, _ = conn.Write(frame(1, "["+message+"]"))
			}
			_, _ = conn.Write(frame(8, "\x03\xe8")) // and it leaves
		}()
		// It ends when the server is done with all of it.
		out, _ := io.ReadAll(in)
		if bytes.Contains(out, []byte(`{"error":{"code":"internal"`)) {
			t.Fatalf("%q", out)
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
		if len(r.people) != 1 {
			t.Error("Ana is still there")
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
