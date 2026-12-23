//go:build !js

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/kuronosu/tela/web"
)

// freshBoards gives the test boards of its own, in a folder or, for "", in
// memory. Such tests do not run in parallel.
func freshBoards(t *testing.T, dir string) *hub {
	t.Helper()
	h := newHub(openStore(dir))
	old := boards
	boards = func() *hub { return h }
	visits.mu.Lock()
	clear(visits.seen)
	visits.mu.Unlock()
	t.Cleanup(func() {
		h.flush()
		boards = old
	})
	return h
}

// newBoard makes a board and returns its ID.
func newBoard(t *testing.T, h *hub, items ...*Item) string {
	t.Helper()
	id := rand.Text()
	must(t, h.store.add(id, saved{Title: "Garden", Items: items}))
	return id
}

// openRoom opens a board until the test ends.
func openRoom(t *testing.T, h *hub, id string) *room {
	t.Helper()
	r, err := h.open(id)
	must(t, err)
	t.Cleanup(func() { h.close(r) })
	return r
}

// enter puts someone in a room, whose events the test asks for with next.
func enter(t *testing.T, r *room, name string) *person {
	t.Helper()
	p, err := r.join(Visit{Name: name, Session: rand.Text()})
	must(t, err)
	return p
}

func next(t *testing.T, r *room, p *person) Event {
	t.Helper()
	ev, _, err := r.next(p)
	must(t, err)
	return ev
}

func change(n int, ops ...Op) []Change { return []Change{{N: n, Ops: ops}} }

// A change that comes again, because its answer was lost, is done once: on the
// same connection, on the next one, and after the server started again.
func TestRepeats(t *testing.T) {
	dir := t.TempDir()
	h := freshBoards(t, dir)
	id := newBoard(t, h, new(note("a", "")))
	r, err := h.open(id)
	must(t, err)
	visit := Visit{Name: "Ana", Session: rand.Text()}
	ana, err := r.join(visit)
	must(t, err)
	ben := enter(t, r, "Ben")

	move := change(1, set(SetPlace, Item{ID: "a", X: 10}))
	post := func(r *room, p *person, changes []Change) {
		t.Helper()
		if answer, err := r.post(Update{Token: p.token, Changes: changes}); err != nil || answer.Refused != nil {
			t.Fatalf("%+v, %v", answer, err)
		}
	}
	post(r, ana, move)
	post(r, ben, change(1, set(SetPlace, Item{ID: "a", X: 20})))
	post(r, ana, move)
	if x := r.doc.items["a"].X; x != 20 || r.seq != 2 {
		t.Errorf("repeated: %v after %d changes", x, r.seq)
	}

	again, err := r.join(visit)
	must(t, err)
	if again.ID != ana.ID || again.Tone != ana.Tone || len(r.people) != 2 {
		t.Errorf("back as %+v, with %d people", again.Person, len(r.people))
	}
	if _, _, err := r.next(ana); !errors.Is(err, web.Unavailable) {
		t.Errorf("the old connection: %v", err)
	}
	if _, err := r.post(Update{Token: ana.token, Changes: move}); !errors.Is(err, web.Unauthorized) {
		t.Errorf("with the old token: %v", err)
	}
	if ev := next(t, r, again); ev.Snapshot.Last != 1 || len(ev.People) != 1 {
		t.Errorf("joined again: %+v", ev)
	}
	post(r, again, move)

	h.close(r)
	r = openRoom(t, freshBoards(t, dir), id)
	again, err = r.join(visit)
	must(t, err)
	post(r, again, move)
	if x := r.doc.items["a"].X; x != 20 {
		t.Errorf("repeated to another server: %v", x)
	}
	post(r, again, change(2, set(SetPlace, Item{ID: "a", X: 30})))
	if x := r.doc.items["a"].X; x != 30 {
		t.Errorf("a new change after it: %v", x)
	}
}

