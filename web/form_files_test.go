//go:build !js

package web_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

type report struct {
	What  string   `json:"what"`
	Photo web.File `json:"photo"`
	Log   web.File `json:"log"`
	Icon  string   `json:"icon"`
}

const reportLimit = 3 << 20

var (
	formReport = web.Mutation[report, web.None]("formtest.report", web.MaxRequest(reportLimit))
	reportGot  atomic.Value // string
)

// said is what a handler reads of a report: the names and the first letters of
// the files.
func said(in report) string {
	file := func(f web.File) string {
		r, err := f.Open()
		if err != nil {
			return fmt.Sprintf("%s(%v)", f.Name, err)
		}
		defer r.Close()
		b, err := io.ReadAll(r)
		return fmt.Sprintf("%s(%.5s %d %v)", f.Name, b, len(b), err)
	}
	return in.What + "|" + file(in.Photo) + "|" + file(in.Log) + "|" + in.Icon
}

func init() {
	formReport.Handle(func(_ context.Context, in report) (web.None, error) {
		reportGot.Store(said(in))
		if in.What == "" {
			return web.None{}, web.Errorf(web.Invalid, "say what happened")
		}
		return web.None{}, nil
	})
}

func gotReport() string {
	got, _ := reportGot.Swap("nothing").(string)
	return got
}

var dot = tela.Icon{SVG: `<svg viewBox="0 0 24 24" fill="red"><circle cx="12" cy="12" r="10"/></svg>`}
var square = tela.Icon{SVG: `<svg viewBox="0 0 24 24" fill="blue"><path d="M2 2h20v20H2z"/></svg>`}

func reportForm() tela.Node {
	send := web.UseMutation(formReport)
	return Form(web.SubmitTo(send), Class("flex flex-col gap-4 w-80"),
		kit.Field{Label: "What", Children: kit.Input{Name: "what", DefaultValue: "It broke"}},
		kit.Field{Label: "Photo", Children: kit.FileInput{Name: "photo", Filters: []desktop.FileFilter{{Name: "Images", Patterns: []string{"*.png", "*.jpg"}}}}},
		kit.FileInput{Name: "log", AriaLabel: "Log"},
		kit.Select[string]{Name: "icon", AriaLabel: "Icon", DefaultValue: new("dot"), Items: []kit.SelectItem[string]{
			{Value: "dot", Label: "Dot", Icon: dot}, {Value: "square", Label: "Square", Icon: square}, {Value: "none", Label: "None", Group: "Others"}}},
		If(send.Err != nil, P(ID("error"), Textf("Sorry: %v", send.Err))),
		If(send.IsSuccess, P(ID("done"), Text("Sent"))),
		kit.Button{Type: "submit", Text: "Send"})
}

func reportApp() tela.App {
	theme := kit.Theme()
	return tela.App{Title: "Report", Theme: &theme, RootClass: "bg-background text-foreground p-4", Root: router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: tela.C(reportForm)})}}
}

// part is a field of a form with files: a text, or with a name a file.
type part struct{ name, file, content string }

func formData(parts ...part) (body, contentType string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, p := range parts {
		var to io.Writer
		if p.file != "" {
			to, _ = w.CreateFormFile(p.name, strings.TrimPrefix(p.file, "none:"))
		} else {
			to, _ = w.CreateFormField(p.name)
		}
		_, _ = io.WriteString(to, p.content)
	}
	_ = w.Close()
	return b.String(), w.FormDataContentType()
}

func sendFiles(h http.Handler, key string, parts ...part) *httptest.ResponseRecorder {
	_, value, _ := strings.Cut(key, "=")
	body, typ := formData(append([]part{{name: "_tela", content: strings.ReplaceAll(value, "%3A", ":")}}, parts...)...)
	return sendForm(h, "/", body, "Content-Type", typ)
}

