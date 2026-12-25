package privacy

import (
	"errors"
	"os"
	"testing"
)

type noQuestion struct {
	*mac
	asked bool
}

func (p *noQuestion) ask() bool { p.asked = true; return false }

// It tells what Ask would do, without asking the user.
func TestAskHere(t *testing.T) {
	program, _ := os.Executable()
	for _, s := range []Service{Microphone, Camera} {
		p, err := s.mac()
		if err != nil {
			t.Fatal(err)
		}
		app, usage, other, ok := p.responsible()
		t.Logf("%s, %s: status %d, bundled %v, usage %q; responsible: app %q, usage %q, other process %v, known %v",
			program, s.Name, p.status(), p.bundled(), p.usage(), app, usage, other, ok)
		if n := p.status(); n < NotDetermined || n > Authorized {
			t.Errorf("the status is %d", n)
		}
		if p.bundled() {
			t.Error("a test binary is no bundle")
		}
		quiet := &noQuestion{mac: p}
		err = s.ask(quiet)
		t.Logf("Ask would ask: %v; %v", quiet.asked, err)
		if _, ok := errors.AsType[*Refusal](err); err != nil && !ok {
			t.Error(err)
		}
	}
}
