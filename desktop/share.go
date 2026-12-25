package desktop

import (
	"path/filepath"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/platform"
)

// ShareData is what [Share] gives to the system's share sheet, as the web's
// navigator.share takes it. At least one field is set; the program the user
// chooses takes of it what it can use.
type ShareData struct {
	// Title names what is shared, such as the subject of a mail.
	Title string
	Text  string
	// URL is a whole address ("https://...").
	URL string
	// Files are paths. A browser takes the common types: text, pictures, audio,
	// video and PDF.
	Files []string
}

// Share shows the system's share sheet, where the user sends s to a person or to
// another program:
//
//	func share() {
//	    err := desktop.Share(desktop.ShareData{Title: "Trip to Lisbon", URL: link}, func(shared bool, err error) {
//	        if err != nil {
//	            toast.Error("Could not share it", kit.ToastDescription(err.Error()))
//	        }
//	    })
//	    if errors.Is(err, desktop.ErrUnsupported) {
//	        desktop.WriteClipboardText(link)
//	        toast.Show("Link copied")
//	    }
//	}
//
// Call it on the UI thread, in the handler of a click or a key: a browser shows
// it only then. It returns at once; done runs later, on the UI thread, exactly
// once: with shared false and a nil error when the user canceled. The returned
// error says that no sheet is shown, and done is then never called: no running
// app, nothing to share, a file that is not there, or no share sheet for it
// (errors.Is(err, [ErrUnsupported])). On Windows, which opens the files while the
// app goes on, no sheet shows either for a file that does not open, and it is done
// that gets the error.
//
// Browsers have it on the phone, and Safari, Chrome and Edge on Windows and
// macOS too; Firefox and the browsers of Linux do not. Desktop programs have it
// on Windows 10 (1809) and later and on macOS, over the window at the pointer.
// Both take folders among the Files. On macOS a program that was chosen may not
// tell how it ended (Copy): done then runs when the next sheet is asked for, with
// true. Tests answer it with telatest's App.AnswerShare.
func Share(s ShareData, done func(shared bool, err error)) error {
	if done == nil {
		panic("desktop.Share(s, nil): pass the function that receives the outcome, such as desktop.Share(s, func(shared bool, err error) { ... })")
	}
	d, err := running("Share")
	if err != nil {
		return err
	}
	svc, ok := d.Services().(platform.ShareDesktop)
	if !ok {
		return wrap("Share", platform.ErrUnsupported)
	}
	ps := platform.Share{Parent: d.PlatformWindow(window(d, tela.WindowHandle{})), Title: s.Title, Text: s.Text, URL: s.URL}
	for _, p := range s.Files {
		abs, err := filepath.Abs(p)
		if err != nil {
			return wrap("Share", err)
		}
		ps.Files = append(ps.Files, abs)
	}
	return wrap("Share", svc.Share(ps, func(shared bool, err error) { done(shared, wrap("Share", err)) }))
}