func TestFormFiles(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	h := web.Handler(web.Pages(reportApp()))
	page := telatest.OpenPage(t, h, "/")
	page.ExpectNoProgram()
	key := formKey(t, h, "/", "formtest.report", 0)
	big := strings.Repeat("0123456789", 200<<10) // 2 MB
	const none = "(no file was chosen)"
	gotReport()
	for _, c := range []struct {
		what   string
		parts  []part
		status int
		want   string
		page   string
	}{
		{"two files", []part{{"what", "", "a\r\nb"}, {"photo", "a b.png", "PNG..."}, {"log", "x.log", ""}}, 303, "a\nb|a b.png(PNG.. 6 <nil>)|x.log( 0 <nil>)|", ""},
		{"none chosen", []part{{"what", "", "a"}, {"photo", "none:", ""}}, 303, "a|" + none + "|" + none + "|", ""},
		{"a path", []part{{"what", "", "a"}, {"photo", `C:\x\..`, "1"}}, 303, "a|file(1 1 <nil>)|" + none + "|", ""},
		{"two of a name", []part{{"what", "", "a"}, {"photo", "1", "1"}, {"photo", "2", "2"}}, 303, "a|1(1 1 <nil>)|" + none + "|", ""},
		{"on the disk", []part{{"what", "", "a"}, {"photo", "1", big}, {"log", "2", big[:900<<10]}}, 303, fmt.Sprintf("a|1(01234 %d <nil>)|2(01234 %d <nil>)|", len(big), 900<<10), ""},
		{"an error", []part{{"photo", "1", big}, {"icon", "", "square"}}, 400, fmt.Sprintf("|1(01234 %d <nil>)|%s|square", len(big), none), `<option value="square" selected>`},
		{"too large", []part{{"photo", "1", big}, {"log", "2", big}, {"what", "", "typed"}}, 413, "nothing", `value="typed"`},
		{"one too large", []part{{"what", "", "typed"}, {"photo", "1", big + big}, {"log", "2", "1"}}, 413, "nothing", `value="typed"`},
		{"a long name", []part{{"what", "", "typed"}, {"x" + big + big, "", ""}}, 413, "nothing", `value="typed"`},
		{"a long name of a file", []part{{"what", "", "typed"}, {"x", big + big, ""}}, 413, "nothing", `value="typed"`},
		{"a text for a file", []part{{"photo", "", "x"}}, 400, "nothing", "photo is not a file"},
		{"a file for a text", []part{{"what", "x", "x"}}, 400, "nothing", "what takes no file"},
	} {
		w := sendFiles(h, key, c.parts...)
		if got := gotReport(); w.Code != c.status || got != c.want || !strings.Contains(w.Body.String(), c.page) {
			t.Errorf("%s: %d and the handler got %q, want %d and %q\n%s", c.what, w.Code, got, c.status, c.want, brief(w.Body.String()))
		}
		if left, _ := os.ReadDir(temp); len(left) > 0 {
			t.Fatalf("%s: left %v", c.what, left)
		}
	}

	// Many fields take much more memory than their bytes.
	for many, status := range map[int]int{1000: 303, 1001: 413} {
		parts := slices.Repeat([]part{{"x", "", ""}}, many)
		parts[0] = part{"what", "", "typed"}
		if w := sendFiles(h, key, parts...); w.Code != status {
			t.Errorf("%d parts: %d, want %d", many, w.Code, status)
		}
		if w := sendForm(h, "/", key+"&what=typed"+strings.Repeat("&x", many-1)); w.Code != status {
			t.Errorf("%d fields: %d, want %d", many, w.Code, status)
		}
	}
	gotReport()

	// Without the token nothing is kept and the function is not called.
	name, _, _ := strings.Cut(strings.ReplaceAll(strings.TrimPrefix(key, "_tela="), "%3A", ":"), ":0:")
	body, typ := formData(part{name: "_tela", content: name + ":0:x"}, part{"what", "", "typed"}, part{"photo", "1", big})
	if w := sendForm(h, "/", body, "Content-Type", typ); gotReport() != "nothing" || w.Code != 403 || !strings.Contains(w.Body.String(), `value="typed"`) {
		t.Errorf("without a token: %d", w.Code)
	}
	// Nor is what is not one of its forms.
	for _, body := range []string{"", "--x\r\n", strings.Replace(body, "_tela", "other", 1)} {
		if w := sendForm(h, "/", body, "Content-Type", typ); w.Code != 400 && w.Code != 501 || gotReport() != "nothing" {
			t.Errorf("%.40q: %d", body, w.Code)
		}
	}
}

// The JSON of a call has the files too.
func TestFileInACall(t *testing.T) {
	s := httptest.NewServer(web.Handler())
	defer s.Close()
	web.SetServer(s.URL)
	defer web.SetServer("")
	gotReport()
	if _, err := formReport(t.Context(), report{What: "a", Photo: web.NewFile("../p.png", []byte("PNG"))}); err != nil {
		t.Fatal(err)
	}
	if got, want := gotReport(), "a|p.png(PNG 3 <nil>)|(no file was chosen)|"; got != want {
		t.Errorf("the handler got %q, want %q", got, want)
	}
	_, err := formReport(t.Context(), report{What: "a", Photo: web.NewFile("p", make([]byte, reportLimit))})
	if !errors.Is(err, web.TooLarge) {
		t.Errorf("a large one: %v", err)
	}
}

