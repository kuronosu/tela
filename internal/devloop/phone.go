package devloop

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Phone is what tela dev -android and -ios (ADR-452) link into the app that
// they install: a phone's app is a program of its own, which no process of the
// computer starts and which the user may open again at any time, so it has no
// environment nor socket of the supervisor's.
//
// The app listens and tela dev calls it through the cable, asking for the state
// before it installs the next build. The app keeps the state in a file of its
// own, also each time that it leaves the screen, since a phone stops an app that
// is not on it; the next build of the session takes it from there.
type Phone struct {
	// Session is random. It is the password of tela dev, since any app of the
	// phone may call, and tells apart the state of another session.
	Session string
	Build   int
	// Port is the one of the phone's loopback interface that the app listens
	// at; 0 is for Android, where a socket with a name needs no permission.
	Port int
	// Fresh starts without the state of the build before, and NoState neither
	// takes nor keeps any.
	Fresh, NoState bool
}

// String is p for ParsePhone, without spaces or quotes.
func (p Phone) String() string {
	mode := "keep"
	if p.NoState {
		mode = "none"
	} else if p.Fresh {
		mode = "fresh"
	}
	return fmt.Sprintf("%s:%d:%d:%s", p.Session, p.Build, p.Port, mode)
}

// ParsePhone reads what String wrote.
func ParsePhone(s string) (Phone, error) {
	f := strings.Split(s, ":")
	if len(f) != 4 || len(f[0]) < 16 {
		return Phone{}, errors.New("devloop: not the settings of a phone")
	}
	build, err := strconv.Atoi(f[1])
	port, portErr := strconv.ParseUint(f[2], 10, 16)
	if err = errors.Join(err, portErr); err != nil {
		return Phone{}, fmt.Errorf("devloop: the settings of a phone: %w", err)
	}
	return Phone{Session: f[0], Build: build, Port: int(port), Fresh: f[3] == "fresh", NoState: f[3] == "none"}, nil
}

// Socket is the name of the app's socket on Android, in Linux's abstract
// namespace. Other apps may see it, so it has only the start of the session.
func (p Phone) Socket() string { return "tela-dev-" + p.Session[:8] }

// Listen opens the app's socket.
func (p Phone) Listen() (net.Listener, error) {
	if p.Port == 0 {
		return net.Listen("unix", "@"+p.Socket())
	}
	return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port)))
}

// KeepState writes the app's state to the file, for the next build.
func (p Phone) KeepState(file string, state []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	head := fmt.Sprintf("%s:%d\n", p.Session, p.Build)
	tmp := file + ".new"
	if err := os.WriteFile(tmp, append([]byte(head), state...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// TakeState returns the state that another build of the session left in the
// file, or nil, and removes the file: an app that crashes with a state starts
// without it the next time, and one that the user opens again starts afresh.
func (p Phone) TakeState(file string) []byte {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	_ = os.Remove(file)
	head, state, _ := bytes.Cut(b, []byte("\n"))
	session, build, _ := strings.Cut(string(head), ":")
	if p.Fresh || p.NoState || session != p.Session || build == strconv.Itoa(p.Build) {
		return nil
	}
	return state
}

// PhoneMessage is what tela dev and the app say to each other, a JSON value
// each: PhoneHello from tela dev, with the session, then from the app, with its
// build and whether it took a state; PhoneSave from tela dev, which the app answers with
// PhoneSaved; PhoneProblem from tela dev, which the app shows; PhoneQuit from tela dev,
// which ends the app; and PhoneReport from the app, once it has drawn with the state it took.
type PhoneMessage struct {
	Kind    string
	Session string       `json:",omitempty"`
	Build   int          `json:",omitempty"`
	Seeded  bool         `json:",omitempty"`
	Error   string       `json:",omitempty"` // of PhoneSaved, "" when it went well
	Report  *StateReport `json:",omitempty"`
	Problem *Problem     `json:",omitempty"`
	// Crash, of the app's PhoneHello, says that it shows why it ended the last
	// time.
	Crash bool `json:",omitempty"`
}

// The kinds of PhoneMessage.
const (
	PhoneHello   = "hello"
	PhoneSave    = "save"
	PhoneSaved   = "saved"
	PhoneProblem = "problem"
	PhoneQuit    = "quit"
	PhoneReport  = "report"
)

// phoneHello bounds the wait for a caller to say who it is.
const phoneHello = 5 * time.Second

// PhoneApp answers tela dev in the app.
type PhoneApp struct {
	phone  Phone
	seeded bool
	save   func(done func(error))
	// Quit ends the app: an iPhone waits for one that is open before it puts another over
	// it. Tests change it.
	Quit func()
	// Problem shows why there is no newer build, from any goroutine. Crash says
	// that the app shows a crash. They are set before Serve.
	Problem func(Problem)
	Crash   bool

	mu      sync.Mutex
	report  *StateReport
	callers map[*json.Encoder]bool
}

// NewPhoneApp returns the answers of an app. seeded says that it took a state,
// so a report comes; save keeps its state and then calls done, from any
// goroutine.
func NewPhoneApp(p Phone, seeded bool, save func(done func(error))) *PhoneApp {
	return &PhoneApp{phone: p, seeded: seeded, save: save, Quit: func() { os.Exit(0) }, Problem: func(Problem) {}, callers: map[*json.Encoder]bool{}}
}

// Serve answers the calls to l until it is closed.
func (a *PhoneApp) Serve(l net.Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go a.answer(c)
	}
}

// SetReport tells tela dev how much of the state was kept, now or when it
// calls.
func (a *PhoneApp) SetReport(r StateReport) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.report = &r
	for to := range a.callers {
		_ = to.Encode(PhoneMessage{Kind: PhoneReport, Report: a.report})
	}
}

func (a *PhoneApp) answer(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(phoneHello))
	limit := &io.LimitedReader{R: c, N: 1 << 10} // who calls is not known yet
	in, out := json.NewDecoder(limit), json.NewEncoder(c)
	var m PhoneMessage
	if in.Decode(&m) != nil || m.Kind != PhoneHello || subtle.ConstantTimeCompare([]byte(m.Session), []byte(a.phone.Session)) != 1 {
		return
	}
	limit.N = math.MaxInt64
	_ = c.SetReadDeadline(time.Time{})
	send := func(m PhoneMessage) {
		a.mu.Lock()
		defer a.mu.Unlock()
		_ = out.Encode(m) // a caller that is gone ends the loop below
	}
	send(PhoneMessage{Kind: PhoneHello, Build: a.phone.Build, Seeded: a.seeded, Crash: a.Crash})
	a.mu.Lock()
	a.callers[out] = true
	if a.report != nil {
		_ = out.Encode(PhoneMessage{Kind: PhoneReport, Report: a.report})
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.callers, out)
		a.mu.Unlock()
	}()
	for {
		m = PhoneMessage{}
		if in.Decode(&m) != nil {
			return
		}
		switch m.Kind {
		case PhoneSave:
			a.save(func(err error) {
				saved := PhoneMessage{Kind: PhoneSaved}
				if err != nil {
					saved.Error = err.Error()
				}
				send(saved)
			})
		case PhoneProblem:
			if m.Problem != nil {
				a.Problem(*m.Problem)
			}
		case PhoneQuit:
			a.Quit()
		}
	}
}
