package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Checkbox, Switch, Radio Group and Select pages: the controls that choose.
// What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func checkboxPage() tela.Node {
	tr := useTr()
	// The items are named in English (their keys) and shown in the language.
	items := []string{"Recents", "Home", "Applications", "Desktop", "Downloads", "Documents"}
	names := map[string]string{
		"Recents":      tr("checkbox.recents", "Recents"),
		"Home":         tr("checkbox.home", "Home"),
		"Applications": tr("checkbox.applications", "Applications"),
		"Desktop":      tr("checkbox.desktop", "Desktop"),
		"Downloads":    tr("checkbox.downloads", "Downloads"),
		"Documents":    tr("checkbox.documents", "Documents"),
	}
	on, setOn := tela.UseState(map[string]bool{"Recents": true, "Home": true, "Desktop": true})
	all := len(on) == len(items)
	for _, it := range items {
		if !on[it] {
			all = false
		}
	}
	some := len(on) > 0 && !all
	toggle := func(it string, v bool) {
		next := map[string]bool{}
		for k, b := range on {
			next[k] = b
		}
		if v {
			next[it] = true
		} else {
			delete(next, it)
		}
		setOn.Set(next)
	}
	setAll := func(v bool) {
		next := map[string]bool{}
		if v {
			for _, it := range items {
				next[it] = true
			}
		}
		setOn.Set(next)
	}
	var rows []tela.Child
	for _, it := range items {
		rows = append(rows, kit.Field{Props: Key(it), Orientation: kit.Horizontal, Label: names[it],
			Children: kit.Checkbox{Checked: ptr(on[it]), OnCheckedChange: func(v bool) { toggle(it, v) }}})
	}
	return grid(
		demo(tr("checkbox.statesDemo", "States"), tr("checkbox.statesNote", "Unchecked, checked, disabled and invalid. A Label with the checkbox's ID names it."), col,
			Div(Class("flex items-center gap-2"), kit.Checkbox{ID: "cb-off"}, kit.Label{For: "cb-off", Text: tr("checkbox.unchecked", "Unchecked")}),
			Div(Class("flex items-center gap-2"), kit.Checkbox{ID: "cb-on", DefaultChecked: true}, kit.Label{For: "cb-on", Text: tr("checkbox.checked", "Checked")}),
			Div(Class("flex items-center gap-2"), kit.Checkbox{ID: "cb-dis", Disabled: true}, kit.Label{For: "cb-dis", Disabled: true, Text: tr("checkbox.disabled", "Disabled")}),
			Div(Class("flex items-center gap-2"), kit.Checkbox{ID: "cb-bad", Invalid: true}, kit.Label{For: "cb-bad", Text: tr("checkbox.invalid", "Invalid")}),
		),
		demo(tr("checkbox.withTextDemo", "With text"), tr("checkbox.withTextNote", "A Field in the horizontal orientation puts the description under the label."), col,
			kit.Field{Orientation: kit.Horizontal, Class: "max-w-sm", Label: tr("checkbox.terms", "Accept terms and conditions"),
				Description: tr("checkbox.termsText", "By clicking this checkbox, you agree to the terms and conditions."),
				Children:    kit.Checkbox{DefaultChecked: true}}),
		demo(tr("checkbox.aListDemo", "A list"), tr("checkbox.aListNote", "The first row selects every item; while only some are selected, its box shows a dash (Indeterminate)."), col,
			Div(Class("flex w-64 flex-col gap-3"),
				kit.Field{Orientation: kit.Horizontal, Label: tr("checkbox.all", "Select all"), Class: "font-medium",
					Children: kit.Checkbox{Checked: &all, Indeterminate: some, OnCheckedChange: setAll}},
				kit.Separator{},
				Fragment(rows...)),
			readout(tr("checkbox.count", "{n} of {total} selected", "n", len(on), "total", len(items)))),
	)
}

