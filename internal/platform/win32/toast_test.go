package win32

import (
	"encoding/xml"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

// The pure logic of the WinRT toasts (toast.go), tested on every OS;
// toast_windows_test.go checks the COM objects on Windows and
// live_toast_test.go shows real toasts.

// TestPinterfaceIIDs derives the IDs of the toast event delegates from their
// signatures and checks them against the values of the Windows SDK headers,
// two independent sources for the IIDs toast_windows.go uses. IVector<String>
// and IAsyncOperation<Boolean> check the algorithm on well-known IDs.
func TestPinterfaceIIDs(t *testing.T) {
	for _, tc := range []struct{ name, sig, want string }{
		{"IVector<String>", "pinterface({913337e9-11a1-4345-a3a2-4e7f956e222d};string)", "98b9acc1-4b56-532e-ac73-03d5291cca90"},
		{"IAsyncOperation<Boolean>", "pinterface({9fc2b0bb-e446-44e2-aa61-9cab8f636af2};b1)", "cdb5efb3-5788-509d-9be1-71ccb8a3362a"},
		{"Activated", sigToastActivatedHandler, iidStrToastActivatedHandler},
		{"Dismissed", sigToastDismissedHandler, iidStrToastDismissedHandler},
		{"Failed", sigToastFailedHandler, iidStrToastFailedHandler},
	} {
		if got := pinterfaceIID(tc.sig); got != tc.want {
			t.Errorf("%s: pinterfaceIID(%q) = %s, want %s", tc.name, tc.sig, got, tc.want)
		}
	}
}

func TestParseGUIDFields(t *testing.T) {
	d1, d2, d3, d4 := parseGUIDFields(iidStrAgileObject)
	if d1 != 0x94ea2b94 || d2 != 0xe9cc || d3 != 0x49e0 || d4 != [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90} {
		t.Errorf("parseGUIDFields(%s) = %x %x %x %x", iidStrAgileObject, d1, d2, d3, d4)
	}
	defer func() {
		if recover() == nil {
			t.Errorf("parseGUIDFields of a malformed literal did not panic")
		}
	}()
	parseGUIDFields("94ea2b94-e9cc-49e0-c0ff")
}

func TestToastAUMID(t *testing.T) {
	long := strings.Repeat("a", 200)
	for _, id := range []string{"dev.telaui.notes", "notes", strings.Repeat("b", maxAUMID)} {
		if got := toastAUMID(id); got != id {
			t.Errorf("toastAUMID(%q) = %q, want it unchanged", id, got)
		}
	}
	seen := map[string]string{}
	for _, id := range []string{long, long + "x", "café.notes", "cafe_.notes", "a\x7fb"} {
		got := toastAUMID(id)
		if len(got) > maxAUMID || strings.ContainsFunc(got, func(r rune) bool { return r <= ' ' || r >= 0x7F || r == '\\' || r == '/' }) {
			t.Errorf("toastAUMID(%q) = %q: not a valid AUMID", id, got)
		}
		if other, dup := seen[got]; dup {
			t.Errorf("toastAUMID(%q) = toastAUMID(%q) = %q", id, other, got)
		}
		seen[got] = id
	}
}

// awkwardLinks are links Notify takes whose characters the arguments, the XML
// or a command line could trip over.
var awkwardLinks = []string{
	"notes:open?id=3",
	`notes:open?title="a & b" <c>'d'&x=1;y=2`,
	"notes:open?id=1&action=other&tela-notification=9&run=x",
	"notes:añadir/日本語/🙂 -flag --x",
	"notes:open?q=100%25%zz%00+1+%20#frag",
	`notes:C:\Users\a b\"x" ^%PATH%^`,
	"notes:" + strings.Repeat("é", 253), // the longest
}

func TestToastArguments(t *testing.T) {
	run := toastRun(time.Unix(1763337600, 5))
	type tcase struct {
		toastArgs
		want string // "" to check only the way back
	}
	tests := []tcase{
		{toastArgs{3, "", "", ""}, "tela-notification=3"},
		{toastArgs{3, "", "save", ""}, "tela-notification=3&action=save"},
		{toastArgs{3, run, "", ""}, "tela-notification=3&run=" + run},
		{toastArgs{3, run, "save", ""}, "tela-notification=3&run=" + run + "&action=save"},
		{toastArgs{3, run, "", "notes:open?id=3"}, "tela-notification=3&run=" + run + "&open=notes%3Aopen%3Fid%3D3"},
		{toastArgs{4294967295, "a b", "a&b=c d", ""}, "tela-notification=4294967295&run=a+b&action=a%26b%3Dc+d"},
	}
	for _, l := range awkwardLinks {
		tests = append(tests, tcase{toastArgs{3, run, "", l}, ""}, tcase{toastArgs{3, run, "save", l}, ""})
	}
	for _, tc := range tests {
		got := toastArguments(tc.id, tc.run, tc.action, tc.open)
		if tc.want != "" && got != tc.want {
			t.Errorf("toastArguments(%+v) = %q, want %q", tc.toastArgs, got, tc.want)
		}
		if strings.ContainsFunc(got, func(r rune) bool { return r <= ' ' || r >= 0x7F || strings.ContainsRune(`"'<>\`, r) }) {
			t.Errorf("toastArguments(%+v) = %q is not plain ASCII", tc.toastArgs, got)
		}
		if a, ok := parseToastArguments(got); !ok || a != tc.toastArgs {
			t.Errorf("parseToastArguments(%q) = %+v, %v; want %+v", got, a, ok, tc.toastArgs)
		}
	}
	for _, s := range []string{"", "default", "action=x", "run=x", "tela-notification=0", "tela-notification=x", "tela-notification=1;%zz"} {
		if _, ok := parseToastArguments(s); ok {
			t.Errorf("parseToastArguments(%q) ok, want refused", s)
		}
	}
}

// TestActivationEvent maps the arguments a COM activation brings: a toast
// of this run is reported as its delegate would (its ID back, so the caller
// reports it once), any other run's, or arguments without a run (an earlier
// Tela), as the launch of its link, or as Earlier without a link Notify
// would take or while the process that showed it runs.
func TestActivationEvent(t *testing.T) {
	now, before := toastRun(time.Unix(1763337600, 0)), toastRun(time.Unix(1763337000, 0))
	const alive = "alive"
	click := func(id platform.NotificationID, action string, earlier bool) platform.NotificationEvent {
		ev := platform.NotificationEvent{ID: id, Action: action, Earlier: earlier}
		if action != "" {
			ev.Kind = platform.NotificationActionInvoked
		}
		return ev
	}
	dir, _ := os.Getwd()
	launch := func(link string, start bool) platform.LaunchEvent {
		return platform.LaunchEvent{Launch: platform.Launch{Args: []string{link}, Dir: dir}, Source: platform.LaunchNotification, AtStart: start}
	}
	type tcase struct {
		name, args string
		started    bool
		want       platform.Event
		note       platform.NotificationID
	}
	tests := []tcase{
		{"this run's body", toastArguments(2, now, "", "n1:x"), false, click(2, "", false), 2},
		{"this run's button", toastArguments(2, now, "1", "n1:x"), true, click(2, "1", false), 2},
		{"earlier body", toastArguments(2, before, "", ""), false, click(2, "", true), 0},
		{"earlier button", toastArguments(5, before, "save", ""), true, click(5, "save", true), 0},
		{"no run", toastArguments(2, "", "", ""), false, click(2, "", true), 0},
		{"another process's that runs", toastArguments(2, alive, "", "n1:x"), false, click(2, "", true), 0},
		{"a link too long", toastArguments(2, before, "", "n1:"+strings.Repeat("x", 510)), false, click(2, "", true), 0},
		{"a control character", toastArguments(2, before, "", "n1:a\nb"), false, click(2, "", true), 0},
		{"a NUL", toastArguments(2, before, "", "n1:a\x00b"), false, click(2, "", true), 0},
		{"not UTF-8", toastArguments(2, before, "", "n1:\xff"), false, click(2, "", true), 0},
		{"a flag", toastArguments(2, before, "", "--delete-all"), false, click(2, "", true), 0},
		{"a path", toastArguments(2, before, "", `C:\x.exe`), false, click(2, "", true), 0},
		{"a file", toastArguments(2, before, "", "file:///C:/x.exe"), false, click(2, "", true), 0},
		{"foreign", "something", false, nil, 0},
		{"empty", "", false, nil, 0},
	}
	for _, l := range awkwardLinks {
		tests = append(tests,
			tcase{"link of the body", toastArguments(2, before, "", l), false, launch(l, false), 0},
			tcase{"link of a button, at the start", toastArguments(2, before, "1", l), true, launch(l, true), 0})
	}
	for _, tc := range tests {
		ev, note := activationEvent(tc.args, now, tc.started, func(run string) bool { return run == alive })
		if !reflect.DeepEqual(ev, tc.want) || note != tc.note {
			t.Errorf("%s: activationEvent(%q) = %+v, %d; want %+v, %d", tc.name, tc.args, ev, note, tc.want, tc.note)
		}
	}
}

// TestRegisterToastActivator checks the registry the activator writes
// beside the AUMID: the local server under Tela's marker, the AUMID's
// CustomActivator, nothing when nothing changed, the command again when
// the executable moved, and an installer's CLSID key left as it is.
func TestRegisterToastActivator(t *testing.T) {
	reg := &assoc.MemRegistry{}
	const aumid = "dev.telaui.notes"
	clsid := assoc.ToastActivatorCLSID(aumid)
	if _, _, err := registerAUMID(reg, aumid, "notes", ""); err != nil {
		t.Fatal(err)
	}
	cmd := toastServerCommand(`C:\Program Files\Notes\notes.exe`)
	if cmd != `"C:\Program Files\Notes\notes.exe" -ToastActivated` {
		t.Errorf("toastServerCommand = %s", cmd)
	}
	changed, err := registerToastActivator(reg, aumid, clsid, cmd)
	if err != nil || !changed {
		t.Fatalf("first registration: changed %v, err %v", changed, err)
	}
	server := clsidKeyPrefix + "{" + clsid + "}"
	want := strings.Join([]string{
		aumidKeyPrefix + aumid + `\` + customActivatorValue + "={" + clsid + "}",
		aumidKeyPrefix + aumid + `\DisplayName=notes`,
		aumidKeyPrefix + aumid + `\` + aumidMarker + "=1",
		server + `\LocalServer32\=` + cmd,
		server + `\` + aumidMarker + "=1",
	}, "\n")
	if got := reg.Dump(); got != want {
		t.Errorf("registry:\n%s\nwant:\n%s", got, want)
	}
	writes := reg.Writes()
	if changed, err := registerToastActivator(reg, aumid, clsid, cmd); changed || err != nil || reg.Writes() != writes {
		t.Errorf("same registration again: changed %v, err %v, %d writes", changed, err, reg.Writes()-writes)
	}
	moved := toastServerCommand(`D:\Apps\Notes\notes.exe`)
	if changed, err := registerToastActivator(reg, aumid, clsid, moved); !changed || err != nil || reg.Writes() != writes+1 {
		t.Errorf("moved executable: changed %v, err %v, %d writes", changed, err, reg.Writes()-writes)
	}
	if v, _, _ := reg.String(server+`\LocalServer32`, ""); v != moved {
		t.Errorf("LocalServer32 = %q after the move, want %q", v, moved)
	}

	// An installer registered the server itself: its key is left alone,
	// and the AUMID still names the CLSID.
	reg = &assoc.MemRegistry{}
	_ = reg.SetString(server+`\LocalServer32`, "", `"C:\Notes\notes.exe" -ToastActivated -fromInstaller`)
	if _, _, err := registerAUMID(reg, aumid, "notes", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := registerToastActivator(reg, aumid, clsid, cmd); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := reg.String(server+`\LocalServer32`, ""); !strings.HasSuffix(v, "-fromInstaller") {
		t.Errorf("an installer's LocalServer32 was replaced by %q", v)
	}
	if names, _ := reg.ValueNames(server); len(names) != 0 {
		t.Errorf("an installer's CLSID key got values %v", names)
	}
	if v, _, _ := reg.String(aumidKeyPrefix+aumid, customActivatorValue); v != "{"+clsid+"}" {
		t.Errorf("CustomActivator = %q", v)
	}
}

// toastDoc is the part of the toast schema the tests read back.
type toastDoc struct {
	XMLName xml.Name `xml:"toast"`
	Launch  string   `xml:"launch,attr"`
	Binding struct {
		Template string   `xml:"template,attr"`
		Texts    []string `xml:"text"`
		Images   []struct {
			Placement string `xml:"placement,attr"`
			Src       string `xml:"src,attr"`
		} `xml:"image"`
	} `xml:"visual>binding"`
	Actions []struct {
		Content   string `xml:"content,attr"`
		Arguments string `xml:"arguments,attr"`
	} `xml:"actions>action"`
}

func parseToast(t *testing.T, s string) toastDoc {
	t.Helper()
	var d toastDoc
	if err := xml.Unmarshal([]byte(s), &d); err != nil {
		t.Fatalf("toast XML does not parse: %v\n%s", err, s)
	}
	return d
}

func TestToastXML(t *testing.T) {
	c := toastContent{
		ID: 7, Run: "kx3j9a", Title: `Fish & "Chips" <now>`, Body: "line one\nline two\x01", Image: "file:///C:/t/a%20b.png",
		Actions: []platform.NotificationAction{{ID: "open", Label: "Open & see"}, {ID: "x&y", Label: ""}},
	}
	s := c.xml()
	d := parseToast(t, s)
	if d.Launch != "tela-notification=7&run=kx3j9a" || d.Binding.Template != "ToastGeneric" {
		t.Errorf("launch %q, template %q", d.Launch, d.Binding.Template)
	}
	if want := []string{`Fish & "Chips" <now>`, "line one\nline two\uFFFD"}; strings.Join(d.Binding.Texts, "|") != strings.Join(want, "|") {
		t.Errorf("texts = %q, want %q", d.Binding.Texts, want)
	}
	if len(d.Binding.Images) != 1 || d.Binding.Images[0].Placement != "appLogoOverride" || d.Binding.Images[0].Src != c.Image {
		t.Errorf("images = %+v", d.Binding.Images)
	}
	if len(d.Actions) != 2 || d.Actions[0].Content != "Open & see" || d.Actions[0].Arguments != "tela-notification=7&run=kx3j9a&action=open" ||
		d.Actions[1].Content != "x&y" || d.Actions[1].Arguments != toastArguments(7, "kx3j9a", "x&y", "") {
		t.Errorf("actions = %+v", d.Actions)
	}

	for _, tc := range []struct {
		title, body string
		want        []string
	}{
		{"Only", "", []string{"Only"}},
		{"", "Body", []string{"Body"}},
		{"", "", []string{" "}},
	} {
		d := parseToast(t, toastContent{ID: 1, Title: tc.title, Body: tc.body}.xml())
		if strings.Join(d.Binding.Texts, "|") != strings.Join(tc.want, "|") || len(d.Actions) != 0 || len(d.Binding.Images) != 0 {
			t.Errorf("title %q body %q: texts %q, %d actions, %d images", tc.title, tc.body, d.Binding.Texts, len(d.Actions), len(d.Binding.Images))
		}
	}

	// The links survive the attributes of the XML.
	for _, l := range awkwardLinks {
		d := parseToast(t, toastContent{ID: 7, Run: "r", Title: "t", Open: l, Actions: []platform.NotificationAction{{ID: "a", Label: "A", Open: l}}}.xml())
		if len(d.Actions) != 1 {
			t.Fatalf("link %q: actions %+v", l, d.Actions)
		}
		body, ok1 := parseToastArguments(d.Launch)
		button, ok2 := parseToastArguments(d.Actions[0].Arguments)
		if !ok1 || !ok2 || body != (toastArgs{7, "r", "", l}) || button != (toastArgs{7, "r", "a", l}) {
			t.Errorf("link %q came back as %+v and %+v", l, body, button)
		}
	}

	var many []platform.NotificationAction
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		many = append(many, platform.NotificationAction{ID: id, Label: id})
	}
	if d := parseToast(t, toastContent{ID: 1, Title: "t", Actions: many}.xml()); len(d.Actions) != maxToastActions {
		t.Errorf("%d actions in the XML, want %d", len(d.Actions), maxToastActions)
	}
}

// TestToastLongText: a long text does not make a toast that Windows refuses, for
// its buttons and links would go with it, and is cut between characters.
func TestToastLongText(t *testing.T) {
	for _, tc := range []struct {
		s, want string
	}{
		{"", ""}, {"abcd", "abcd"}, {"abcde", "abc…"}, {"🎉🎉🎉🎉", "🎉🎉🎉🎉"}, {"🎉🎉🎉🎉🎉", "🎉🎉🎉…"},
		{`"&<>"`, `"&<…`}, {"a\xffbcde", "a\xffb…"},
	} {
		if got := toastText(tc.s, 4); got != tc.want {
			t.Errorf("toastText(%q, 4) = %q, want %q", tc.s, got, tc.want)
		}
	}
	// The most that a notification can carry besides its texts: a link of the
	// longest for the toast and each button, percent-encoded.
	link := "notes:" + strings.Repeat("é", 253)
	if err := platform.CheckNotificationLink(link); err != nil {
		t.Fatal(err)
	}
	full := toastContent{ID: 4_000_000_000, Run: toastRun(time.Now()), Open: link}
	for i := range maxToastActions {
		full.Actions = append(full.Actions, platform.NotificationAction{ID: string(rune('1' + i)), Label: "A button", Open: link})
	}
	for _, r := range []string{"a", "あ", "🎉", `"`, "\n", "\x00"} {
		c := toastContent{ID: 1, Title: strings.Repeat(r, 50_000), Body: strings.Repeat(r, 50_000), Open: "notes:open?id=1",
			Actions: []platform.NotificationAction{{ID: "1", Label: "Open", Open: "notes:open?id=1"}, {ID: "2", Label: "Later"}}}
		s := c.xml()
		d := parseToast(t, s)
		if len(s) > 5000 { // what Microsoft documents
			t.Errorf("a toast full of %q takes %d bytes", r, len(s))
		}
		if a, ok := parseToastArguments(d.Launch); !ok || a.open != c.Open || len(d.Actions) != 2 || len(d.Binding.Texts) != 2 ||
			utf8.RuneCountInString(d.Binding.Texts[0]) != maxToastTitle || utf8.RuneCountInString(d.Binding.Texts[1]) != maxToastBody {
			t.Errorf("a toast full of %q lost something: %s", r, s)
		}
		c.Open, c.Actions = full.Open, full.Actions
		if s := c.xml(); r != `"` && r != "\n" && len(s) > 12_000 { // what Windows 11 shows
			t.Errorf("a toast full of %q with the longest links takes %d bytes", r, len(s))
		}
	}
}

func TestFileURI(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\a b\x.png`:         "file:///C:/Users/a%20b/x.png",
		`C:\t\100%#.png`:             "file:///C:/t/100%25%23.png",
		`\\server\share\icons\x.png`: "file://server/share/icons/x.png",
		`D:\Ünïcode\x.png`:           "file:///D:/%C3%9Cn%C3%AFcode/x.png",
	} {
		if got := fileURI(in); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestToastEvents(t *testing.T) {
	type out struct {
		ev       platform.NotificationEvent
		report   bool
		finished bool
	}
	for _, tc := range []struct {
		name string
		in   toastEvent
		want out
	}{
		{"body", toastEvent{id: 2, kind: toastActivated, args: "tela-notification=2"}, out{platform.NotificationEvent{ID: 2, Kind: platform.NotificationActivated}, true, true}},
		{"button", toastEvent{id: 2, kind: toastActivated, args: "tela-notification=2&action=save"}, out{platform.NotificationEvent{ID: 2, Kind: platform.NotificationActionInvoked, Action: "save"}, true, true}},
		{"foreign arguments", toastEvent{id: 2, kind: toastActivated, args: "something"}, out{platform.NotificationEvent{ID: 2, Kind: platform.NotificationActivated}, true, true}},
		{"user closed", toastEvent{id: 3, kind: toastDismissed, reason: toastUserCanceled}, out{platform.NotificationEvent{ID: 3, Kind: platform.NotificationClosed}, true, true}},
		{"hidden", toastEvent{id: 3, kind: toastDismissed, reason: toastApplicationHidden}, out{platform.NotificationEvent{ID: 3, Kind: platform.NotificationClosed}, true, true}},
		{"timed out", toastEvent{id: 3, kind: toastDismissed, reason: toastTimedOut}, out{platform.NotificationEvent{ID: 3}, false, false}},
		{"failed", toastEvent{id: 4, kind: toastFailed}, out{platform.NotificationEvent{ID: 4, Kind: platform.NotificationClosed}, true, true}},
	} {
		ev, report, finished := tc.in.notificationEvent()
		if got := (out{ev, report, finished}); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestRegisterAUMID(t *testing.T) {
	reg := &assoc.MemRegistry{}
	key := aumidKeyPrefix + "dev.telaui.notes"
	owned, changed, err := registerAUMID(reg, "dev.telaui.notes", "notes", `C:\c\icon.png`)
	if err != nil || !owned || !changed {
		t.Fatalf("first registration: owned %v changed %v err %v", owned, changed, err)
	}
	for name, want := range map[string]string{aumidMarker: "1", "DisplayName": "notes", "IconUri": `C:\c\icon.png`} {
		if v, ok, _ := reg.String(key, name); !ok || v != want {
			t.Errorf("%s = %q, %v; want %q", name, v, ok, want)
		}
	}
	writes := reg.Writes()
	if _, changed, err := registerAUMID(reg, "dev.telaui.notes", "notes", `C:\c\icon.png`); changed || err != nil || reg.Writes() != writes {
		t.Errorf("same registration again: changed %v err %v, %d writes", changed, err, reg.Writes()-writes)
	}
	// No icon this time: the registered one stays.
	if _, changed, _ := registerAUMID(reg, "dev.telaui.notes", "Notes", ""); !changed {
		t.Errorf("new display name: not changed")
	}
	if v, _, _ := reg.String(key, "IconUri"); v != `C:\c\icon.png` {
		t.Errorf("IconUri = %q after a registration without an icon", v)
	}

	// Someone else's key is left alone.
	other := aumidKeyPrefix + "com.example.installed"
	_ = reg.SetString(other, "DisplayName", "Installed")
	_ = reg.SetString(other, "CustomActivator", "{00000000-0000-0000-0000-000000000001}")
	writes = reg.Writes()
	owned, changed, err = registerAUMID(reg, "com.example.installed", "installed", `C:\x.png`)
	if owned || changed || err != nil || reg.Writes() != writes {
		t.Errorf("foreign key: owned %v changed %v err %v, %d writes", owned, changed, err, reg.Writes()-writes)
	}
}

func TestToastIconCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "icons")
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(1, 1, color.NRGBA{R: 200, A: 255})
	now := time.Now()
	p1, err := writeToastIcon(dir, img, now)
	if err != nil {
		t.Fatalf("writeToastIcon: %v", err)
	}
	p2, err := writeToastIcon(dir, img, now)
	if err != nil || p2 != p1 {
		t.Errorf("same image again: %q, %v; want %q", p2, err, p1)
	}
	img.SetNRGBA(2, 2, color.NRGBA{G: 200, A: 255})
	p3, err := writeToastIcon(dir, img, now)
	if err != nil || p3 == p1 {
		t.Errorf("another image: %q, %v", p3, err)
	}
	old := now.Add(-toastIconMaxAge - time.Hour)
	for _, p := range []string{p1, p3} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	// keep compares paths ignoring case, as Windows file names are.
	pruneToastIcons(dir, []string{strings.ToUpper(p3)}, now)
	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Errorf("old icon %s not pruned (%v)", p1, err)
	}
	if _, err := os.Stat(p3); err != nil {
		t.Errorf("kept icon %s pruned: %v", p3, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file %s left", e.Name())
		}
	}
}

func TestToastGroup(t *testing.T) {
	a, b := toastGroup(time.Unix(0, 1)), toastGroup(time.Unix(1, 0))
	if a == b || !strings.HasPrefix(a, "tela-") || len(b) > 64 {
		t.Errorf("toastGroup = %q, %q", a, b)
	}
}
