package devloop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// What the runtime writes as a program ends is there for its next start, and
// only for that build of that session.
func TestCatchCrash(t *testing.T) {
	const env = "TEST_PHONE_CRASH"
	p := Phone{Session: session, Build: 4}
	if file := os.Getenv(env); file != "" {
		if _, err := p.CatchCrash(file); err != nil {
			t.Fatal(err)
		}
		done := make(chan bool)
		go func() { panic("no more") }()
		<-done
	}
	file := filepath.Join(t.TempDir(), "app", "crash")
	// CatchCrash leaves the file open for a crash of this process, and Windows
	// does not remove an open file.
	t.Cleanup(func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) })
	crash := func() {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestCatchCrash$")
		cmd.Env = append(os.Environ(), env+"="+file)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("it did not crash:\n%s", out)
		}
	}
	later := p
	later.Build++
	for _, c := range []struct {
		by   Phone
		want bool
	}{{p, true}, {later, false}} {
		crash()
		last, err := c.by.CatchCrash(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.HasPrefix(last, "panic: no more") && strings.Contains(last, "TestCatchCrash"); got != c.want {
			t.Errorf("build %d reads %q", c.by.Build, last)
		}
		if last, _ := c.by.CatchCrash(file); last != "" {
			t.Errorf("a start after one that did not crash reads %q", last)
		}
	}
}

func TestProblemLines(t *testing.T) {
	line := func(s string) ProblemLine { return ProblemLine{Text: s} }
	dim := func(s string) ProblemLine { return ProblemLine{s, true} }
	for _, c := range []struct {
		text string
		want []ProblemLine
	}{
		{"\n", nil},
		{"# example.com/app\r\n./main.go:3:1: oops\r\n", []ProblemLine{dim("# example.com/app"), line("./main.go:3:1: oops")}},
		{"panic: a\nb\n\ngoroutine 1 [running]:\nmain.f()\n\ta.go:3 +0x1c\nruntime.main()\n\tproc.go:2", []ProblemLine{
			line("panic: a"), line("b"), line(""), dim("goroutine 1 [running]:"),
			line("main.f()"), line("  a.go:3"), dim("runtime.main()"), dim("  proc.go:2")}},
	} {
		if got := ProblemLines(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n%+v, want\n%+v", c.text, got, c.want)
		}
	}
	if n := len(ProblemLines(strings.Repeat("x\n", 9999))); n != problemLines+1 {
		t.Errorf("%d lines", n)
	}
}
