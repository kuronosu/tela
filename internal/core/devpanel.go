//go:build teladev

package core

import (
	"strings"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/style"
)

// The panels of tela dev in the app itself, for a phone (devrun_phone.go): the
// one of tela dev's window is drawn by tela dev (ADR-117). They are children of
// the root beside the app's, in fixed colors, since the theme is the app's.

// devPanels are the panels that a tree shows.
type devPanels struct {
	// crash is how the previous run of this build ended. While it is shown the
	// app is not mounted: what it does as it starts may be what crashed.
	crash string
	// problem is over the app: the build that failed, and why.
	problem devloop.Problem
}

type (
	devCrashKey   struct{}
	devProblemKey struct{}
)

// devRootKids is the root's children with the panels in them.
func (t *Tree) devRootKids(kids []node) []node {
	d := t.devState()
	if d == nil {
		return kids
	}
	if d.panels.crash != "" {
		kids[0] = nodeOf(ComponentProps(devCrashPanel, d.panels.crash, Key(devCrashKey{})), "the crash is")
	}
	if d.panels.problem != (devloop.Problem{}) {
		kids = append(kids, nodeOf(ComponentProps(devProblemPanel, d.panels.problem, Key(devProblemKey{})), "the problem is"))
	}
	return kids
}

// setDevPanels changes the panels, on the UI thread.
func (t *Tree) setDevPanels(change func(*devPanels)) {
	d := t.devStateMake()
	was := d.panels
	if change(&d.panels); d.panels == was || t.root == nil {
		return
	}
	t.withBuildLock(func() { t.update(t.root, t.rootNode()) })
	t.syncModal()
	t.dirty()
}

// devCrashed reports whether t shows a crash in place of the app.
func (t *Tree) devCrashed() bool {
	d := t.devState()
	return d != nil && d.panels.crash != ""
}

func devCrashPanel(text string) Node {
	t := currentElement("devCrashPanel").tree
	return Portal(Primitive(style.KindDiv, Role("alert"), Class("fixed inset-0 flex flex-col bg-[#09090b] text-left font-sans"),
		devPanelHead("The app crashed", "Save a change to install it, or open this build again."),
		devPanelLines(text),
		Primitive(style.KindButton, FieldType("button"),
			Class("m-4 h-12 shrink-0 rounded-xl bg-[#fafafa] text-[16px] font-semibold text-[#09090b] active:bg-[#a1a1aa]"),
			On("click", func(MouseEvent) { t.setDevPanels(func(p *devPanels) { p.crash = "" }) }),
			Text("Open the app"))))
}

func devProblemPanel(p devloop.Problem) Node {
	t := currentElement("devProblemPanel").tree
	return Portal(Primitive(style.KindDiv, Role("alert"),
		Class("fixed inset-x-0 bottom-0 flex max-h-[60%] flex-col rounded-t-2xl border-t-2 border-[#ef4444] bg-[#09090b] text-left font-sans"),
		devPanelHead(p.Title, p.Note),
		Primitive(style.KindButton, FieldType("button"), AriaLabel("Dismiss"),
			Class("absolute right-2 top-2 flex size-11 items-center justify-center rounded-xl text-[24px] leading-none text-[#e4e4e7] active:bg-[#3f3f46]"),
			On("click", func(MouseEvent) { t.setDevPanels(func(p *devPanels) { p.problem = devloop.Problem{} }) }),
			Text("\u00d7")),
		devPanelLines(p.Text)))
}

func devPanelHead(title, note string) Node {
	return Primitive(style.KindDiv, Class("flex shrink-0 flex-col gap-1 py-3 pl-4 pr-14"),
		Primitive(style.KindDiv, Class("text-[17px] font-semibold leading-6 text-[#f87171]"), Text(title)),
		Primitive(style.KindDiv, Class("text-[14px] leading-5 text-[#d4d4d8]"), Text(note)))
}

// devPanelLines is the output of the compiler or the stack of a panic, whose
// frames of Go's and Tela's are dim.
func devPanelLines(text string) Node {
	kids := []Child{Class("min-h-0 flex-auto overflow-y-auto border-y border-[#27272a] bg-[#18181b] px-4 py-3 font-mono text-[12px] leading-[17px]")}
	for i, l := range devloop.ProblemLines(text) {
		class := "min-h-[17px] whitespace-pre-wrap wrap-anywhere text-[#e4e4e7]"
		if l.Dim {
			class = strings.Replace(class, "e4e4e7", "71717a", 1)
		}
		kids = append(kids, Primitive(style.KindDiv, Key(i), Class(class), Text(l.Text)))
	}
	return Primitive(style.KindDiv, kids...)
}
