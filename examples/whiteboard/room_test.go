//go:build !js

package main

import (
	"crypto/rand"
	"errors"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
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

// A change that comes again, because the word on it was lost, is done once: on the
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
		if err := r.do(p, Update{Changes: changes}); err != nil || p.refused != nil {
			t.Fatalf("%+v, %v", p.refused, err)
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
	late := Update{Changes: change(9, remove("a")), Now: &Doing{Here: true}}
	if err := r.do(ana, late); !errors.Is(err, web.Unavailable) || r.seq != 2 || again.Here {
		t.Errorf("over the old connection: %v, %+v", err, again.Doing)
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
			op := add(note("n"+strconv.Itoa(n), ""))
			if n%3 == 0 {
				op = remove("n" + strconv.Itoa(n-1))
			}
			if err := r.do(ana, Update{Changes: change(n, op)}); err != nil {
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
	stuck, free := make(chan struct{}), make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		first := true
		ended <- r.tell(slow, func(Event) error {
			if first {
				close(stuck)
				first = false
			}
			<-free
			return nil
		}, nil)
	}()
	<-stuck
	line := Item{ID: "line", Kind: KindPen, Points: make(Points, 2*maxPoints)}
	must(t, r.do(ana, Update{Changes: change(1, add(line))}))
	n, left := 1, []int(nil)
	for out := false; !out; n++ {
		if n > 10*maxBehind/line.weight() {
			t.Fatal("the slow one is still there")
		}
		// A person who moves counts once, however often.
		must(t, r.do(ana, Update{Now: &Doing{X: float64(n), Here: true}}))
		points := make(Points, 2*maxPoints)
		points[0] = int32(n)
		must(t, r.do(ana, Update{Changes: change(n+1, set(SetPoints, Item{ID: "line", Points: points}))}))
		left = append(left, next(t, r, ana).Left...)
		r.mu.Lock()
		if slow.behind > maxBehind+line.weight()+1000 || len(slow.news) > 2 {
			t.Fatalf("it has %d bytes and %d people waiting", slow.behind, len(slow.news))
		}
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
		must(t, r.do(ana, Update{Now: &Doing{Draw: &Drawing{Item: line, From: from, More: more}}}))
	}
	seen := func(p *person) *Drawing { return next(t, r, p).People[0].Draw }

	draw(0, 0, 0, 1, 1)
	if d := seen(ben); d.From != 0 || d.More.Len() != 2 {
		t.Errorf("first: %+v", d)
	}
	draw(2, 2, 2)
	draw(3, 3, 3)
	draw(3, 3, 3, 4, 4) // some of it comes twice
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
	must(t, r.do(ana, Update{Changes: change(1, add(line)), Now: &Doing{}}))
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
		if d := b.take(1, 2, 4, now); (d == 0) != (i < 4) || d > 501*time.Millisecond {
			t.Errorf("take %d: %v", i, d)
		}
	}
	if b.take(2, 2, 4, now.Add(time.Second)) != 0 || b.take(1, 2, 4, now.Add(time.Second)) == 0 {
		t.Error("a second gives two")
	}

	// Who says too much is heard slowly, whatever it is, and nobody else is.
	synctest.Test(t, func(t *testing.T) {
		h := freshBoards(t, "")
		r := openRoom(t, h, newBoard(t, h, new(note("a", ""))))
		ana, ben := enter(t, r, "Ana"), enter(t, r, "Ben")
		says := func(p *person, n int, f func(i int) Update) time.Duration {
			t.Helper()
			begin, i := time.Now(), 0
			err := r.hear(t.Context(), p, func() (Update, error) {
				if i++; i > n {
					return Update{}, io.EOF
				}
				return f(i), nil
			})
			if err != io.EOF {
				t.Error(err)
			}
			return time.Since(begin)
		}
		if d := says(ana, sayBurst+10*sayRate, func(i int) Update { return Update{Now: &Doing{X: float64(i)}} }); d < 9*time.Second || d > 11*time.Second {
			t.Errorf("many moves took %v", d)
		}
		if ana.X != sayBurst+10*sayRate {
			t.Errorf("the last one was not heard: %v", ana.X)
		}
		if d := says(ben, sayBurst, func(int) Update { return Update{Now: &Doing{}} }); d != 0 {
			t.Errorf("Ben waited %v", d)
		}
		// Of 1.2 million bytes each: two at once, and 4 s for each other one.
		line := Item{ID: "a", Kind: KindNote, Text: strings.Repeat("x", 1_200_000)}
		if d := says(ana, 4, func(i int) Update { return Update{Changes: change(i, set(SetText, line))} }); d < 5*time.Second || d > 7*time.Second {
			t.Errorf("large changes took %v", d)
		}
		// What is drawn and dragged counts too.
		if d := says(ana, 4, func(int) Update {
			return Update{Now: &Doing{Draw: &Drawing{Item: Item{ID: "l", Kind: KindPen}, More: make(Points, 200_000)}}}
		}); d < 5*time.Second {
			t.Errorf("large lines took %v", d)
		}
		if len(ana.refused) != 4 {
			t.Errorf("%d were refused", len(ana.refused))
		}
		err := r.hear(t.Context(), ben, func() (Update, error) {
			return Update{Changes: make([]Change, bytesBurst/changeWeight+1)}, nil
		})
		if !errors.Is(err, web.TooLarge) {
			t.Errorf("many changes of nothing: %v", err)
		}
		// Refusals that are not taken do not fill the memory either.
		for n := 1; !ben.out; n++ {
			if n > 2*maxBehind/changeWeight {
				t.Fatal("Ben is still there")
			}
			must(t, r.do(ben, Update{Changes: change(n, Op{Do: "what"})}))
		}
	})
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
	next(t, r, people[1])
	r.mu.Lock()
	r.drop(people[0])
	r.mu.Unlock()
	if ev := next(t, r, people[1]); !reflect.DeepEqual(ev.Left, []int{people[0].ID}) {
		t.Errorf("the others see %+v", ev.Left)
	}
	enter(t, r, "One more")
}

// A refused change leaves the others of its message alone.
func TestRefusedAlone(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	ana := enter(t, r, "Ana")
	next(t, r, ana)
	bad := note("bad", "")
	bad.Tone = -1
	err := r.do(ana, Update{Changes: []Change{
		{N: 1, Ops: []Op{add(note("a", ""))}},
		{N: 2, Ops: []Op{add(note("b", "")), add(bad)}},
		{N: 3, Ops: []Op{add(note("c", ""))}},
	}})
	if ev := next(t, r, ana); err != nil || len(ev.Refused) != 1 || ev.Refused[0].N != 2 || len(ev.Changes) != 2 {
		t.Errorf("%+v, %v", ev, err)
	}
	if r.doc.items["a"] == nil || r.doc.items["b"] != nil || r.doc.items["c"] == nil {
		t.Errorf("the board has %+v", contents(r.doc))
	}
}

// Who only looks does not make the board forget a person who is on it, nor what
// they did.
func TestManyVisitors(t *testing.T) {
	h := freshBoards(t, "")
	r := openRoom(t, h, newBoard(t, h))
	v := Visit{Name: "Ana", Session: rand.Text()}
	_, err := r.join(v)
	must(t, err)
	gone := func(name string, changes ...Change) {
		p := enter(t, r, name)
		must(t, r.do(p, Update{Changes: changes}))
		r.mu.Lock()
		r.drop(p)
		r.mu.Unlock()
	}
	gone("Ben", change(1, add(note("n", "")))...)
	ben := r.sessions[1]
	for range maxSessions + 10 {
		gone("Someone")
	}
	if len(r.sessions) != maxSessions || !slices.Contains(r.sessions, ben) {
		t.Error("Ben, who changed something, is forgotten before those who did not")
	}
	for range maxSessions + 10 {
		gone("Someone", change(1, Op{Do: Rename, Item: Item{Text: "x"}})...)
	}
	back, err := r.join(v)
	must(t, err)
	if len(r.people) != 1 || back.ID != 1 {
		t.Errorf("Ana came back, and there are %d people", len(r.people))
	}
}
