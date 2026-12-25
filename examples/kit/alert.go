package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Alert page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

// RetryAlert is a destructive alert whose Action has a Retry button (loading
// for two seconds when pressed) and an icon button that dismisses the alert;
// once dismissed a button brings it back.
type RetryAlert struct {
	Title, Description, Retry, Dismiss, Again string
}

func (a RetryAlert) Build() tela.Node {
	open, setOpen := tela.UseState(true)
	if !open {
		return Div(Class("flex"), kit.Button{Variant: kit.Outline, Size: kit.Sm, Text: a.Again,
			OnClick: func() { setOpen.Set(true) }})
	}
	return kit.Alert{
		Variant: kit.Destructive, Icon: icons.CircleAlert, Title: a.Title, Description: a.Description,
		// The action is wider than the 72 px the alert keeps for one button.
		Class: "pe-36",
		Action: Div(Class("flex items-center gap-1"),
			SaveButton{Variant: kit.Outline, Size: kit.Xs, Label: a.Retry},
			kit.Button{Variant: kit.Ghost, Size: kit.IconXs, Icon: icons.X, AriaLabel: a.Dismiss, OnClick: func() { setOpen.Set(false) }}),
	}
}

func alertPage() tela.Node {
	tr := useTr()
	return grid(
		demo(tr("alert.defaultDemo", "Default"), tr("alert.defaultNote", "An icon, a title and a description. Its role is alert, so a screen reader announces it when it appears."), col,
			kit.Alert{Icon: icons.Info, Title: tr("alert.heads", "Heads up!"), Description: tr("alert.headsText", "You can add components to your app with kit.")},
		),
		demo(tr("alert.destructiveDemo", "Destructive"), tr("alert.destructiveNote", "For an error the user has to act on."), col,
			kit.Alert{Variant: kit.Destructive, Icon: icons.CircleAlert, Title: tr("alert.payment", "Unable to process your payment."), Description: tr("alert.paymentText", "Please verify your billing information and try again.")},
		),
		demo(tr("alert.titleOnlyDescriptionOnlyDemo", "Title only, description only"), tr("alert.titleOnlyDescriptionOnlyNote", "Either slot may be left out; the icon stays level with the first line."), col,
			kit.Alert{Icon: icons.Check, Title: tr("alert.saved", "Your changes were saved.")},
			kit.Alert{Icon: icons.Mail, Description: tr("alert.sent", "We sent a confirmation to your email address.")},
			kit.Alert{Title: tr("alert.plain", "No icon, only a title")},
		),
		demo(tr("alert.severalLinesDemo", "Several lines"), tr("alert.severalLinesNote", "The description may be a few paragraphs, and it wraps under the title, not under the icon."), col,
			kit.Alert{Icon: icons.CircleCheck, Title: tr("alert.renewed", "Your subscription was renewed"),
				DescriptionContent: Div(Class("flex flex-col gap-1"),
					P(Text(tr("alert.renewedA", "The next payment is on 12 December, and the receipt is in your inbox."))),
					P(Text(tr("alert.renewedB", "You can change the plan or cancel at any time from the billing page, and what you already paid for stays yours until the end of the period."))))},
		),
		demo(tr("alert.tonesDemo", "Tones"), tr("alert.tonesNote", "Success, Warning and Info, the tones of Badge, in an Alert."), col,
			kit.Alert{Variant: kit.Success, Icon: icons.CircleCheck, Title: tr("alert.success", "Payment received"), Description: tr("alert.successText", "Your card was charged $12.00.")},
			kit.Alert{Variant: kit.Warning, Icon: icons.TriangleAlert, Title: tr("alert.warning", "Your trial ends in 3 days"), Description: tr("alert.warningText", "Add a payment method to keep your projects.")},
			kit.Alert{Variant: kit.Info, Icon: icons.Info, Title: tr("alert.info", "Scheduled maintenance on Sunday")},
		),
		demo(tr("alert.notAnInterruptionDemo", "Not an interruption"), tr("alert.notAnInterruptionNote", "Role \"status\" (a polite live region) or \"note\" (none) for a notice that is on the page from the start, such as the top of a form."), col,
			kit.Alert{Variant: kit.Info, Role: "status", Icon: icons.Info, Title: tr("alert.status", "The service will be down on Sunday"), Description: tr("alert.statusText", "From 02:00 to 03:00 UTC, for maintenance.")},
			kit.Alert{Role: "note", Icon: icons.Info, Title: tr("alert.note", "Drafts are saved every minute.")},
		),
		demo(tr("alert.withAnActionDemo", "With an action"), tr("alert.withAnActionNote", "Action sits at the top end corner (shadcn's AlertAction): a button for the next step, as here, or a few. The alert keeps 72 px free at its end for it; a wider action needs a padding, as the next demo's \"pe-36\"."), col,
			kit.Alert{Variant: kit.Info, Icon: icons.Info, Title: tr("alert.update", "A new version is available"),
				Description: tr("alert.updateText", "Restart to install it."),
				Action:      kit.Button{Variant: kit.Outline, Size: kit.Xs, Text: tr("alert.restart", "Restart")}},
		),
		demo(tr("alert.retryAndDismissDemo", "Retry and dismiss"), tr("alert.retryAndDismissNote", "A text button and an icon button together: Retry works for two seconds, and Dismiss (named by AriaLabel) takes the alert away until you ask for it again."), col,
			RetryAlert{
				Title: tr("alert.retryTitle", "The upload failed"), Description: tr("alert.retryText", "The connection dropped. Check your network and try again."),
				Retry: tr("alert.retry", "Retry"), Dismiss: tr("alert.dismiss", "Dismiss"), Again: tr("alert.again", "Show the alert again")}),
	)
}
