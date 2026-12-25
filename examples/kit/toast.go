package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	"github.com/kuronosu/tela/kit"
)

// The Toast page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func toastPage() tela.Node {
	tr := useTr()
	toast := kit.UseToast()
	upload := func() {
		id := toast.Loading(tr("toast.uploading", "Uploading photos..."))
		time.AfterFunc(1800*time.Millisecond, func() {
			toast.Success(tr("toast.uploaded", "3 photos uploaded"), kit.ToastReplace(id), kit.ToastDescription(tr("toast.album", "They are in the Summer album.")))
		})
	}
	return grid(
		demo(tr("toast.kindsDemo", "Kinds"), tr("toast.kindsNote", "Toasts stack at a corner of the window; the newest is in front. The pointer over the stack fans it out and stops the timers. The viewport (\"Notifications\") and the close button (\"Close toast\") are named in the window's language: the tela.toast.region and tela.toast.close messages of the catalogs."), "",
			kit.Button{Variant: kit.Outline, OnClick: func() {
				toast.Show(tr("toast.event", "Event created"), kit.ToastDescription(tr("toast.eventAt", "Sunday, October 25 at 9:00 AM")))
			}, Text: tr("toast.default", "Default")},
			kit.Button{Variant: kit.Outline, OnClick: func() { toast.Success(tr("toast.saved", "Changes saved")) }, Text: tr("toast.success", "Success")},
			kit.Button{Variant: kit.Outline, OnClick: func() { toast.Info(tr("toast.version", "A new version is available")) }, Text: tr("toast.info", "Info")},
			kit.Button{Variant: kit.Outline, OnClick: func() { toast.Warning(tr("toast.trial", "Your trial ends in 3 days")) }, Text: tr("toast.warning", "Warning")},
			kit.Button{Variant: kit.Outline, OnClick: func() {
				toast.Error(tr("toast.failed", "The upload failed"), kit.ToastDescription(tr("toast.retry", "Check your connection and try again.")))
			}, Text: tr("toast.error", "Error")}),
		demo(tr("toast.actionDemo", "Action"), tr("toast.actionNote", "ToastAction adds a button; clicking it runs your function and dismisses the toast."), "",
			kit.Button{Variant: kit.Outline, Text: tr("toast.deleteDraft", "Delete the draft"), OnClick: func() {
				toast.Show(tr("toast.draftDeleted", "Draft deleted"), kit.ToastAction(tr("toast.undo", "Undo"), func() { toast.Success(tr("toast.restored", "Draft restored")) }))
			}}),
		demo(tr("toast.loadingThenDoneDemo", "Loading, then done"), tr("toast.loadingThenDoneNote", "A Loading toast is replaced with ToastReplace; every method of the handle is safe from any goroutine."), "",
			kit.Button{Variant: kit.Outline, Icon: icons.Download, OnClick: upload, Text: tr("toast.upload", "Upload photos")}),
		demo(tr("toast.foreverAndDismissingDemo", "Forever, and dismissing"), tr("toast.foreverAndDismissingNote", "ToastDuration(kit.ToastForever) keeps the toast until it is dismissed."), "",
			kit.Button{Variant: kit.Outline, Text: tr("toast.sticky", "Sticky toast"), OnClick: func() {
				toast.Show(tr("toast.pinned", "Pinned until you close it"), kit.ToastDuration(kit.ToastForever))
			}},
			kit.Button{Variant: kit.Ghost, Text: tr("toast.dismissAll", "Dismiss all"), OnClick: toast.DismissAll}),
	)
}
