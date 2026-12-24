package main

import (
	"fmt"
	"strings"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// TaskDialog edits the title, the note and the team of a task in a
// kit.Dialog opened by state (a menu or a button opens it, so it has no
// trigger). Its controls are bound to the fields of a draft that its owner
// keeps, set from the task each time the dialog opens; OnSave gets it. A
// task with no title cannot be saved. The same dialog writes a new task.
type TaskDialog struct {
	Open                       bool
	SetOpen                    func(bool)
	Draft                      *tela.Value[Task]
	Title, Description, Submit string
	OnSave                     func(Task)
}

func (p TaskDialog) Build() tela.Node {
	open := p.Open
	invalid := strings.TrimSpace(p.Draft.Get().Title) == ""
	errText := ""
	if invalid {
		errText = "Give the task a title."
	}
	save := func() {
		t := p.Draft.Latest()
		t.Title = strings.TrimSpace(t.Title)
		p.SetOpen(false)
		p.OnSave(t)
	}
	items := make([]kit.SelectItem[string], len(tags))
	for i, t := range tags {
		items[i] = kit.SelectItem[string]{Value: t, Label: t}
	}
	return kit.Dialog{
		Open: &open, OnOpenChange: p.SetOpen,
		Title:       p.Title,
		Description: p.Description,
		Children: Div(Class("flex flex-col gap-4"),
			kit.Field{Label: "Title", Error: errText, Children: kit.Input{
				Bind: p.Draft.Field(func(t *Task) *string { return &t.Title }), AutoFocus: true,
			}},
			kit.Field{Label: "Note", Children: kit.Textarea{
				Bind: p.Draft.Field(func(t *Task) *string { return &t.Note }), Class: "min-h-20",
			}},
			kit.Field{Label: "Team", Children: kit.Select[string]{
				Items: items, Bind: p.Draft.Field(func(t *Task) *string { return &t.Tag }), Class: "w-full",
			}},
		),
		Footer: Fragment(
			kit.Button{Variant: kit.Outline, OnClick: func() { p.SetOpen(false) }, Text: "Cancel"},
			kit.Button{Disabled: invalid, OnClick: save, Text: p.Submit},
		),
	}
}

// DeleteDialog asks before a task is removed from the board.
type DeleteDialog struct {
	Open    bool
	SetOpen tela.Setter[bool]
	ID      int
	Title   string
	Actions sprintState
}

func (p DeleteDialog) Build() tela.Node {
	open := p.Open
	return kit.AlertDialog{
		Open: &open, OnOpenChange: p.SetOpen.Set,
		Title:       "Delete this task?",
		Description: fmt.Sprintf("%q will be removed from the board. This cannot be undone.", p.Title),
		Action:      "Delete task",
		Destructive: true,
		OnAction:    func() { p.Actions.Remove(p.ID) },
	}
}

// NewTask is the dialog that writes a new task into the column that the
// composer says. Its draft starts empty each time it opens.
type NewTask struct {
	Compose composer
	Actions sprintState
}

func (p NewTask) Build() tela.Node {
	col, open := p.Compose.Column()
	empty := Task{Tag: "Product"}
	draft := tela.UseValue(empty)
	// A new opening starts from an empty draft, before it is painted.
	tela.UseLayoutEffect(func() func() {
		if open {
			draft.Set(empty)
		}
		return nil
	}, open)
	return TaskDialog{
		Open: open, Draft: draft,
		SetOpen: func(open bool) {
			if !open {
				p.Compose.Close()
			}
		},
		Title: "New task", Description: "It goes to the end of " + columnNames[col] + ".", Submit: "Create task",
		OnSave: func(t Task) { p.Actions.Add(t, col) },
	}
}
