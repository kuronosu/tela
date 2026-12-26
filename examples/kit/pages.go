package main

import (
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/router"
)

// The list of the pages, in the order of the sidebar, and the path of each.

// page is one component's page of the gallery.
type page struct {
	// Name is the key of the page: the tab's value and the name of its
	// preview ("DatePicker").
	Name string
	// Label is the sidebar's text ("Date Picker").
	Label string
	// Code is the kit API the page is about, shown under the title.
	Code string
	// Summary is one sentence about the component.
	Summary string
	// Body is the demos.
	Body tela.Component
	// Bare is a page that draws its own heading instead of the title, the
	// summary and the code badge above its body: the Introduction.
	Bare bool
}

// home is the page the gallery opens on.
const home = "Introduction"

// guides are the pages that are not a component, at the top of the sidebar:
// the Introduction, which the gallery opens on, and the Internationalization
// page. The sidebar is a flat list of tabs, so they come first and the
// components follow.
var guides = []page{
	{"Introduction", "Introduction", "kit", "What kit is and how an app uses it.", tela.C(introPage), true},
	{"Internationalization", "Internationalization", "i18n", "Messages, plurals and formats in English, Spanish and Arabic. The Language menu in the header switches the whole window, and its direction.", tela.C(internationalizationPage), false},
}

// sidebar is every page in the order of the sidebar: the guides, then the
// components.
func sidebar() []page { return append(append([]page(nil), guides...), pages...) }

// pages are the components of the kit, in alphabetical order. The preview of
// a page is named after Name.
var pages = []page{
	{"Alert", "Alert", "kit.Alert", "A callout for a message the user should notice, with an icon, a title and a description.", tela.C(alertPage), false},
	{"AlertDialog", "Alert Dialog", "kit.AlertDialog", "A modal question that needs an answer: it is not closed by a press outside, and its focus starts on Cancel.", tela.C(alertDialogPage), false},
	{"Avatar", "Avatar", "kit.Avatar, kit.AvatarGroup", "A round picture of a person, with their initials while there is no picture, alone or in an overlapping group.", tela.C(avatarPage), false},
	{"Badge", "Badge", "kit.Badge", "A small label for a status, a count or a tag.", tela.C(badgePage), false},
	{"Button", "Button", "kit.Button", "A button in six variants and eight sizes, with icon slots. It is the trigger of every overlay.", tela.C(buttonPage), false},
	{"Calendar", "Calendar", "kit.Calendar", "A month grid that selects one date, with limits, several months and the names, digits and first weekday of the locale.", tela.C(calendarPage), false},
	{"Card", "Card", "kit.Card", "A surface with a header, content and a footer, each a slot.", tela.C(cardPage), false},
	{"Checkbox", "Checkbox", "kit.Checkbox", "A box that is checked or not, on its own or in a Field with its label.", tela.C(checkboxPage), false},
	{"ColorInput", "Color Input", "kit.ColorInput", "A button that shows a color and opens a color picker in a popover.", tela.C(colorInputPage), false},
	{"ColorPicker", "Color Picker", "kit.ColorPicker", "An area for saturation and brightness, a hue slider, an optional alpha slider, a hex field and swatches.", tela.C(colorPickerPage), false},
	{"ContextMenu", "Context Menu", "kit.ContextMenu[K]", "A menu that opens where the user right-clicks inside an area.", tela.C(contextMenuPage), false},
	{"DatePicker", "Date Picker", "kit.DatePicker", "A button that shows a date and opens a calendar to choose it.", tela.C(datePickerPage), false},
	{"DateRangePicker", "Date Range Picker", "kit.DateRangePicker", "A date picker for a span of dates, with two months in its popover.", tela.C(dateRangePickerPage), false},
	{"Dialog", "Dialog", "kit.Dialog", "A modal window over the page: a trigger, a title, a description, content and a footer.", tela.C(dialogPage), false},
	{"DropdownMenu", "Dropdown Menu", "kit.DropdownMenu[K]", "A menu of actions that opens from a button.", tela.C(dropdownMenuPage), false},
	{"Field", "Field", "kit.Field", "A control with its label, help text and error, tied together so the label names the control.", tela.C(fieldPage), false},
	{"FieldSet", "Field Set", "kit.FieldSet", "A group of fields under a legend, which names the group and a radio or toggle group inside it.", tela.C(fieldSetPage), false},
	{"FileInput", "File Input", "kit.FileInput", "A field for a file of a form, which the system's dialog chooses.", tela.C(fileInputPage), false},
	{"Input", "Input", "kit.Input", "A single-line text field, controlled or not.", tela.C(inputPage), false},
	{"Label", "Label", "kit.Label", "The caption of a form control. Clicking it focuses the control it names.", tela.C(labelPage), false},
	{"Markdown", "Markdown", "kit.Markdown", "A CommonMark document with GFM tables, task lists and strikethrough, in the theme's tokens, with selectable text, links and images from the app's assets.", tela.C(markdownPage), false},
	{"Menubar", "Menubar", "kit.Menubar[K]", "A row of menus, such as the File, Edit and View of an application.", tela.C(menubarPage), false},
	{"NumberInput", "Number Input", "kit.NumberInput[T]", "A field for a number, with buttons that raise and lower it.", tela.C(numberInputPage), false},
	{"Popover", "Popover", "kit.Popover", "A panel anchored to its trigger. It does not block the page.", tela.C(popoverPage), false},
	{"Progress", "Progress", "kit.Progress", "A bar that shows how far a task is.", tela.C(progressPage), false},
	{"RadioGroup", "Radio Group", "kit.RadioGroup[K]", "A set of options of which one is chosen, with the arrow keys, or drawn as you like with Render.", tela.C(radioGroupPage), false},
	{"RangeCalendar", "Range Calendar", "kit.RangeCalendar", "A calendar that selects a span of dates in two presses.", tela.C(rangeCalendarPage), false},
	{"Select", "Select", "kit.Select[K]", "A button that shows the chosen option and opens a list to choose another.", tela.C(selectPage), false},
	{"Separator", "Separator", "kit.Separator", "A thin line that divides content, horizontal or vertical.", tela.C(separatorPage), false},
	{"Skeleton", "Skeleton", "kit.Skeleton", "A placeholder that pulses while content loads.", tela.C(skeletonPage), false},
	{"Slider", "Slider", "kit.Slider", "A number, or a range, picked by dragging a knob along a track.", tela.C(sliderPage), false},
	{"Switch", "Switch", "kit.Switch", "An on/off control that slides.", tela.C(switchPage), false},
	{"Table", "Table", "kit.Table[T]", "Rows of any type through columns, with sorting by a header and a sticky header and columns.", tela.C(tablePage), false},
	{"Tabs", "Tabs", "kit.Tabs[K]", "A tab list with its panels, in the default pill or underlined, horizontal or vertical.", tela.C(tabsPage), false},
	{"Textarea", "Textarea", "kit.Textarea", "A multi-line text field that grows with its text.", tela.C(textareaPage), false},
	{"TitleBar", "Title Bar", "kit.TitleBar, kit.WindowControls", "The title bar of a window that draws its own: a drag area with a title, slots and the minimize, maximize and close buttons, in the look of Windows, GNOME or macOS.", tela.C(titleBarPage), false},
	{"Toast", "Toast", "kit.Toaster, kit.UseToast", "Toasts that stack at a corner of the window, shown from any component or goroutine.", tela.C(toastPage), false},
	{"Toggle", "Toggle", "kit.Toggle", "A button that stays pressed.", tela.C(togglePage), false},
	{"ToggleGroup", "Toggle Group", "kit.ToggleGroup[K]", "A row of toggle buttons that share a choice: the segmented control and the formatting toolbar.", tela.C(toggleGroupPage), false},
	{"Tooltip", "Tooltip", "kit.Tooltip", "A small label that explains its trigger, on hover or keyboard focus.", tela.C(tooltipPage), false},
	{"Video", "Video", "kit.Video", "A video player: the picture of a video.Player with a seek bar, time, volume, fullscreen and the keys of the web's players.", tela.C(videoPage), false},
}