// A running program sends the file that its user chose, and reads it then.
func TestFormFilesInTheApp(t *testing.T) {
	var got []string
	in := reportApp()
	in.Root = web.WithFakes(in.Root, formReport.Fake(func(_ context.Context, in report) (web.None, error) {
		got = append(got, said(in))
		return web.None{}, nil
	}))
	app := telatest.MountApp(t, in)
	dir := t.TempDir()
	photo, large := filepath.Join(dir, "p.png"), filepath.Join(dir, "large")
	for path, size := range map[string]int{photo: 5, large: reportLimit + 1} {
		if err := os.WriteFile(path, bytes.Repeat([]byte("p"), size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const none = "(no file was chosen)"
	sent := func(want ...string) {
		t.Helper()
		app.Click(telatest.ByRole("button", "Send"))
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("sent %q, want %q", got, want)
		}
		got = nil
	}
	app.Click(telatest.ByRole("button", "Photo, No file chosen"))
	app.AnswerFileDialog(photo)
	app.Click(telatest.ByRole("button", "Photo, p.png"))
	app.AnswerFileDialog() // canceled: it stays
	sent("It broke|p.png(ppppp 5 <nil>)|" + none + "|dot")
	app.ExpectText("Sent")
	// It worked: the form is as it was.
	sent("It broke|" + none + "|" + none + "|dot")
	app.Click(telatest.ByRole("button", "Log, No file chosen"))
	app.AnswerFileDialog(large)
	sent()
	app.ExpectText("Sorry: the request of formtest.report is over its limit of 3145728 bytes (web.MaxRequest)")
	app.Click(telatest.ByRole("button", "Log, large"))
	app.AnswerFileDialog(filepath.Join(dir, "gone"))
	sent()
	app.Click(telatest.ByRole("button", "Log, gone"))
}

// A browser without JavaScript.
func TestFormFilesInChromium(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	s := httptest.NewServer(web.Handler(web.Pages(reportApp())))
	defer s.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true}, nil)
	photo := filepath.Join(t.TempDir(), "ñandú.png")
	if err := os.WriteFile(photo, bytes.Repeat([]byte("p"), 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	choose := func(name string, files ...string) {
		t.Helper()
		var doc struct {
			Root struct{ NodeID int }
		}
		p.Call("DOM.getDocument", nil, &doc)
		var found struct{ NodeID int }
		p.Call("DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": "[name=" + name + "]"}, &found)
		p.Call("DOM.setFileInputFiles", map[string]any{"files": files, "nodeId": found.NodeID}, nil)
	}
	at := func(js string) {
		t.Helper()
		var c [2]float64
		p.Eval(`(() => { const r = `+js+`.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`, &c)
		p.Click(c[0], c[1])
	}
	gotReport()
	p.Open(s.URL + "/")
	shot(t, p, "report.png")
	var accept string
	p.Eval(`document.querySelector("[name=photo]").accept`, &accept)
	if accept != ".png,.jpg" {
		t.Errorf("accept is %q", accept)
	}
	choose("photo", photo)
	at(`document.querySelector("[name=icon]")`)
	time.Sleep(200 * time.Millisecond)
	shot(t, p, "report_open.png")
	p.Press(chromium.KeyInfo{Key: "ArrowDown", Code: "ArrowDown", VK: 40}, 0)
	p.Press(chromium.Enter, 0)
	shot(t, p, "report_chosen.png")
	at(`document.querySelector("[type=submit]")`)
	p.Wait(`document.querySelector("[name=photo]")?.files.length == 0`, 10*time.Second)
	if got, want := gotReport(), "It broke|ñandú.png(ppppp 2097152 <nil>)|(no file was chosen)|square"; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}

	// More than the server takes: the page says so, with what was typed.
	if err := os.WriteFile(photo, bytes.Repeat([]byte("p"), 12<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	choose("photo", photo)
	at(`document.querySelector("[type=submit]")`)
	p.Wait(`document.getElementById("error")?.textContent.includes("is over its limit")`, 10*time.Second)
	shot(t, p, "report_large.png")
	if got := gotReport(); got != "nothing" {
		t.Errorf("the handler got %q", got)
	}
}