// Whoever joins while others change the board gets it whole and then each
// change after it, none twice and none left out.
func TestJoinInABurst(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	ana := enter(t, r, "Ana")
	const changes = 400
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n := 1; n <= changes; n++ {
			r.mu.Lock()
			ana.calls = bucket{} // this test is not about the rate
			r.mu.Unlock()
			op := add(note("n"+strconv.Itoa(n), ""))
			if n%3 == 0 {
				op = remove("n" + strconv.Itoa(n-1))
			}
			if _, err := r.post(Update{Token: ana.token, Changes: change(n, op)}); err != nil {
				t.Error(err)
				return
			}
			next(t, r, ana)
		}
	}()
	for joined := true; joined; {
		select {
		case <-done:
			joined = false // the last one joins when it is over
		default:
		}
		p := enter(t, r, "Ben")
		var doc *Doc
		seq := 0
		for range 5 {
			ev := next(t, r, p)
			if s := ev.Snapshot; s != nil {
				doc, seq = newDoc(s.Title, s.Items), s.Seq
			}
			for _, ch := range ev.Changes {
				if ch.Seq != seq+1 {
					t.Fatalf("change %d came after %d", ch.Seq, seq)
				}
				seq = ch.Seq
				for _, op := range ch.Ops {
					doc.apply(op)
				}
			}
		}
		r.mu.Lock()
		if r.seq == seq && !reflect.DeepEqual(contents(doc), contents(r.doc)) {
			t.Errorf("at %d it has %d items, and the board %d", seq, len(doc.items), len(r.doc.items))
		}
		r.drop(p)
		r.mu.Unlock()
	}
}

// Someone who takes nothing neither holds the others nor fills the memory.
func TestSlowReader(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h, new(note("a", ""))))
	ana, slow := enter(t, r, "Ana"), enter(t, r, "Slow")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stuck, free := make(chan struct{}), make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		first := true
		ended <- r.listen(ctx, slow, func(Event) error {
			if first {
				close(stuck)
				first = false
			}
			<-free
			return nil
		})
	}()
	<-stuck
	line := Item{ID: "line", Kind: KindPen, Points: make(Points, 2*maxPoints)}
	must(t, second(r.post(Update{Token: ana.token, Changes: change(1, add(line))})))
	n, left := 1, []int(nil)
	for out := false; !out; n++ {
		if n > 10*maxBehind/line.weight() {
			t.Fatal("the slow one is still there")
		}
		// A person who moves counts once, however often.
		must(t, second(r.post(Update{Token: ana.token, Now: &Doing{X: float64(n), Here: true}})))
		points := make(Points, 2*maxPoints)
		points[0] = int32(n)
		must(t, second(r.post(Update{Token: ana.token, Changes: change(n+1, set(SetPoints, Item{ID: "line", Points: points}))})))
		left = append(left, next(t, r, ana).Left...)
		r.mu.Lock()
		if slow.behind > maxBehind+line.weight()+1000 || len(slow.news) > 2 {
			t.Fatalf("it has %d bytes and %d people waiting", slow.behind, len(slow.news))
		}
		ana.calls, ana.bytes = bucket{}, bucket{}
		out = slow.out
		r.mu.Unlock()
	}
	if slow.changes != nil {
		t.Error("what it did not take is still in memory")
	}
	if !reflect.DeepEqual(left, []int{slow.ID}) {
		t.Errorf("the others saw these leave: %v", left)
	}
	close(free)
	if err := <-ended; !errors.Is(err, web.Unavailable) {
		t.Errorf("it ends with %v, and its client would not join again", err)
	}
}

func second[T any](_ T, err error) error { return err }

// Others see a line grow. Each message has what is new of it, and one that
// joins halfway gets it all.
func TestDrawingGrows(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	ana, ben := enter(t, r, "Ana"), enter(t, r, "Ben")
	next(t, r, ben)
	line := Item{ID: "line", Kind: KindPen}
	draw := func(from int, more ...int32) {
		t.Helper()
		must(t, second(r.post(Update{Token: ana.token, Now: &Doing{Draw: &Drawing{Item: line, From: from, More: more}}})))
	}
	seen := func(p *person) *Drawing { return next(t, r, p).People[0].Draw }

	draw(0, 0, 0, 1, 1)
	if d := seen(ben); d.From != 0 || d.More.Len() != 2 {
		t.Errorf("first: %+v", d)
	}
	draw(2, 2, 2)
	draw(3, 3, 3)
	draw(3, 3, 3, 4, 4) // the answer to the one before was lost
	if d := seen(ben); d.From != 2 || !reflect.DeepEqual(d.More, Points{2, 2, 3, 3, 4, 4}) || d.Item.Points != nil {
		t.Errorf("then: %+v", d)
	}
	late := enter(t, r, "Late")
	ev := next(t, r, late)
	for _, p := range ev.People {
		if p.ID == ana.ID && (p.Draw.From != 0 || p.Draw.More.Len() != 5) {
			t.Errorf("who joins late: %+v", p.Draw)
		}
	}

	// It is finished: in one event, it is on the board and not in the hand.
	line.Points = Points{0, 0, 4, 4}
	must(t, second(r.post(Update{Token: ana.token, Changes: change(1, add(line)), Now: &Doing{}})))
	if ev := next(t, r, late); len(ev.Changes) != 1 || len(ev.People) != 1 || ev.People[0].Draw != nil {
		t.Errorf("finished: %+v", ev)
	}
	line.Points = nil
	draw(5, 9, 9) // of a message that was late
	if d := seen(late); d != nil {
		t.Errorf("a finished line is drawn again: %+v", d)
	}
	line.ID = "other"
	draw(7, 1, 1) // with points between that nobody sent
	if d := seen(late); d != nil {
		t.Errorf("a line with a gap: %+v", d)
	}

	// The connection dies, and with it what was in the hand.
	r.mu.Lock()
	r.drop(ana)
	r.mu.Unlock()
	if ev := next(t, r, late); !reflect.DeepEqual(ev.Left, []int{ana.ID}) {
		t.Errorf("gone: %+v", ev)
	}
}

