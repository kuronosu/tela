package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Tabs page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func tabsPage() tela.Node {
	tr := useTr()
	return grid(
		demo(tr("tabs.accountDemo", "Account"), tr("tabs.accountNote", "A Tabs with a form in each panel, as in shadcn's example. Only the selected panel is built."), "",
			kit.Tabs[string]{DefaultValue: new("account"), Class: "w-full max-w-md", AriaLabel: tr("tabs.settings", "Settings"), Tabs: []kit.Tab[string]{
				{Value: "account", Label: tr("tabs.account", "Account"), Content: kit.Card{
					TitleLevel: 2, Title: tr("tabs.account", "Account"), Description: tr("tabs.accountText", "Make changes to your account here."),
					Children: Div(Class("flex flex-col gap-4"),
						kit.Field{Label: tr("tabs.name", "Name"), Children: kit.Input{DefaultValue: "Mei Tanaka"}},
						kit.Field{Label: tr("tabs.username", "Username"), Children: kit.Input{DefaultValue: "@mei", Props: Dir("ltr")}}),
					Footer: kit.Button{Text: tr("tabs.saveChanges", "Save changes")}}},
				{Value: "password", Label: tr("tabs.password", "Password"), Content: kit.Card{
					TitleLevel: 2, Title: tr("tabs.password", "Password"), Description: tr("tabs.passwordText", "Change your password here."),
					Children: Div(Class("flex flex-col gap-4"),
						kit.Field{Label: tr("tabs.currentPassword", "Current password"), Children: kit.Input{Type: "password"}},
						kit.Field{Label: tr("tabs.newPassword", "New password"), Children: kit.Input{Type: "password"}}),
					Footer: kit.Button{Text: tr("tabs.savePassword", "Save password")}}},
			}}),
		demo(tr("tabs.lineVariantDemo", "Line variant"), tr("tabs.lineVariantNote", "TabsLine draws no pill and underlines the selected tab; a tab can have an icon or be disabled."), col,
			kit.Tabs[string]{Variant: kit.TabsLine, DefaultValue: new("overview"), AriaLabel: tr("tabs.project", "Project"),
				// The four tabs take two rows in a window as wide as a phone.
				ListClass: "max-sm:h-auto max-sm:flex-wrap", TriggerClass: "max-sm:h-8", Tabs: []kit.Tab[string]{
					{Value: "overview", Label: tr("tabs.overview", "Overview"), Icon: icons.LayoutGrid, Content: muted(tr("tabs.overviewText", "Everything about the project, at a glance."))},
					{Value: "activity", Label: tr("tabs.activity", "Activity"), Icon: icons.Bell, Content: muted(tr("tabs.activityText", "Commits, comments and deployments."))},
					{Value: "settings", Label: tr("tabs.settings", "Settings"), Icon: icons.Settings, Content: muted(tr("tabs.settingsText", "Names, access and integrations."))},
					{Value: "billing", Label: tr("tabs.billing", "Billing"), Icon: icons.CreditCard, Disabled: true, Content: muted(tr("tabs.billingText", "Not available on this plan."))},
				}}),
		demo(tr("tabs.verticalDemo", "Vertical"), tr("tabs.verticalNote", "Orientation Vertical lays the list out beside the panel and moves with the up and down arrows."), "",
			kit.Tabs[string]{Orientation: kit.Vertical, DefaultValue: new("profile"), AriaLabel: tr("tabs.preferences", "Preferences"), Class: "w-full max-w-md", Tabs: []kit.Tab[string]{
				{Value: "profile", Label: tr("tabs.profile", "Profile"), Content: muted(tr("tabs.profileText", "Your name, picture and bio."))},
				{Value: "security", Label: tr("tabs.security", "Security"), Content: muted(tr("tabs.securityText", "Password and two-factor authentication."))},
				{Value: "notifications", Label: tr("tabs.notifications", "Notifications"), Content: muted(tr("tabs.notificationsText", "What reaches your inbox."))},
			}}),
		demo(tr("tabs.manualActivationDemo", "Manual activation"), tr("tabs.manualActivationNote", "ManualActivation makes the arrows move the focus only; Enter or Space selects."), col,
			kit.Tabs[string]{ManualActivation: true, DefaultValue: new("a"), AriaLabel: tr("tabs.manual", "Manual"), Tabs: []kit.Tab[string]{
				{Value: "a", Label: tr("tabs.first", "First"), Content: muted(tr("tabs.firstText", "The first panel."))},
				{Value: "b", Label: tr("tabs.second", "Second"), Content: muted(tr("tabs.secondText", "The second panel."))},
				{Value: "c", Label: tr("tabs.third", "Third"), Content: muted(tr("tabs.thirdText", "The third panel."))},
			}}),
	)
}
