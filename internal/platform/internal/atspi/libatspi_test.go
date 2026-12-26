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
p, p2, area, plain, slider, table, link, p3 = (frame.get_child_at_index(i) for i in range(8))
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
T, C = Atspi.Table, Atspi.TableCell
cell = T.get_accessible_at(table, 1, 1)
print('table', T.get_n_rows(table), T.get_n_columns(table), T.get_caption(table).get_name(), T.get_summary(table), table.get_attributes()['rowcount'])
print('cell', cell.get_name(), *map(int, C.get_position(cell)), *C.get_row_column_span(cell), C.get_table(cell) == table,
    [h.get_name() for h in C.get_column_header_cells(cell)], [h.get_name() for h in C.get_row_header_cells(cell)])
print('extents', *map(int, T.get_row_column_extents_at_index(table, 3)), T.get_index_at(table, 1, 1), T.get_selected_rows(table))
print('link', Atspi.Hyperlink.get_uri(link.get_hyperlink(), 0))
H, L = Atspi.Hypertext, Atspi.Hyperlink
k = H.get_link(p3, 0)
print('links', Atspi.Text.get_text(p3, 0, -1), H.get_n_links(p3), H.get_link_index(p3, 6), L.get_start_index(k), L.get_end_index(k),
    p3.get_child_at_index(0).get_role_name(), L.get_object(k, 0) == p3.get_child_at_index(0))  # Orca's _adjust_for_links
E = Atspi.EditableText
print('edit', E.copy_text(area, 0, 2), E.cut_text(area, 0, 1), E.paste_text(area, 1), E.delete_text(area, 1, 2))
A, M, S = Atspi.CollectionMatchType.ALL, Atspi.CollectionMatchType, Atspi.StateType
def find(states=(), sm=A, attrs=(), am=A, roles=(), rm=A, ifaces=(), im=A, invert=False, count=0):  # ax_collection.py
    st, at = Atspi.StateSet(), {}
    for s in states: st.add(s)
    for a in attrs:
        k, v = a.split(':', 1)
        at[k] = at[k] + ':' + v if k in at else v
    rule = Atspi.MatchRule.new(st, sm, at, am, list(roles), rm, list(ifaces), im, invert)
    return [o.get_name() for o in Atspi.Collection.get_matches(frame, rule, Atspi.CollectionSortOrder.CANONICAL, count, True)]
R = Atspi.Role
print('find', frame.get_collection_iface() is not None, find(roles=[R.LINK]), find(roles=[R.ROW_HEADER, R.SLIDER], rm=M.ANY),
    find(attrs=['xml-roles:cell', 'xml-roles:columnheader'], am=M.ANY), find(roles=[R.COLUMN_HEADER], count=1),
    find(roles=[R.TABLE], attrs=['layout-guess:true'], am=M.NONE), find(ifaces=['Value']), find(states=[S.ENABLED], sm=M.NONE),
    len(find(roles=[R.TABLE], invert=True)) + 1 == len(find()))
print('valuetext', slider.get_attributes().get('valuetext'))  # libatspi keeps them until attributes-changed
Atspi.Value.set_current_value(slider, 72.5)
def cb(e):
    if e.type.startswith('object:text-selection-changed'):
        r = Atspi.Text.get_selection(e.source, 0)
        print('selected', Atspi.Text.get_n_selections(e.source), r.start_offset, r.end_offset, flush=True)
    else:
        print(e.type, relations(e.source), e.source.get_attributes().get('valuetext'), flush=True)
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
	// The first python3 may be one of a version manager, without the
	// system's modules.
	py := ""
	for _, p := range []string{"python3", "/usr/bin/python3"} {
		if exec.Command(p, "-I", "-c", "import gi; gi.require_version('Atspi', '2.0'); from gi.repository import Atspi").Run() == nil {
			py = p
			break
		}
	}
	if py == "" {
		t.Log("no python3 with gi Atspi: libatspi not checked")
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
	area := &u.Nodes[slices.IndexFunc(u.Nodes, func(n platform.AccessNode) bool { return n.ID == 9 })]
	area.Actions = platform.AccessActionsOf(platform.AccessActionCut, platform.AccessActionCopy, platform.AccessActionPaste, platform.AccessActionDelete)
	table := el(40, "table", "People", 41, 42, 45)
	table.RowCount = 1000
	link := el(48, "link", "Home")
	link.URL = "https://example.com/"
	u.Nodes[0].Children = append(u.Nodes[0].Children, 40, 48, 50)
	u.Nodes = append(u.Nodes, el(50, "paragraph", "", 51, 52), txt(51, "Read "), inlineLink(52, "https://example.com/", 53), txt(53, "this"))
	u.Nodes = append(u.Nodes, table, el(41, "caption", "Everyone"), el(42, "row", "", 43, 44), el(43, "columnheader", "Name"), el(44, "columnheader", "Mail"),
		el(45, "row", "", 46, 47), el(46, "rowheader", "Ana"), el(47, "cell", "ana@x.co"), link)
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
		"run 0 10 400 10.5 en-US", "run 10 19 700 11.3 es-CO", "locale en_US", "relations labelled-by:one two",
		"table 2 2 Everyone None 1000", "cell ana@x.co 1 1 1 1 1 1 1 True ['Mail'] ['Ana']", "extents 1 1 1 1 1 0 3 []",
		"link https://example.com/", "links Read this 1 0 5 9 link True", "edit True True True True",
		"find True ['Home', ''] ['Volume', 'Ana'] ['Name', 'Mail', 'ana@x.co'] ['Name'] ['People'] ['Volume'] [] True", "valuetext None", "ready",
	}
	if got := read("ready"); !slices.Equal(got, want) {
		t.Errorf("libatspi reads\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for i, act := range []platform.AccessAction{platform.AccessActionCopy, platform.AccessActionCut, platform.AccessActionPaste, platform.AccessActionDelete} {
		h.expect(platform.AccessActionEvent{Node: 9, Action: act, HasSelection: true,
			Selection: [...]platform.AccessSelection{{Anchor: 0, Focus: 2}, {Anchor: 0, Focus: 1}, {Anchor: 1, Focus: 1}, {Anchor: 1, Focus: 2}}[i]})
	}
	if d := h.next("the value"); d.e != (platform.AccessActionEvent{Node: 11, Action: platform.AccessActionSetNumber, Number: 72.5}) {
		t.Errorf("setting the value sent %+v", d.e)
	}
	slider.LabelledBy = nil
	slider.DescribedBy = 7
	slider.Value = "Loud"
	w.Update(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{slider},
		Selection: platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 3, Offset: 4}, Focus: platform.AccessTextPosition{Node: 5, Offset: 5}}})
	got := read("selected")
	if !slices.Contains(got, "object:attributes-changed described-by: Loud") || got[len(got)-1] != "selected 1 4 15" {
		t.Errorf("libatspi delivered %q", got)
	}
	cmd.Process.Kill()
}