func switchPage() tela.Node {
	tr := useTr()
	wifi, setWifi := tela.UseState(true)
	return grid(
		demo(tr("switch.basicDemo", "Basic"), tr("switch.basicNote", "A Label with the switch's ID names it and toggles it when clicked."), "",
			Div(Class("flex items-center gap-2"),
				kit.Switch{ID: "airplane"}, kit.Label{For: "airplane", Text: tr("switch.airplane", "Airplane mode")})),
		demo(tr("switch.sizesAndStatesDemo", "Sizes and states"), tr("switch.sizesAndStatesNote", "The default size, Sm, on, disabled, disabled and on."), "",
			kit.Switch{AriaLabel: tr("switch.default", "Default")}, kit.Switch{Size: kit.Sm, AriaLabel: tr("switch.small", "Small")},
			kit.Switch{DefaultChecked: true, AriaLabel: tr("switch.on", "On")}, kit.Switch{Disabled: true, AriaLabel: tr("switch.disabled", "Disabled")},
			kit.Switch{Disabled: true, DefaultChecked: true, AriaLabel: tr("switch.disabledOn", "Disabled and on")}),
		demo(tr("switch.controlledDemo", "Controlled"), tr("switch.controlledNote", "Checked points to your state."), "",
			Div(Class("flex items-center gap-2"),
				kit.Switch{ID: "wifi", Checked: &wifi, OnCheckedChange: setWifi.Set},
				kit.Label{For: "wifi", Text: tr("switch.wifi", "Wi-Fi")}),
			readout(map[bool]string{true: tr("switch.connected", "Connected to Home-5G"), false: tr("switch.notConnected", "Not connected")}[wifi])),
		demo(tr("switch.settingsRowsDemo", "Settings rows"), tr("switch.settingsRowsNote", "A horizontal Field with ControlAfter puts the switch at the end of the row."), col,
			kit.Card{Class: "w-full max-w-md", TitleLevel: 2, Title: tr("switch.notifications", "Notifications"), Description: tr("switch.notificationsText", "Choose what you want to be told about."),
				Children: Div(Class("flex flex-col gap-5"),
					switchRow(tr("switch.comments", "Comments"), tr("switch.commentsText", "When someone replies to you."), true),
					switchRow(tr("switch.mentions", "Mentions"), tr("switch.mentionsText", "When someone @mentions you."), true),
					switchRow(tr("switch.digest", "Weekly digest"), tr("switch.digestText", "A summary of the week, on Mondays."), false))}),
	)
}

func switchRow(title, hint string, on bool) tela.Node {
	return kit.Field{Props: Key(title), Orientation: kit.Horizontal, Label: title, Description: hint,
		ControlAfter: true, Class: "items-center", Children: kit.Switch{DefaultChecked: on}}
}

func radioGroupPage() tela.Node {
	tr := useTr()
	plan, setPlan := tela.UseState("pro")
	size, setSize := tela.UseState("m")
	return grid(
		demo(tr("radio.defaultDemo", "Default"), tr("radio.defaultNote", "Arrow keys move and check, Tab enters at the checked option. Label and Description are each option's text."), col,
			kit.RadioGroup[string]{AriaLabel: tr("radio.plan", "Plan"), Value: &plan, OnValueChange: setPlan.Set, Items: []kit.RadioItem[string]{
				{Value: "free", Label: tr("radio.free", "Free"), Description: tr("radio.freeText", "For personal projects.")},
				{Value: "pro", Label: tr("radio.pro", "Pro"), Description: tr("radio.proText", "For small teams, with support.")},
				{Value: "team", Label: tr("radio.team", "Team"), Description: tr("radio.teamText", "Unlimited seats and SSO."), Disabled: true},
			}},
			readout(tr("radio.planIs", "Plan: {plan}", "plan", map[string]string{"free": tr("radio.free", "Free"), "pro": tr("radio.pro", "Pro"), "team": tr("radio.team", "Team")}[plan]))),
		demo(tr("radio.horizontalDemo", "Horizontal"), tr("radio.horizontalNote", "Orientation Horizontal also changes which arrow keys it listens to."), "",
			kit.RadioGroup[string]{AriaLabel: tr("radio.shirt", "T-shirt size"), Orientation: kit.Horizontal, Class: "gap-6", Value: &size, OnValueChange: setSize.Set,
				Items: []kit.RadioItem[string]{{Value: "s", Label: tr("radio.small", "Small")}, {Value: "m", Label: tr("radio.medium", "Medium")}, {Value: "l", Label: tr("radio.large", "Large")}}}),
		demo(tr("radio.customOptionsDemo", "Custom options"), tr("radio.customOptionsNote", "Render draws each option; the group keeps the behavior. Props go on the one button, Indicator is the familiar mark."), "",
			kit.RadioGroup[string]{AriaLabel: tr("radio.billing", "Billing"), DefaultValue: ptr("yearly"), Orientation: kit.Horizontal, Class: "gap-3", Render: billingCard,
				Items: []kit.RadioItem[string]{
					{Value: "monthly", Label: tr("radio.monthly", "Monthly"), Description: tr("radio.perMonth", "$12 / month")},
					{Value: "yearly", Label: tr("radio.yearly", "Yearly"), Description: tr("radio.perYear", "$120 / year")},
				}}),
		demo(tr("radio.invalidAndDisabledDemo", "Invalid and disabled"), "", "",
			kit.RadioGroup[string]{AriaLabel: tr("radio.required", "Required"), Invalid: true, Items: []kit.RadioItem[string]{{Value: "a", Label: tr("radio.optionA", "Option A")}, {Value: "b", Label: tr("radio.optionB", "Option B")}}},
			kit.RadioGroup[string]{AriaLabel: tr("radio.locked", "Locked"), Disabled: true, DefaultValue: ptr("a"), Items: []kit.RadioItem[string]{{Value: "a", Label: tr("radio.optionA", "Option A")}, {Value: "b", Label: tr("radio.optionB", "Option B")}}}),
	)
}

