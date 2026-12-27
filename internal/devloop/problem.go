package devloop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// Problem is what an app on a phone shows when tela dev has no newer build for
// it.
type Problem struct{ Title, Note, Text string }

// FrameworkFrame reports whether a frame's function line belongs to the
// runtime, the standard library plumbing or Tela itself (the examples and
// the app are the user's).
func FrameworkFrame(fn string) bool {
	fn = strings.TrimPrefix(fn, "created by ")
	for _, p := range []string{"runtime.", "runtime/", "panic(", "reflect.", "sync.", "testing.", "github.com/kuronosu/tela/", "github.com/kuronosu/tela."} {
		if strings.HasPrefix(fn, p) {
			return !strings.HasPrefix(fn, "github.com/kuronosu/tela/examples/")
		}
	}
	return false
}

// ProblemLine is a line of a problem's text.
type ProblemLine struct {
	Text string
	// Dim is for what is not the app's: Go's and Tela's frames, and headers.
	Dim bool
}

// problemLines bounds the lines of a problem. A phone shows few.
const problemLines = 200

// ProblemLines splits the output of the compiler, or a panic with its stack.
func ProblemLines(text string) []ProblemLine {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil
	}
	var out []ProblemLine
	stack, framework := false, false
	for l := range strings.SplitSeq(text, "\n") {
		if len(out) == problemLines {
			return append(out, ProblemLine{"…", true})
		}
		dim := strings.HasPrefix(l, "# ") // the package of the errors below
		switch {
		case strings.HasPrefix(l, "goroutine ") && strings.HasSuffix(l, ":"):
			stack, framework, dim = true, false, true
		case stack && !strings.HasPrefix(l, "\t"):
			framework = FrameworkFrame(l)
			dim = framework
		case stack: // the place of the function above
			dim = framework
			l, _, _ = strings.Cut(l, " +0x")
		}
		out = append(out, ProblemLine{strings.ReplaceAll(l, "\t", "  "), dim})
	}
	return out
}

// CatchCrash has the runtime write the panic that ends the app to the file, and
// returns the one that ended the last run of this build, "" when none did.
// Those of another build say nothing of this one.
func (p Phone) CatchCrash(file string) (last string, err error) {
	head := fmt.Sprintf("%s:%d", p.Session, p.Build)
	if b, err := os.ReadFile(file); err == nil {
		if of, text, _ := strings.Cut(string(b), "\n"); of == head {
			last = strings.TrimSpace(text)
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return last, err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return last, err
	}
	_, err = f.WriteString(head + "\n")
	// The runtime has a descriptor of its own from here on.
	err = errors.Join(err, debug.SetCrashOutput(f, debug.CrashOptions{}), f.Close())
	return last, err
}
