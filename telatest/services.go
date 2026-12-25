package telatest

import (
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// What a browser and a phone have beside a desktop's services, in tests
// (ADR-370).

// UnsavedChanges reports whether the app says that one of its windows has
// changes the user did not save (tela.UseUnsavedChanges), after settling the
// app: a browser asks then before the user leaves the page.
//
//	app.Fill(telatest.ByRole("textbox", "Text"), "a line")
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

// ShareSheets returns what the share sheets open now have (desktop.Share),
// oldest first, after settling the app.
func (a *App) ShareSheets() []desktop.ShareData {
	a.tb.Helper()
	a.settleAfter()
	var out []desktop.ShareData
	for _, d := range a.backend.OpenDialogs() {
		if d.Kind == headless.DialogShare {
			out = append(out, desktop.ShareData{Title: d.Share.Title, Text: d.Share.Text, URL: d.Share.URL, Files: d.Share.Files})
		}
	}
	return out
}

// AnswerShare answers the oldest open share sheet as the user would: shared, or
// canceled. The app's callback runs and the app settles. It fails the test when
// no sheet is open. (A system without one is App.Unsupported(telatest.Sharing).)
//
//	app.Click(telatest.ByRole("button", "Share"))
//	app.AnswerShare(true)
func (a *App) AnswerShare(shared bool) {
	a.tb.Helper()
	a.settleAfter()
	for _, d := range a.backend.OpenDialogs() {
		if d.Kind == headless.DialogShare {
			a.backend.AnswerDialog(d.ID, headless.DialogResponse{Shared: shared})
			a.settleAfter()
			return
		}
	}
	a.fatalf("AnswerShare: no share sheet is open (the app's desktop.Share was not called, or was answered already)")
}

// KeepsAwake reports whether the app keeps the screen on (desktop.UseKeepAwake,
// and package video while a video plays), after settling the app.
func (a *App) KeepsAwake() bool {
	a.tb.Helper()
	a.settleAfter()
	return a.backend.KeptAwake()
}

// SetOnline plays the network going away (false) or coming back (desktop.UseOnline,
// and the queries of package web), and settles the app. It is there at first.
func (a *App) SetOnline(online bool) {
	a.tb.Helper()
	a.mustRun()
	a.backend.SetOnline(online)
	a.settleAfter()
}

// Badge returns the number on the app's icon (desktop.SetBadge), 0 for none,
// after settling the app.
func (a *App) Badge() int {
	a.tb.Helper()
	a.settleAfter()
	return a.backend.Badge()
}
