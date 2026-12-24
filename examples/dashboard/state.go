package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// The states that several parts of the page use. A view reads one with its
// getters in its Build and changes it with its methods, never by setting a
// Value. Each is a struct of Values made by a hook: copies are == and share
// the Values, so a view that gets one is not built again with its parent.
// What one component alone uses is a tela.UseState in it.

// sprintState is the Sprint on the screen, and what can be done with it. Its
// actions tell the user what happened.
type sprintState struct {
	sprint *tela.Value[Sprint]
	toast  kit.ToastHandle
}

// useSprint makes the state. It is a hook.
func useSprint() sprintState {
	return sprintState{sprint: tela.UseValue(initialSprint), toast: kit.UseToast()}
}

// Get is the sprint, for a build.
func (s sprintState) Get() Sprint { return s.sprint.Get() }

// Add writes a new task at the end of a column.
func (s sprintState) Add(t Task, col int) {
	next, err := s.sprint.Latest().Add(t, col)
	if err != nil {
		s.toast.Error(err.Error())
		return
	}
	s.sprint.Set(next)
	s.toast.Success("Task created", kit.ToastDescription(t.Title))
}

// Edit replaces what a task says.
func (s sprintState) Edit(id int, t Task) {
	s.sprint.Update(func(sp Sprint) Sprint { return sp.Edit(id, t) })
	s.toast.Success("Task updated", kit.ToastDescription(t.Title))
}

// Move takes a card to where it was dropped. It says nothing: the card is
// there to be seen.
func (s sprintState) Move(id int, to Target) {
	s.sprint.Update(func(sp Sprint) Sprint { return sp.Move(id, to) })
}

// MoveTo sends a card to the end of another column, from its menu.
func (s sprintState) MoveTo(id, col int) {
	title := s.sprint.Latest().Tasks[id].Title
	s.Move(id, Target{Col: col, Valid: true})
	s.toast.Success("Moved to "+columnNames[col], kit.ToastDescription(title))
}

// SetDone finishes a task, or opens it again.
func (s sprintState) SetDone(id int, on bool) {
	s.sprint.Update(func(sp Sprint) Sprint { return sp.SetDone(id, on) })
}

// Remove deletes a task.
func (s sprintState) Remove(id int) {
	title := s.sprint.Latest().Tasks[id].Title
	s.sprint.Update(func(sp Sprint) Sprint { return sp.Remove(id) })
	s.toast.Success("Task deleted", kit.ToastDescription(title))
}

// navigation is where the user is: the view that shows, and whether the
// command palette is open over it.
type navigation struct {
	view      *tela.Value[string]
	searching *tela.Value[bool]
}

func useNavigation(view string, searching bool) navigation {
	return navigation{view: tela.UseValue(view), searching: tela.UseValue(searching)}
}

func (n navigation) View() string    { return n.view.Get() }
func (n navigation) Go(view string)  { n.view.Set(view) }
func (n navigation) Searching() bool { return n.searching.Get() }
func (n navigation) Search()         { n.searching.Set(true) }
func (n navigation) CloseSearch()    { n.searching.Set(false) }

// Shortcut handles the page's keys: Ctrl+K (Cmd on macOS) opens the palette,
// and Ctrl+1, 2 and 3 go to the views.
func (n navigation) Shortcut(e tela.KeyboardEvent) {
	if !e.CmdOrCtrl() || e.Alt || e.Shift {
		return
	}
	switch e.Key {
	case "k":
		n.Search()
	case "1", "2", "3":
		n.Go(views[e.Key[0]-'1'].ID)
	default:
		return
	}
	e.PreventDefault()
}

// composer is the New task dialog, which the sprint strip, every column and
// a command open.
type composer struct {
	column *tela.Value[int] // of the new task, -1 while closed
}

func useComposer() composer { return composer{column: tela.UseValue(-1)} }

// Column is the column that the new task goes to, and whether the dialog is
// open. A closed dialog answers To do.
func (c composer) Column() (col int, open bool) {
	col = c.column.Get()
	return max(col, 0), col >= 0
}

func (c composer) Open(col int) { c.column.Set(col) }
func (c composer) Close()       { c.column.Set(-1) }

// reports is the report dialog, which a command and the Pulse pane open, and
// the weekly report it sets up.
type reports struct {
	dialog *tela.Value[string] // "new", "weekly" or "" while closed
	weekly *tela.Value[bool]   // the report goes out every Monday
	toast  kit.ToastHandle
}

func useReports(dialog string) reports {
	return reports{dialog: tela.UseValue(dialog), weekly: tela.UseValue(true), toast: kit.UseToast()}
}

func (r reports) Dialog() string { return r.dialog.Get() }
func (r reports) Weekly() bool   { return r.weekly.Get() }
func (r reports) New()           { r.dialog.Set("new") }
func (r reports) EditWeekly()    { r.dialog.Set("weekly") }
func (r reports) Close()         { r.dialog.Set("") }

// Save takes what the dialog's form says and closes it.
func (r reports) Save(dialog, name, format string, weekly bool) {
	r.Close()
	r.weekly.Set(weekly)
	if dialog == "weekly" {
		r.toast.Success("Weekly report saved", kit.ToastDescription(name+", "+format))
	} else {
		r.toast.Success("Report queued: " + name)
	}
}