func TestRates(t *testing.T) {
	now := time.Now()
	var b bucket
	for i := range 5 {
		if ok := b.take(1, 2, 4, now); ok != (i < 4) {
			t.Errorf("take %d: %v", i, ok)
		}
	}
	if !b.take(2, 2, 4, now.Add(time.Second)) || b.take(1, 2, 4, now.Add(time.Second)) {
		t.Error("a second gives two")
	}

	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	ana, ben := enter(t, r, "Ana"), enter(t, r, "Ben")
	var err error
	for n := 0; err == nil && n < 1e6; n++ {
		_, err = r.post(Update{Token: ana.token, Now: &Doing{X: float64(n)}})
	}
	if !errors.Is(err, web.TooMany) {
		t.Errorf("without end: %v", err)
	}
	must(t, second(r.post(Update{Token: ben.token, Now: &Doing{}}))) // it is Ana's limit
	_, err = r.post(Update{Token: ben.token, Changes: make([]Change, bytesBurst/changeWeight+1)})
	if !errors.Is(err, web.TooLarge) {
		t.Errorf("many changes of nothing: %v", err)
	}
}

func TestPeople(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	used := map[Tone]bool{}
	var people []*person
	for i := range maxPeople {
		p := enter(t, r, "Someone")
		people = append(people, p)
		if i < int(tones-Red) && (used[p.Tone] || p.Tone < Red) {
			t.Errorf("person %d has the tone %d", i, p.Tone)
		}
		used[p.Tone] = true
	}
	if _, err := r.join(Visit{Name: "One more", Session: rand.Text()}); !errors.Is(err, web.Conflict) {
		t.Errorf("one too many: %v", err)
	}
	if _, err := r.post(Update{Token: "", Now: &Doing{}}); !errors.Is(err, web.Unauthorized) {
		t.Errorf("without a token: %v", err)
	}

	// Who says nothing for a long time is taken for gone.
	next(t, r, people[1])
	r.mu.Lock()
	people[0].heard = time.Now().Add(-maxSilence - time.Second)
	r.mu.Unlock()
	if _, _, err := r.next(people[0]); !errors.Is(err, web.Unavailable) {
		t.Errorf("silent: %v", err)
	}
	if ev := next(t, r, people[1]); !reflect.DeepEqual(ev.Left, []int{people[0].ID}) {
		t.Errorf("the others see %+v", ev.Left)
	}
}

// A refused change leaves the others of its request alone.
func TestRefusedAlone(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	ana := enter(t, r, "Ana")
	bad := note("bad", "")
	bad.Tone = -1
	answer, err := r.post(Update{Token: ana.token, Changes: []Change{
		{N: 1, Ops: []Op{add(note("a", ""))}},
		{N: 2, Ops: []Op{add(note("b", "")), add(bad)}},
		{N: 3, Ops: []Op{add(note("c", ""))}},
	}})
	if err != nil || len(answer.Refused) != 1 || answer.Refused[0].N != 2 {
		t.Errorf("%+v, %v", answer, err)
	}
	if r.doc.items["a"] == nil || r.doc.items["b"] != nil || r.doc.items["c"] == nil {
		t.Errorf("the board has %+v", contents(r.doc))
	}
}
