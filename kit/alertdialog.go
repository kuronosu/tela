// Portions of this file follow shadcn/ui, alert-dialog.tsx (apps/v4/registry/new-york-v4/ui) at the commit
// kit.ShadcnCommit (https://github.com/shadcn-ui/ui), Copyright (c) 2023 shadcn,
// licensed under the MIT License.
// See THIRD_PARTY.md.

package kit

import (
	"cmp"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
)

// AlertDialogStyle is the recipe of [AlertDialog] (shadcn/ui's
// AlertDialogOverlay, AlertDialogContent, AlertDialogHeader,
// AlertDialogTitle, AlertDialogDescription and AlertDialogFooter). Its
// Positioner, Overlay and Exit work as the ones of [DialogStyle].
type AlertDialogStyle struct {
	Positioner  string
	Overlay     string
	OverlayExit string
	// Root is the panel; Sizes adds the width of the size (the default and
	// Sm), and Exit is what the panel transitions to as it closes.
	Root  string
	Sizes map[Size]string
	Exit  string
	// Header holds the title and the description, HeaderSizes adds the
	// alignment of the size: shadcn centers the text, and aligns it to the
	// start of the default size from the sm breakpoint up.
	Header      string
	HeaderSizes map[Size]string
	Title       string
	Description string
	// Footer is the row of the two buttons, FooterSizes adds the size's
	// layout (two equal columns for Sm).
	Footer      string
	FooterSizes map[Size]string
}

func init() {
	defaultStyle.AlertDialog = AlertDialogStyle{
		Positioner:  "fixed inset-0 z-50 flex items-center justify-center p-4",
		Overlay:     "absolute inset-0 bg-black/50 transition-opacity duration-150 starting:opacity-0",
		OverlayExit: "opacity-0",
		Root: "relative grid w-full gap-4 rounded-lg border border-border bg-background p-6 shadow-lg " +
			"transition duration-200 starting:scale-95 starting:opacity-0",
		Sizes: map[Size]string{
			"": "max-w-lg",
			Sm: "max-w-xs",
		},
		Exit:   "scale-95 opacity-0",
		Header: "grid grid-rows-[auto_1fr] place-items-center gap-1.5 text-center",
		HeaderSizes: map[Size]string{
			"": "sm:place-items-start sm:text-start",
		},
		Title:       "text-lg font-semibold",
		Description: "text-sm text-muted-foreground",
		Footer:      "flex flex-col-reverse gap-2 sm:flex-row sm:justify-end",
		FooterSizes: map[Size]string{
			Sm: "grid grid-cols-2",
		},
	}
}

// AlertDialog is a modal dialog that interrupts the user with a question
// that needs an answer, shadcn/ui's AlertDialog: a title, a description and
// two buttons, Cancel and Action. It has the alertdialog role, takes the
// focus on its first button (Cancel, so that Enter never confirms by
// accident), and, unlike a [Dialog], is not closed by a press on the scrim:
// only the buttons and Escape close it.
//
//	kit.AlertDialog{
//	    Trigger:     kit.Button{Variant: kit.Outline, Text: "Delete project"},
//	    Title:       "Are you absolutely sure?",
//	    Description: "This action cannot be undone. The project and its deployments are deleted.",
//	    Action:      "Delete",
//	    Destructive: true,
//	    OnAction:    deleteProject,
//	}
//
// Cancel and Action are the labels of the two buttons; nil is the built-in
// labels "tela.alertdialog.cancel" and ".continue" of [tela.Labels]
// ("Cancel" and "Continue") in the component's locale. A slot may be any component, such as a label with an
// icon. The buttons are [Button]s: Action is the default variant, or
// Destructive with Destructive set, and Cancel is the outline variant;
// ActionClass and CancelClass add classes to them. Both close the dialog;
// OnAction and OnCancel say which was chosen. Escape closes it as Cancel
// does, without calling OnCancel.
//
// The Trigger slot is a [Trigger]. BindOpen binds the open state to a Value;
// Open, DefaultOpen and OnOpenChange are the usual controlled and
// uncontrolled pair.
type AlertDialog struct {
	// Trigger is the element that opens the dialog; nil for a dialog
	// opened only by its state.
	Trigger Trigger
	// Title and Description are the question and its explanation; both name
	// the dialog for assistive technologies.
	Title, Description string
	// TitleContent and DescriptionContent are drawn in place of Title and
	// Description, for text that is not plain.
	TitleContent, DescriptionContent tela.Component
	// Cancel and Action are the labels of the buttons, "Cancel" and
	// "Continue" in the locale's language when empty. CancelContent and
	// ActionContent are drawn in their place, for a label that is not plain
	// text.
	Cancel, Action               string
	CancelContent, ActionContent tela.Component
	// Destructive gives the Action button the destructive variant.
	Destructive bool
	// OnAction and OnCancel are called when the Action or Cancel button is
	// pressed, before the dialog closes.
	OnAction, OnCancel func()
	// Size is the default or Sm, a narrow dialog with the buttons in two
	// equal columns and centered text.
	Size Size

	// BindOpen is the open state and its change in one, in place of Open and
	// OnOpenChange: a *tela.Value, or a field of the struct in one
	// ([tela.Value.Field]). The dialog follows it, whoever changes it.
	BindOpen tela.Binding[bool]
	// Open points to the open state of a controlled dialog; nil leaves the
	// state to the dialog, which starts closed unless DefaultOpen is set.
	Open         *bool
	DefaultOpen  bool
	OnOpenChange func(open bool)
	// Disabled disables the trigger, which is then inert and dimmed by its
	// recipe; the dialog does not open. A Disabled given to the
	// trigger component itself (kit.Button{Disabled: true}) does the same.
	Disabled bool

	// Class is added after the recipe's Root classes, to the panel. The
	// other Class fields do the same for their part.
	Class            string
	OverlayClass     string
	HeaderClass      string
	TitleClass       string
	DescriptionClass string
	FooterClass      string
	CancelClass      string
	ActionClass      string
	// Props are more props for the dialog element (the panel).
	Props tela.Child

	// outer holds the props of an overlay that has the dialog as its
	// Trigger.
	outer outerTrigger
}

