package telatest

import "github.com/kuronosu/tela/internal/platform/headless"

// What a browser and a phone have beside a desktop's services, in tests
// (ADR-370).

// UnsavedChanges reports whether the app says that one of its windows has
// changes the user did not save (tela.UseUnsavedChanges), after settling the
// app: a browser asks then before the user leaves the page.
//
//	app.Type(telatest.ByRole("textbox", "Text"), "a line")
//	if !app.UnsavedChanges() {
//	    t.Error("the page can be closed without a question")
//	}
func (a *App) UnsavedChanges() bool {
	a.tb.Helper()
	a.settleAfter()
	for _, w := range a.host.Windows() {
		if w, ok := w.(*headless.Window); ok && w.Unsaved() {
			return true
		}
	}
	return false
}
