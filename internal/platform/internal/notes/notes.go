// Package notes has what the backends of macOS, iOS and Android share for the
// notifications: which of them are there, those that wait for the user to
// allow them, and their names in the system.
package notes

import (
	"fmt"
	"hash/fnv"
	"image/png"
	"os"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// Answer is what is known after a question to the user.
type Answer uint8

const (
	Allowed    Answer = iota
	Refused           // or turned off since
	Unanswered        // the question went away; the next notification asks again
)

// State is the notifications of this run. The first one asks the user for the
// permission, and those that come before the answer wait for it. When it is
// no, they are closed, as the app hears, and the later ones are refused; each
// of these has the system asked again, so allowing them in its settings takes
// effect. UI thread.
type State struct {
	// Ask asks the user; or with again, only the system, whether the answer
	// is still no. Answer follows.
	Ask func(again bool)
	// Event tells the app.
	Event func(platform.NotificationEvent)

	last                     platform.NotificationID
	live                     map[platform.NotificationID]bool
	waiting                  []request
	allowed, refused, asking bool
}

type request struct {
	id         platform.NotificationID
	show, drop func()
}

// Next returns the ID of a new notification, or false after a refusal.
func (s *State) Next() (platform.NotificationID, bool) {
	if s.Off() {
		return 0, false
	}
	s.last++
	if s.live == nil {
		s.live = map[platform.NotificationID]bool{}
	}
	s.live[s.last] = true
	return s.last, true
}

// Off reports whether the user refused, and has the system asked again.
func (s *State) Off() bool {
	if s.refused {
		s.ask(true)
	}
	return s.refused
}

// Post calls show once the user has allowed it, which may be now, or drop.
// id is Next's, or 0 for what is not a notification and needs the permission
// too.
func (s *State) Post(id platform.NotificationID, show, drop func()) {
	if s.allowed {
		show()
		return
	}
	s.waiting = append(s.waiting, request{id, show, drop})
	s.ask(false)
}

func (s *State) ask(again bool) {
	if !s.asking {
		s.asking = true
		s.Ask(again)
	}
}

// Answer ends an Ask.
func (s *State) Answer(a Answer) {
	s.asking = false
	s.allowed, s.refused = a == Allowed, a == Refused
	waiting := s.waiting
	s.waiting = nil
	for _, r := range waiting {
		switch {
		case r.id != 0 && !s.live[r.id]: // withdrawn meanwhile
			r.drop()
		case s.allowed:
			r.show()
		default:
			r.drop()
			s.Told(platform.NotificationEvent{ID: r.id, Kind: platform.NotificationClosed})
		}
	}
}

// Failed says that the system did not show a notification; off, because the
// user turned them off since.
func (s *State) Failed(id platform.NotificationID, off bool) {
	if off {
		s.allowed, s.refused = false, true
	}
	s.Told(platform.NotificationEvent{ID: id, Kind: platform.NotificationClosed})
}

// Close forgets a notification and reports whether it was there.
func (s *State) Close(id platform.NotificationID) bool {
	was := s.live[id]
	delete(s.live, id)
	return was
}

// Told tells the app of what became of a notification, once.
func (s *State) Told(e platform.NotificationEvent) {
	if s.Close(e.ID) {
		s.Event(e)
	}
}

// Identifier returns the system's name of a notification: the prefix, unique
// to the run, so that one which an earlier run left there is not taken for one
// of this, and the ID.
func Identifier(prefix string, id platform.NotificationID) string {
	return prefix + strconv.FormatUint(uint64(id), 10)
}

// ID returns the ID of an identifier made with prefix, or false for another
// run's or app's.
func ID(prefix, identifier string) (platform.NotificationID, bool) {
	rest, ok := strings.CutPrefix(identifier, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(rest, 10, 32)
	if err != nil || n == 0 {
		return 0, false
	}
	return platform.NotificationID(n), true
}

// The action identifiers of a UNNotificationResponse that are not the app's:
// UNNotificationDefaultActionIdentifier and its fellow.
const (
	DefaultAction = "com.apple.UNNotificationDefaultActionIdentifier"
	DismissAction = "com.apple.UNNotificationDismissActionIdentifier"
)

// Event returns the event of a UNNotificationResponse with an action
// identifier. A dismissal comes from a category with the custom dismiss
// option.
func Event(id platform.NotificationID, action string) platform.NotificationEvent {
	switch action {
	case DefaultAction:
		return platform.NotificationEvent{ID: id, Kind: platform.NotificationActivated}
	case DismissAction:
		return platform.NotificationEvent{ID: id, Kind: platform.NotificationClosed}
	}
	return platform.NotificationEvent{ID: id, Kind: platform.NotificationActionInvoked, Action: action}
}

// linkKey is the key, in a notification's userInfo, of its link
// (Notification.Open, ADR-400); an action's is linkKey.<action ID>. The center
// gives them back with the response, in a later process too.
const linkKey = "dev.telaui.open"

// Links returns the links of n by their key.
func Links(n platform.Notification) map[string]string {
	m := map[string]string{}
	if n.Open != "" {
		m[linkKey] = n.Open
	}
	for _, a := range n.Actions {
		if a.Open != "" {
			m[linkKey+"."+a.ID] = a.Open
		}
	}
	return m
}

// LinkKey returns the key of the link of a response with an action
// identifier: "" for a dismissal, which has none.
func LinkKey(action string) string {
	switch action {
	case DefaultAction:
		return linkKey
	case DismissAction:
		return ""
	}
	return linkKey + "." + action
}

// Category returns the identifier of the UNNotificationCategory of a
// notification with actions: one for each list of them (IDs and labels).
func Category(actions []platform.NotificationAction) string {
	if len(actions) == 0 {
		return "dev.telaui.notification"
	}
	h := fnv.New64a()
	for _, a := range actions {
		h.Write([]byte(a.ID))
		h.Write([]byte{0})
		h.Write([]byte(a.Label))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("dev.telaui.notification.%016x", h.Sum64())
}

// WriteIcon writes the icon of n, at the size that fits 256 pixels, to a
// temporary PNG file.
func WriteIcon(n platform.Notification) (path string, err error) {
	img := platform.IconNRGBA(platform.PickIcon(n.Icon, 256))
	f, err := os.CreateTemp("", "tela-notification-*.png")
	if err != nil {
		return "", err
	}
	err = png.Encode(f, img)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