// WithTriggerProps makes AlertDialog a [Trigger], so that it can be the trigger
// of another overlay: a Tooltip{Trigger: kit.AlertDialog{Trigger: button, ...}} explains the button that opens the dialog. The props of the overlay go to the root
// element of AlertDialog's own Trigger, with AlertDialog's.
func (a AlertDialog) WithTriggerProps(p tela.Prop) tela.Component {
	a.outer = outerTrigger{props: p, set: true}
	return a
}

func (a AlertDialog) withTrigger(p tela.Prop, ref tela.ElementRef) tela.Component {
	a.outer = outerTrigger{props: p, ref: ref, set: true}
	return a
}

// triggerBusy forwards its Trigger's busyTrigger, so that an overlay that
// holds this one in its slot opens nothing from a loading button either.
func (a AlertDialog) triggerBusy() bool { return isBusy(a.Trigger) }

// Build returns the trigger and the dialog's portal.
func (a AlertDialog) Build() tela.Node {
	a.Open, a.OnOpenChange = openState("AlertDialog", a.BindOpen, a.Open, a.OnOpenChange, a.Disabled)
	s := &UseStyle().AlertDialog
	slot := useTriggerSlot()
	trig := aria.UseOverlayTrigger(aria.OverlayTriggerOptions{
		Open: a.Open, DefaultOpen: a.DefaultOpen, OnOpenChange: a.OnOpenChange, Disabled: a.Disabled || isBusy(a.Trigger) || slot.dyn, Ref: a.outer.ref,
	})
	overlay := aria.UseOverlay(aria.OverlayOptions{Open: trig.Open, OnClose: trig.Close, Modal: true})
	dlg := aria.UseDialog(aria.DialogOptions{Role: "alertdialog", Modal: true, Ref: trig.OverlayRef})
	desc := tela.UseElementRef()
	size := pick("AlertDialog", "Size", s.Sizes, a.Size)
	f := i18n.UseFormatter() // the buttons follow the locale (ADR-251)
	a.Cancel = cmp.Or(a.Cancel, f.Label("tela.alertdialog.cancel"))
	a.Action = cmp.Or(a.Action, f.Label("tela.alertdialog.continue"))

	root := alertDialogRoot(s, a, size, a.Size, overlay.Props, dlg.Props, dlg.TitleProps, desc, trig.Close)
	return h.Fragment(
		slot.wrap(triggerOf(a.Trigger, slot.props(a.outer.merge(trig.TriggerProps)), trig.Ref)),
		outsideSlot(h.Portal(h.Presence(h.If(trig.Open,
			h.Div(cls(s.Positioner),
				h.Div(cls(s.Overlay, a.OverlayClass), h.Exit(s.OverlayExit)),
				root,
			))))),
	)
}

// alertDialogRoot returns the panel element: the hooks' props, then the
// instance's, and the parts.
func alertDialogRoot(s *AlertDialogStyle, a AlertDialog, sizeClass string, size Size,
	overlay, dialog, titleProps tela.Prop, desc tela.ElementRef, closeIt func()) tela.Node {
	kids := []tela.Child{cls(s.Root, sizeClass, a.Class), h.Exit(s.Exit), overlay, dialog, a.Props}
	title, description := textOr(a.TitleContent, a.Title), textOr(a.DescriptionContent, a.Description)
	hasDesc := description != nil && desc != (tela.ElementRef{})
	if hasDesc {
		kids = append(kids, h.AriaDescribedBy(desc))
	}
	if title != nil || description != nil {
		header := []tela.Child{cls(s.Header, s.HeaderSizes[size], a.HeaderClass)}
		if title != nil {
			header = append(header, h.H2(titleProps, cls(s.Title, a.TitleClass), title))
		}
		if description != nil {
			dk := []tela.Child{cls(s.Description, a.DescriptionClass)}
			if hasDesc {
				dk = append(dk, h.Ref(desc))
			}
			header = append(header, h.P(append(dk, description)...))
		}
		kids = append(kids, h.Div(header...))
	}

	cancel := textOr(a.CancelContent, cmp.Or(a.Cancel, tela.Label("tela.alertdialog.cancel")))
	action := textOr(a.ActionContent, cmp.Or(a.Action, tela.Label("tela.alertdialog.continue")))
	actionVariant := Default
	if a.Destructive {
		actionVariant = Destructive
	}
	onCancel, onAction := a.OnCancel, a.OnAction
	kids = append(kids, h.Div(cls(s.Footer, s.FooterSizes[size], a.FooterClass),
		Button{Variant: Outline, Type: "button", Class: a.CancelClass, Children: cancel, OnClick: func() {
			if onCancel != nil {
				onCancel()
			}
			closeIt()
		}},
		Button{Variant: actionVariant, Type: "button", Class: a.ActionClass, Children: action, OnClick: func() {
			if onAction != nil {
				onAction()
			}
			closeIt()
		}},
	))
	return h.Div(kids...)
}
