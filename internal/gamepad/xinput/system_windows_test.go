//go:build windows

package xinput

import (
	"testing"

	"golang.org/x/sys/windows"
)

// TestXInput asks the real DLLs. It needs no pad, and moves none.
func TestXInput(t *testing.T) {
	for _, file := range []string{"xinput1_4.dll", "xinput9_1_0.dll"} {
		x := load(file)
		if x == nil {
			t.Errorf("%s does not load", file)
			continue
		}
		var s rawState
		for slot := range slots {
			err := x.ask(slot, &s)
			if err != windows.ERROR_SUCCESS && err != windows.ERROR_DEVICE_NOT_CONNECTED {
				t.Errorf("%s, slot %d: %v", file, slot, err)
			}
			t.Logf("%s, slot %d: %v", file, slot, err)
		}
		if n := testing.AllocsPerRun(100, func() { x.state(0, &s) }); n != 0 {
			t.Errorf("%s: a poll allocates %g times", file, n)
		}
	}
	if x := load("tela-no-such.dll"); x != nil {
		t.Error("a DLL that does not exist loads")
	}
}

func TestOpen(t *testing.T) {
	f := &fake{}
	d := Open(f)
	if d == nil {
		t.Fatal("no driver")
	}
	d.SetActive(true)
	d.Close()
}
