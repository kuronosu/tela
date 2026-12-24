//go:build linux

package atspi

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// libatspiTextScript reads the texts, relations and values of the app named
// argv[1] as Orca does, sets a value, and prints the events that say what
// changes then.
const libatspiTextScript = `
import sys, gi
gi.require_version('Atspi', '2.0')
from gi.repository import Atspi, GLib
desk = Atspi.get_desktop(0)
app = [a for a in (desk.get_child_at_index(i) for i in range(desk.get_child_count())) if a and a.get_name() == sys.argv[1]][0]
frame = app.get_child_at_index(0)
p, p2, area, plain, slider = (frame.get_child_at_index(i) for i in range(5))
G, W = Atspi.TextGranularity, Atspi.CoordType.WINDOW
for g, o in ((G.LINE, 12), (G.LINE, 20), (G.WORD, 11)):
    r = Atspi.Text.get_string_at_offset(p, o, g)
    print('%s|%d|%d' % (r.content, r.start_offset, r.end_offset))
r = Atspi.Text.get_string_at_offset(area, 3, G.LINE)
print('blank %r|%d|%d' % (r.content, r.start_offset, r.end_offset))
r = Atspi.Text.get_range_extents(p, 16, 19, W)
print('extents', r.x, r.y, r.width, r.height)
print('offset', Atspi.Text.get_offset_at_point(p, 5, 30, W))
for o in (0, 12):
    a, s, e = Atspi.Text.get_attribute_run(p, o, True)
    print('run', s, e, a['weight'], a['size'], a['language'])
print('locale', p.get_object_locale())
def relations(o):
    return ' '.join('%s:%s' % (r.get_relation_type().value_nick, r.get_target(0).get_name()) for r in o.get_relation_set())
print('relations', relations(slider))
slider.get_attributes()  # libatspi keeps them until attributes-changed
Atspi.Value.set_current_value(slider, 72.5)
def cb(e):
    if e.type.startswith('object:text-selection-changed'):
        r = Atspi.Text.get_selection(e.source, 0)
        print('selected', Atspi.Text.get_n_selections(e.source), r.start_offset, r.end_offset, flush=True)
    else:
        print(e.type, relations(e.source), flush=True)
l = Atspi.EventListener.new(cb)
l.register('object:text-selection-changed')
l.register('object:attributes-changed')
GLib.timeout_add(200, lambda: print('ready', flush=True) and False)
GLib.timeout_add(8000, lambda: Atspi.event_quit() and False)
Atspi.event_main()
`

// TestLibatspiText checks what TestBridgeLines and its neighbors do through
// libatspi, the library Orca uses, with at-spi2-core's own registry.
func TestLibatspiText(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Log("python3 is not installed: libatspi not checked")
		return
	}
	if out, err := exec.Command(py, "-I", "-c", "import gi; gi.require_version('Atspi', '2.0'); from gi.repository import Atspi").CombinedOutput(); err != nil {
		t.Logf("python3 has no gi Atspi: libatspi not checked (%s)", strings.TrimSpace(string(out)))
		return
	}
	addr := realRegistry(t)
	// The registry knows of the listeners before the bridge asks it.
	conn := connect(t, addr)
	for _, ev := range []string{"object:text-selection-changed", "object:attributes-changed"} {
		if err := conn.Object(registryName, registryPath).Call(registryIface+".RegisterEvent", 0, ev, []string{}, "").Err; err != nil {
			t.Fatalf("RegisterEvent: %v", err)
		}
	}
	h := newHarness(t, "", map[string]string{"AT_SPI_BUS_ADDRESS": addr})
	w := h.b.NewWindow(&stubWin{name: "main"}, "Page")
	if d := h.next("the activation"); d.e != (platform.AccessibilityEvent{Active: true}) {
		t.Fatalf("got %v", d.e)
	}
	u := textTree()
	u.Nodes[0].Children = append(u.Nodes[0].Children, 11)
	slider := el(11, "slider", "Volume")
	slider.Range = platform.AccessRange{Now: 40, Max: 100, HasNow: true, HasMin: true, HasMax: true}
	slider.Actions = platform.AccessActionsOf(platform.AccessActionSetNumber)
	slider.LabelledBy = []platform.AccessID{10}
	u.Nodes = append(u.Nodes, slider)
	replaceTree(t, w, u)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	script := filepath.Join(dir, "text.py")
	if err := os.WriteFile(script, []byte(libatspiTextScript), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, py, "-I", script, "tela-test")
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	cmd.Env = append(os.Environ(), "AT_SPI_BUS_ADDRESS="+addr, "DBUS_SESSION_BUS_ADDRESS="+addr)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cancel()
	sc := bufio.NewScanner(out)
	read := func(last string) []string {
		t.Helper()
		var got []string
		for sc.Scan() {
			got = append(got, sc.Text())
			if strings.HasPrefix(sc.Text(), last) {
				return got
			}
		}
		t.Fatalf("libatspi stopped after %q, before %q", got, last)
		return nil
	}
	want := []string{
		"The quick brown |0|16", "fox jumps|16|25", "brown |10|16", "blank ''|3|3", "extents 0 20 30 20", "offset 16",
		"run 0 10 400 10.5 en-US", "run 10 19 700 11.3 es-CO", "locale en_US", "relations labelled-by:one two", "ready",
	}
	if got := read("ready"); !slices.Equal(got, want) {
		t.Errorf("libatspi reads\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if d := h.next("the value"); d.e != (platform.AccessActionEvent{Node: 11, Action: platform.AccessActionSetNumber, Number: 72.5}) {
		t.Errorf("setting the value sent %+v", d.e)
	}
	slider.LabelledBy = nil
	slider.DescribedBy = 7
	w.Update(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{slider},
		Selection: platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 3, Offset: 4}, Focus: platform.AccessTextPosition{Node: 5, Offset: 5}}})
	got := read("selected")
	if !slices.Contains(got, "object:attributes-changed described-by:") || got[len(got)-1] != "selected 1 4 15" {
		t.Errorf("libatspi delivered %q", got)
	}
	cmd.Process.Kill()
}
