package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Tooltip page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func tooltipPage() tela.Node {
	tr := useTr()
	tip := func(label string, icon tela.Icon, content string, opts kit.Tooltip) tela.Node {
		opts.Trigger = kit.Button{Variant: kit.Outline, Size: kit.Icon, Icon: icon, AriaLabel: label}
		opts.Content = Text(content)
		return opts
	}
	tipText := func(label, content string, opts kit.Tooltip) tela.Node {
		opts.Trigger = kit.Button{Variant: kit.Outline, Size: kit.Sm, Text: label}
		opts.Content = Text(content)
		return opts
	}
	items := []kit.MenuItem[string]{
		{Key: "rename", Label: tr("tooltip.rename", "Rename")}, {Key: "duplicate", Label: tr("tooltip.duplicate", "Duplicate")},
		{Kind: kit.MenuSeparator},
		{Key: "delete", Label: tr("tooltip.delete", "Delete"), Variant: kit.Destructive}}
	return grid(
		demo(tr("tooltip.iconButtonsDemo", "Icon buttons"), tr("tooltip.iconButtonsNote", "A tooltip names what an icon button does: on hover, on keyboard focus, and it describes its trigger."), "",
			tip(tr("tooltip.addLabel", "Add to library"), icons.Plus, tr("tooltip.addLabel", "Add to library"), kit.Tooltip{}),
			tip(tr("tooltip.download", "Download"), icons.Download, tr("tooltip.download", "Download"), kit.Tooltip{}),
			tip(tr("tooltip.share", "Share"), icons.Share2, tr("tooltip.shareLink", "Share a link"), kit.Tooltip{}),
			tip(tr("tooltip.deleteLabel", "Delete"), icons.Trash2, tr("tooltip.forever", "Delete forever"), kit.Tooltip{})),
		demo(tr("tooltip.otherTriggersDemo", "Other triggers"), tr("tooltip.otherTriggersNote", "Anything that is a Trigger takes a tooltip: a DropdownMenu's button (its menu still opens), a Toggle, a Checkbox, a Switch and a Slider."), "flex flex-wrap items-center gap-x-6 gap-y-5",
			kit.Tooltip{
				Trigger: kit.DropdownMenu[string]{Trigger: kit.Button{Variant: kit.Outline, Size: kit.Icon, Icon: icons.Ellipsis, AriaLabel: tr("tooltip.moreLabel", "More options")}, Items: items},
				Text:    tr("tooltip.more", "More options")},
			kit.Tooltip{
				Trigger: kit.Toggle{Variant: kit.Outline, Icon: icons.Bold, AriaLabel: tr("tooltip.boldLabel", "Bold")},
				Text:    tr("tooltip.bold", "Bold, Ctrl+B")},
			kit.Tooltip{
				Trigger: kit.Checkbox{AriaLabel: tr("tooltip.agreeLabel", "Accept the terms")},
				Text:    tr("tooltip.agree", "You accept the terms of service")},
			kit.Tooltip{
				Trigger: kit.Switch{AriaLabel: tr("tooltip.airplaneLabel", "Airplane mode")},
				Text:    tr("tooltip.airplane", "Turns off every connection")},
			kit.Tooltip{
				Trigger: kit.Slider{Class: "w-40", DefaultValue: new(40.0), AriaLabel: tr("tooltip.volumeLabel", "Volume")},
				Text:    tr("tooltip.volume", "Volume")}),
		demo(tr("tooltip.placementsDemo", "Placements"), tr("tooltip.placementsNote", "Placement and Align, with a flip when there is no room."), "",
			tipText(tr("tooltip.top", "Top"), tr("tooltip.onTop", "On the top"), kit.Tooltip{Placement: "top"}),
			tipText(tr("tooltip.right", "Right"), tr("tooltip.onRight", "On the right"), kit.Tooltip{Placement: "right"}),
			tipText(tr("tooltip.bottom", "Bottom"), tr("tooltip.onBottom", "On the bottom"), kit.Tooltip{Placement: "bottom"}),
			tipText(tr("tooltip.left", "Left"), tr("tooltip.onLeft", "On the left"), kit.Tooltip{Placement: "left"})),
		demo(tr("tooltip.delayAndRichContentDemo", "Delay and rich content"), tr("tooltip.delayAndRichContentNote", "Delay makes the pointer rest first. Once one tooltip has opened the next opens at once. Content is any short component."), "",
			kit.Tooltip{Delay: 600 * time.Millisecond,
				Trigger: kit.Button{Variant: kit.Outline, Text: tr("tooltip.wait", "Hover and wait")},
				Text:    tr("tooltip.after", "Opens after 600 ms")},
			kit.Tooltip{
				Trigger: kit.Button{Variant: kit.Outline, Icon: icons.Settings, Text: tr("tooltip.settings", "Settings")},
				Content: Div(Class("flex items-center gap-2"), Text(tr("tooltip.openSettings", "Open settings")),
					Span(Dir("ltr"), Class("rounded bg-background/20 px-1 font-mono text-[0.625rem]"), Text("Ctrl ,")))}),
		demo(tr("tooltip.disabledDemo", "Disabled"), tr("tooltip.disabledNote", "Disabled on the tooltip keeps it from opening; so does a disabled trigger (kit.Button{Disabled: true}): the trigger's own Disabled wins."), "",
			kit.Tooltip{Disabled: true, Trigger: kit.Button{Variant: kit.Outline, Text: tr("tooltip.none", "No tooltip")}, Text: tr("tooltip.noSee", "You will not see this")},
			kit.Tooltip{Trigger: kit.Button{Variant: kit.Outline, Disabled: true, Text: tr("tooltip.disabledButton", "Disabled button")}, Text: tr("tooltip.noSee", "You will not see this")}),
	)
}
