//go:build !js

package main

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kuronosu/tela/web"
)

// What only the server has: what it answers, and to whom how often. The
// browser's program is built without this file, room.go, store.go and
// sample.go.

// boards are kept in the folder WHITEBOARD_DATA, or in memory without it. The
// folder is opened when it is first needed: init functions of this file also
// run in the desktop app and in tests.
var boards = sync.OnceValue(func() *hub { return newHub(openStore(os.Getenv("WHITEBOARD_DATA"))) })

func init() {
	MakeBoard.Handle(func(ctx context.Context, n NewBoard) (string, error) {
		if !visits.may(ctx, makeBoard) {
			return "", web.Errorf(web.TooMany, "You made many boards in little time. Try again later.")
		}
		b := saved{Title: "New board"}
		if n.Sample {
			b = saved{Title: sampleTitle, Items: sample()}
		}
		id := rand.Text()
		return id, boards().store.add(id, b)
	})
	FindBoard.Handle(func(ctx context.Context, id string) (BoardInfo, error) {
		r, err := boards().open(id)
		if err != nil {
			return BoardInfo{}, err
		}
		defer boards().close(r)
		r.mu.Lock()
		defer r.mu.Unlock()
		return BoardInfo{Title: r.doc.Title}, nil
	})
	// The handler runs for as long as the person is on the board. When the
	// server stops, web ends it and waits for it, and so for the board to be
	// saved.
	Join.Handle(func(ctx context.Context, v Visit, send func(Event) error) error {
		name, err := checkName(v.Name)
		if err != nil {
			return err
		}
		if !boardID.MatchString(v.Session) { // rand.Text made it too
			return invalid("The client has no session.")
		}
		if !visits.may(ctx, joinBoard) {
			// Unavailable and not TooMany, for the client to try again by
			// itself: after a restart of the server a whole office comes back.
			return web.Errorf(web.Unavailable, "Too many people are joining from your network.")
		}
		h := boards()
		r, err := h.open(v.Board)
		if err != nil {
			return err
		}
		defer h.close(r)
		v.Name = name
		p, err := r.join(v)
		if err != nil {
			return err
		}
		return r.listen(ctx, p, send)
	})
	Post.Handle(func(_ context.Context, u Update) (Answer, error) {
		h := boards()
		h.mu.Lock()
		r := h.rooms[u.Board]
		h.mu.Unlock()
		if r == nil || r.load() != nil {
			return Answer{}, web.Errorf(web.Unauthorized, "Join the board first.")
		}
		return r.post(u)
	})
	atExit = func() { boards().flush() }

	// A board's address is the permission to use it: no other site may learn it
	// from a link that someone follows.
	web.Configure(web.Header("Referrer-Policy", "same-origin"))
}

// bucket limits how often something is done: it holds burst at most, each time
// takes from it, and it fills with rate a second.
type bucket struct {
	used float64
	at   time.Time
}

func (b *bucket) take(cost int, rate, burst float64, now time.Time) bool {
	b.used = max(b.used-now.Sub(b.at).Seconds()*rate, 0)
	b.at = now
	if b.used+float64(cost) > burst {
		return false
	}
	b.used += float64(cost)
	return true
}

// visitors counts what each address does before it is on a board. People of one
// office or home share an address.
type visitors struct {
	mu   sync.Mutex
	seen map[string]*[2]bucket
}

// What visitors do, with how many at once and how many an hour.
const (
	makeBoard = iota
	joinBoard
)

var visitLimits = [2]struct{ rate, burst float64 }{
	makeBoard: {30.0 / 3600, 20},
	joinBoard: {1, 120},
}

var visits = visitors{seen: map[string]*[2]bucket{}}

const maxVisitors = 10_000

func (v *visitors) may(ctx context.Context, what int) bool {
	who, now := address(web.Request(ctx)), time.Now()
	v.mu.Lock()
	defer v.mu.Unlock()
	b := v.seen[who]
	if b == nil {
		if len(v.seen) >= maxVisitors {
			clear(v.seen) // it is a limit, not a record: starting again is fine
		}
		b = new([2]bucket)
		v.seen[who] = b
	}
	l := visitLimits[what]
	return b[what].take(1, l.rate, l.burst, now)
}

// address is where a request comes from. The last address of X-Forwarded-For is
// the one that the proxy in front saw, and it counts only when a proxy sent the
// request: one on this computer or in its private network. The ones before it
// are what the visitor says.
func address(r *http.Request) string {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := from.Addr().Unmap()
	if ip.IsLoopback() || ip.IsPrivate() {
		list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if seen, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1])); err == nil {
			ip = seen.Unmap()
		}
	}
	if ip.Is6() {
		// A home gets as many addresses as it wants, of one /64.
		net, _ := ip.Prefix(64)
		return net.String()
	}
	return ip.String()
}
