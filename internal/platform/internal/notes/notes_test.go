package notes

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// recorder is a system that writes what it is asked.
type recorder struct {
	State
	log []string
}

func newRecorder() *recorder {
	r := &recorder{}
	r.Ask = func(again bool) { r.add("ask %v", again) }
	r.Event = func(e platform.NotificationEvent) { r.add("%d %s %s", e.ID, e.Kind, e.Action) }
	return r
}

func (r *recorder) add(format string, args ...any) {
	r.log = append(r.log, fmt.Sprintf(format, args...))
}

func (r *recorder) notify() platform.NotificationID {
	id, ok := r.Next()
	if !ok {
		r.add("refused")
		return 0
	}
	r.post(id)
	return id
}

func (r *recorder) post(id platform.NotificationID) {
	r.Post(id, func() { r.add("show %d", id) }, func() { r.add("drop %d", id) })
}

func (r *recorder) want(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(r.log, want) {
		t.Errorf("%q, want %q", r.log, want)
	}
	r.log = nil
}

func TestAllowed(t *testing.T) {
	r := newRecorder()
	r.notify()
	second := r.notify()
	r.Close(second)
	r.post(0)
	r.want(t, "ask false")
	r.Answer(Allowed)
	r.want(t, "show 1", "drop 2", "show 0")
	r.notify()
	r.Told(platform.NotificationEvent{ID: 3, Kind: platform.NotificationActionInvoked, Action: "2"})
	r.Told(platform.NotificationEvent{ID: 3, Kind: platform.NotificationClosed})
	r.want(t, "show 3", "3 action 2")
}

func TestRefused(t *testing.T) {
	r := newRecorder()
	r.notify()
	r.post(0)
	r.Answer(Refused)
	r.want(t, "ask false", "drop 1", "1 closed ", "drop 0")
	r.notify()
	r.notify()
	r.want(t, "ask true", "refused", "refused")
	r.Answer(Refused)
	r.notify()
	r.Answer(Allowed)
	r.notify()
	r.want(t, "ask true", "refused", "show 2")
	r.Failed(2, true)
	r.notify()
	r.want(t, "2 closed ", "ask true", "refused")
}

func TestUnanswered(t *testing.T) {
	r := newRecorder()
	r.notify()
	r.Answer(Unanswered)
	r.notify()
	r.want(t, "ask false", "drop 1", "1 closed ", "ask false")
}

func TestNames(t *testing.T) {
	const prefix = "dev.telaui.42.1700000000."
	ident := Identifier(prefix, 7)
	if id, ok := ID(prefix, ident); !ok || id != 7 {
		t.Errorf("ID(%q) = %d, %v; want 7", ident, id, ok)
	}
	for _, other := range []string{"dev.telaui.41.1700000000.7", prefix + "0", prefix + "x", prefix, "com.example.7"} {
		if id, ok := ID(prefix, other); ok {
			t.Errorf("ID(%q) = %d, want not ours", other, id)
		}
	}

	if e := Event(3, DefaultAction); e != (platform.NotificationEvent{ID: 3, Kind: platform.NotificationActivated}) {
		t.Errorf("default action = %+v", e)
	}
	if e := Event(3, DismissAction); e != (platform.NotificationEvent{ID: 3, Kind: platform.NotificationClosed}) {
		t.Errorf("dismiss action = %+v", e)
	}
	if e := Event(3, "reply"); e != (platform.NotificationEvent{ID: 3, Kind: platform.NotificationActionInvoked, Action: "reply"}) {
		t.Errorf("an app action = %+v", e)
	}

	a := []platform.NotificationAction{{ID: "open", Label: "Open"}, {ID: "later", Label: "Later"}}
	b := []platform.NotificationAction{{ID: "open", Label: "Open"}, {ID: "later", Label: "Not now"}}
	if Category(nil) == Category(a) || Category(a) == Category(b) {
		t.Errorf("categories %q, %q, %q: want one per list of actions", Category(nil), Category(a), Category(b))
	}
	if Category(a) != Category(append([]platform.NotificationAction(nil), a...)) {
		t.Errorf("the same actions got two categories")
	}
}

func TestLinks(t *testing.T) {
	got := Links(platform.Notification{Open: "notes:open?id=3", Actions: []platform.NotificationAction{
		{ID: "1", Open: "notes:archive?id=3"}, {ID: "2"}}})
	want := map[string]string{LinkKey(DefaultAction): "notes:open?id=3", LinkKey("1"): "notes:archive?id=3"}
	if !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := Links(platform.Notification{Actions: []platform.NotificationAction{{ID: "1"}}}); len(got) != 0 {
		t.Errorf("without links: %v", got)
	}
}