// billingCard is one option of the custom RadioGroup: a card that takes the
// accent border when checked.
func billingCard(o kit.RadioItem[string], st kit.RadioState) tela.Node {
	return Button(Key(o.Value), st.Props,
		Class("flex w-44 items-start gap-3 rounded-lg border border-border bg-card p-4 text-left text-sm text-card-foreground shadow-xs outline-none transition-colors",
			"hover:bg-accent focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50",
			"aria-checked:border-primary aria-checked:bg-accent/50"),
		// A flex box, not an inline span: inline, the indicator would sit on
		// its baseline, which moves when the checked dot appears.
		Span(Class("mt-0.5 flex"), st.Indicator),
		Div(Class("flex flex-col gap-0.5"), Span(Class("font-medium"), Text(o.Label)), Span(Class("text-muted-foreground"), Text(o.Description))))
}

func selectPage() tela.Node {
	tr := useTr()
	fruit, setFruit := tela.UseState("")
	theme, setTheme := tela.UseState("system")
	fruitName := map[string]string{
		"apple":     tr("select.apple", "Apple"),
		"banana":    tr("select.banana", "Banana"),
		"blueberry": tr("select.blueberry", "Blueberry"),
		"grapes":    tr("select.grapes", "Grapes"),
		"pineapple": tr("select.pineapple", "Pineapple"),
	}
	someItems := []kit.SelectItem[string]{{Value: "one", Label: tr("select.one", "One")}, {Value: "two", Label: tr("select.two", "Two")}}
	northAmerica, europe, asia := tr("select.northAmerica", "North America"), tr("select.europeAfrica", "Europe & Africa"), tr("select.asia", "Asia")
	return grid(
		demo(tr("select.basicDemo", "Basic"), tr("select.basicNote", "Press, Enter, Space or the arrows open the list; typing jumps to an option; on the closed trigger typing chooses."), col,
			kit.Select[string]{Placeholder: tr("select.fruit", "Select a fruit"), Class: "w-48", Value: &fruit, OnValueChange: setFruit.Set, AriaLabel: tr("select.fruitLabel", "Fruit"),
				Items: []kit.SelectItem[string]{
					{Value: "apple", Label: fruitName["apple"]}, {Value: "banana", Label: fruitName["banana"]}, {Value: "blueberry", Label: fruitName["blueberry"]},
					{Value: "grapes", Label: fruitName["grapes"], Disabled: true}, {Value: "pineapple", Label: fruitName["pineapple"]},
				}},
			readout(map[bool]string{true: tr("select.nothing", "Nothing chosen yet."), false: tr("select.chosen", "Chosen: {fruit}", "fruit", fruitName[fruit])}[fruit == ""])),
		demo(tr("select.groupsDemo", "Groups"), tr("select.groupsNote", "Consecutive items with the same Group are drawn under its label, with a separator between groups."), "",
			kit.Select[string]{Placeholder: tr("select.timezone", "Select a timezone"), Class: "w-64", AriaLabel: tr("select.timezoneLabel", "Timezone"), Items: []kit.SelectItem[string]{
				{Group: northAmerica, Value: "est", Label: tr("select.est", "Eastern Standard Time (EST)")},
				{Group: northAmerica, Value: "cst", Label: tr("select.cst", "Central Standard Time (CST)")},
				{Group: northAmerica, Value: "pst", Label: tr("select.pst", "Pacific Standard Time (PST)")},
				{Group: europe, Value: "gmt", Label: tr("select.gmt", "Greenwich Mean Time (GMT)")},
				{Group: europe, Value: "cet", Label: tr("select.cet", "Central European Time (CET)")},
				{Group: asia, Value: "jst", Label: tr("select.jst", "Japan Standard Time (JST)")},
			}}),
		demo(tr("select.iconsDemo", "Icons"), tr("select.iconsNote", "An Icon is drawn in the list and in the trigger."), col,
			kit.Select[string]{Class: "w-40", Value: &theme, OnValueChange: setTheme.Set, AriaLabel: tr("select.theme", "Theme"), Items: []kit.SelectItem[string]{
				{Value: "light", Label: tr("select.light", "Light"), Icon: icons.Sun},
				{Value: "dark", Label: tr("select.dark", "Dark"), Icon: icons.Moon},
				{Value: "system", Label: tr("select.system", "System"), Icon: icons.Settings},
			}}),
		demo(tr("select.sizesAndStatesDemo", "Sizes and states"), tr("select.sizesAndStatesNote", "The default size (36 px) and Sm (32 px); disabled and invalid."), "",
			kit.Select[string]{Placeholder: tr("select.default", "Default"), Class: "w-36", AriaLabel: tr("select.default", "Default"), Items: someItems},
			kit.Select[string]{Placeholder: tr("select.small", "Small"), Size: kit.Sm, Class: "w-36", AriaLabel: tr("select.small", "Small"), Items: someItems},
			kit.Select[string]{Placeholder: tr("select.disabled", "Disabled"), Disabled: true, Class: "w-36", AriaLabel: tr("select.disabled", "Disabled"), Items: someItems},
			kit.Select[string]{Placeholder: tr("select.invalid", "Invalid"), Invalid: true, Class: "w-36", AriaLabel: tr("select.invalid", "Invalid"), Items: someItems}),
	)
}
