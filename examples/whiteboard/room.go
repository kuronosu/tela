//go:build !js

package main

import (
	"context"
	"crypto/rand"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/web"
)

// hub has the boards that someone has open.
type hub struct {
	store *store

	mu    sync.Mutex
	rooms map[string]*room
}

// room is an open board and who is on it.
type room struct {
	hub  *hub
	id   string
	load func() error // reads the board, once
	uses int          // who needs it in memory; under hub.mu

	saving sync.Mutex // held while the file is written

	mu       sync.Mutex
	doc      *Doc
	seq      int        // of the last change
	sessions []*session // the last one to join at the end
	people   []*person
	lastID   int
	dirty    bool // the file does not have it all
	timer    bool // it is going to be saved
}

// person is a connection to a room. What it has to be told waits here for its
// own goroutine to send it, so that a slow one makes nobody wait.
type person struct {
	Person
	token   string
	session *session
	wake    chan struct{}

	out     bool // it is not in the room any more
	fresh   bool // it needs a snapshot
	changes []Change
	behind  int          // the weight of changes
	news    map[int]bool // the IDs of who moved, came or left: only the last of it counts
	// points is how many points of whose drawing it has.
	points map[int]drawn

	heard        time.Time // when it last said something
	calls, bytes bucket
}

type drawn struct {
	item string
	n    int
}

// The limits of a room, and of what each person on it may send.
const (
	maxRooms     = 500
	maxPeople    = 40
	maxSessions  = 200     // that a board remembers
	maxBehind    = 4 << 20 // bytes of changes that a slow client has not taken
	changeWeight = 100     // of a change that has nothing in it

	// A second, and at once.
	callsRate, callsBurst = 40, 80
	bytesRate, bytesBurst = 300_000, 2 * maxWeight
)

const (
	// saveDelay is how long a change waits for others to be saved with it,
	// and so how much a crash can lose.
	saveDelay = 2 * time.Second
	saveRetry = 15 * time.Second
	// eventGap is the time between two events to a client.
	eventGap = 40 * time.Millisecond
	// maxSilence is after how long without a word (postIdle) a person is
	// taken for gone. A browser lets the timers of a hidden tab run once a
	// minute.
	maxSilence = 100 * time.Second
)

func newHub(s *store) *hub { return &hub{store: s, rooms: map[string]*room{}} }

// open returns a board, read if nobody has it open. Every open needs a close.
func (h *hub) open(id string) (*room, error) {
	if !boardID.MatchString(id) {
		return nil, errNoBoard
	}
	h.mu.Lock()
	r := h.rooms[id]
	if r == nil {
		if len(h.rooms) >= maxRooms {
			h.mu.Unlock()
			return nil, web.Errorf(web.Unavailable, "The server is busy.")
		}
		r = &room{hub: h, id: id}
		r.load = sync.OnceValue(r.read)
		h.rooms[id] = r
	}
	r.uses++
	h.mu.Unlock()
	// Without h.mu: the other boards do not wait for this one's file.
	if err := r.load(); err != nil {
		h.close(r)
		return nil, err
	}
	return r, nil
}

// close is the end of an open. The last one saves the board and lets it go.
func (h *hub) close(r *room) {
	h.mu.Lock()
	r.uses--
	last := r.uses == 0
	h.mu.Unlock()
	if last {
		r.save()
		h.tidy(r)
	}
}

// tidy lets a room go that nobody uses and that is saved: whoever opens it next
// reads the file. One that could not be saved stays, and is tried again.
func (h *hub) tidy(r *room) {
	r.saving.Lock() // not before its file is written
	defer r.saving.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.uses == 0 && !r.dirty && h.rooms[r.id] == r {
		delete(h.rooms, r.id)
	}
}

// flush saves every board, at the end of the program.
func (h *hub) flush() {
	h.mu.Lock()
	var rooms []*room
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.Unlock()
	for _, r := range rooms {
		r.save()
	}
}