// find returns the page called name, or the home page.
func find(name string) page {
	all := sidebar()
	for _, p := range all {
		if p.Name == name {
			return p
		}
	}
	if name != home {
		return find(home)
	}
	return all[0]
}

// path is the page's route, and in a browser its address below the gallery's:
// "/date-picker". The home page is at "/".
func (p page) path() string {
	if p.Name == home {
		return "/"
	}
	return "/" + strings.ToLower(strings.ReplaceAll(p.Label, " ", "-"))
}

// at returns the page of a path, or the home page. Like the router, it looks
// at neither the case nor a slash at the end.
func at(path string) page {
	path = "/" + strings.Trim(path, "/")
	for _, p := range sidebar() {
		if strings.EqualFold(p.path(), path) {
			return p
		}
	}
	return find(home)
}

// screens are the routes of the pages inside frame, which stays as it is from
// one page to the next and has the page in its router.Outlet. Any other path
// goes to the home page.
func screens(frame tela.Component) tela.Node {
	routes := []router.Route{{Path: "*", Element: router.Navigate{To: "/"}}}
	for _, p := range sidebar() {
		if p.Name == home {
			routes = append(routes, router.Route{Index: true, Element: PageView{Name: p.Name}})
			continue
		}
		routes = append(routes, router.Route{Path: p.path(), Element: PageView{Name: p.Name}})
	}
	return router.Routes(router.Route{Path: "/", Element: frame, Children: routes})
}

// The gallery writes a page's Label and Summary in the language of the
// window: the messages are "<page>.pageTitle" and "<page>.pageSummary",
// where <page> is the Name with a small first letter. The path and the
// preview's name stay the English ones.

// key is the id of one of the page's own messages.
func (p page) key(what string) string {
	return strings.ToLower(p.Name[:1]) + p.Name[1:] + "." + what
}

// title is the page's Label in the language of tr.
func (p page) title(tr trFunc) string { return tr(p.key("pageTitle"), p.Label) }

// summary is the page's Summary in the language of tr.
func (p page) summary(tr trFunc) string { return tr(p.key("pageSummary"), p.Summary) }