func (r *room) read() error {
	b, err := r.hub.store.load(r.id)
	if err != nil {
		if err != errNoBoard {
			slog.Error("whiteboard: a board cannot be read", "error", err)
		}
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.doc = newDoc(b.Title, b.Items)
	for _, s := range b.Sessions {
		r.sessions = append(r.sessions, &s)
	}
	return nil
}

// save writes the board if it changed since the last time. When it returns, a
// save that was in progress has ended too.
func (r *room) save() {
	r.saving.Lock()
	defer r.saving.Unlock()
	r.mu.Lock()
	if !r.dirty {
		r.mu.Unlock()
		return
	}
	r.dirty = false
	b := saved{Title: r.doc.Title, Items: r.doc.Items()}
	for _, s := range r.sessions {
		if s.Last > 0 {
			b.Sessions = append(b.Sessions, *s)
		}
	}
	r.mu.Unlock()
	if err := r.hub.store.save(r.id, b); err != nil {
		slog.Error("whiteboard: a board cannot be saved; trying again", "error", err)
		r.mu.Lock()
		r.dirty = true
		r.saveIn(saveRetry)
		r.mu.Unlock()
	}
}

// saveIn saves the board after d, with what else changes until then. r.mu is
// held.
func (r *room) saveIn(d time.Duration) {
	if r.timer {
		return
	}
	r.timer = true
	time.AfterFunc(d, func() {
		r.mu.Lock()
		r.timer = false
		r.mu.Unlock()
		r.save()
		r.hub.tidy(r)
	})
}

// join puts a person in the room. A client that lost its connection comes back
// with the same session, often before the server knows that it left: the new
// connection takes the place of the old one, with its ID and its tone.
func (r *room) join(v Visit) (*person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &person{
		Person: Person{Name: v.Name}, token: rand.Text(), wake: make(chan struct{}, 1),
		fresh: true, news: map[int]bool{}, points: map[int]drawn{}, heard: time.Now(),
	}
	i := slices.IndexFunc(r.sessions, func(s *session) bool { return s.Key == v.Session })
	if i < 0 {
		p.session = &session{Key: v.Session}
	} else {
		p.session = r.sessions[i]
		r.sessions = slices.Delete(r.sessions, i, i+1)
	}
	if i := slices.IndexFunc(r.people, func(old *person) bool { return old.session == p.session }); i >= 0 {
		old := r.people[i]
		p.ID, p.Tone = old.ID, old.Tone
		r.drop(old)
	}
	r.sessions = append(r.sessions, p.session)
	r.sessions = slices.Delete(r.sessions, 0, max(len(r.sessions)-maxSessions, 0))
	if len(r.people) >= maxPeople {
		return nil, web.Errorf(web.Conflict, "There are too many people on this board. Try again later.")
	}
	if p.ID == 0 {
		r.lastID++
		p.ID, p.Tone = r.lastID, r.freeTone()
	}
	for _, other := range r.people {
		p.news[other.ID] = true
	}
	r.people = append(r.people, p)
	r.tell(p)
	return p, nil
}

// freeTone returns the tone, of those that are colors, that the fewest people
// have.
func (r *room) freeTone() Tone {
	var used [tones]int
	for _, p := range r.people {
		used[p.Tone]++
	}
	best := Red
	for t := Red; t < tones; t++ {
		if used[t] < used[best] {
			best = t
		}
	}
	return best
}

// drop takes a person out of the room, if they are in it. r.mu is held.
func (r *room) drop(p *person) {
	if p.out {
		return
	}
	p.out, p.changes = true, nil
	r.people = slices.DeleteFunc(r.people, func(q *person) bool { return q == p })
	r.tell(p)
	p.poke()
}

// tell notes for the others that p came, left or did something. However often,
// it is one note until they are told. r.mu is held.
func (r *room) tell(p *person) {
	for _, q := range r.people {
		if q != p {
			q.news[p.ID] = true
			q.poke()
		}
	}
}

func (p *person) poke() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// listen sends p what happens, until ctx ends or p is out of the room.
func (r *room) listen(ctx context.Context, p *person, send func(Event) error) error {
	defer func() {
		r.mu.Lock()
		r.drop(p)
		r.mu.Unlock()
	}()
	silence := time.NewTicker(maxSilence / 4)
	defer silence.Stop()
	for {
		ev, some, err := r.next(p)
		if err != nil {
			return err
		}
		if some {
			// It may wait here for a slow client. What happens meanwhile is
			// noted, and goes in the next event.
			if err := send(ev); err != nil {
				return err
			}
			select {
			case <-time.After(eventGap):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		select {
		case <-p.wake:
		case <-silence.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// errAgain makes a client join again (web.Reconnect).
var errAgain = web.Errorf(web.Unavailable, "The connection was lost.")

// next returns what p has not been told, and false for nothing.
func (r *room) next(p *person) (ev Event, some bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(p.heard) > maxSilence {
		r.drop(p)
	}
	if p.out {
		return ev, false, errAgain
	}
	some = p.fresh || len(p.changes)+len(p.news) > 0
	if p.fresh {
		// The board as it is now has the changes that wait. No other can come
		// between them and the ones that follow: r.mu is held.
		p.fresh, p.changes = false, nil
		ev.Snapshot = &Snapshot{Me: p.Person, Token: p.token, Title: r.doc.Title, Items: r.doc.Items(), Seq: r.seq, Last: p.session.Last}
		ev.Snapshot.Me.Doing = Doing{}
	}
	ev.Changes, p.changes, p.behind = p.changes, nil, 0
	for _, q := range r.people {
		if !p.news[q.ID] {
			continue
		}
		delete(p.news, q.ID)
		who := q.Person
		if d := who.Draw; d != nil {
			has := p.points[q.ID]
			if has.item != d.Item.ID || has.n > d.Item.Points.Len() {
				has = drawn{item: d.Item.ID}
			}
			who.Draw = d.since(has.n)
			p.points[q.ID] = drawn{d.Item.ID, d.Item.Points.Len()}
		} else {
			delete(p.points, q.ID)
		}
		ev.People = append(ev.People, who)
	}
	for id := range p.news { // who is not in the room
		ev.Left = append(ev.Left, id)
		delete(p.points, id)
	}
	clear(p.news)
	return ev, some, nil
}

// post does what a person sends.
func (r *room) post(u Update) (Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.people, func(p *person) bool { return p.token == u.Token })
	if i < 0 {
		return Answer{}, web.Errorf(web.Unauthorized, "Join the board first.")
	}
	p := r.people[i]
	p.heard = time.Now()
	cost := 0
	for _, ch := range u.Changes {
		cost += changeWeight + weigh(ch.Ops)
	}
	switch {
	case cost > bytesBurst:
		return Answer{}, web.Errorf(web.TooLarge, "That is too much at once.")
	case !p.calls.take(1, callsRate, callsBurst, p.heard), !p.bytes.take(cost, bytesRate, bytesBurst, p.heard):
		return Answer{}, web.Errorf(web.TooMany, "That is too fast.")
	}
	var answer Answer
	for _, ch := range u.Changes {
		if ch.N <= p.session.Last {
			continue // done before: its answer was lost
		}
		did, _, err := r.doc.change(ch.Ops)
		if err != nil {
			answer.Refused = append(answer.Refused, Refusal{ch.N, err.Error()})
			continue
		}
		p.session.Last = ch.N
		r.seq++
		r.spread(Change{N: ch.N, Ops: did, Seq: r.seq, By: p.ID})
		r.dirty = true
		r.saveIn(saveDelay)
	}
	if u.Now != nil {
		now := *u.Now
		if err := now.check(); err != nil {
			return answer, err
		}
		if d := now.Draw; d != nil {
			now.Draw = p.Draw.extend(d)
			if now.Draw == nil || now.Draw.Item.check() != nil || r.doc.items[d.Item.ID] != nil {
				now.Draw = nil // it is wrong, or finished and on the board
			}
		}
		p.Doing = now
		r.tell(p)
	}
	return answer, nil
}

// spread leaves a change for everyone, p too: that is how its client knows that
// it is done. Who has too much waiting is dropped, and joins again when it can:
// the board as it is then is less than all that led to it. r.mu is held.
func (r *room) spread(ch Change) {
	size := changeWeight + weigh(ch.Ops)
	for _, q := range slices.Clone(r.people) {
		if q.fresh {
			continue // it gets the whole board
		}
		q.changes = append(q.changes, ch)
		if q.behind += size; q.behind > maxBehind {
			r.drop(q)
			continue
		}
		q.poke()
	}
}
