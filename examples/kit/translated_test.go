package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// Words that a page may show in Spanish or in Arabic exactly as in English,
// each with the reason. A text passes when all its words are here.
var (
	// keptEverywhere stay as they are in both languages.
	keptEverywhere = words(map[string]string{
		"Go identifiers and code": "kit.Alert kit.AlertDialog kit.Avatar kit.AvatarGroup kit.Badge kit.Button kit.Calendar " +
			"kit.Card kit.Checkbox kit.ColorInput kit.ColorPicker kit.ContextMenu kit.DatePicker kit.DateRangePicker kit.Dialog " +
			"kit.DropdownMenu kit.Field kit.FieldSet kit.FileInput kit.Input kit.Label kit.Markdown kit.Menubar kit.NumberInput kit.Popover kit.Progress " +
			"kit.RadioGroup kit.RangeCalendar kit.Select kit.Separator kit.Skeleton kit.Slider kit.Switch kit.Table kit.Tabs " +
			"kit.Textarea kit.TitleBar kit.Toaster kit.Toggle kit.ToggleGroup kit.Tooltip kit.UseToast kit.Video kit.WindowControls " +
			"i18n K T",
		"names of Avatar's colors, which are values of kit.AvatarColor": "red orange amber emerald teal sky indigo violet pink",
		"names of people, in the demos' data": "Rosa Díaz Omar Haddad Ana García Emma Weber Tomás Vega Sofía Ríos " +
			"Ines Silva Victor Hugo Paula Ortiz Mei Tanaka Lena Fischer Ada Lovelace",
		"initials": "SM MD LG PT MT AG OH LF AL RD EW TV SR IS VH PO",
		"email addresses, user names, file names and other sample data": "mei@telaui.dev mt@telaui.dev ag@telaui.dev " +
			"oh@telaui.dev lf@telaui.dev mei@ mei mei.tanaka tanaka @mei not-an-email INV001 INV002 INV003 INV004 INV005 INV006 " +
			"INV007 INV008 INV009 INV010 budget.xlsx notes.md photo.png report.pdf quarterly-report.pdf MB KB",
		"brands, products and formats":                          "Tela TELA KIT kit GitHub Google PayPal GNOME macOS Windows Wi-Fi",
		"hexadecimal colors":                                    "#6366f1 #6366f199 #3b82f699 #ec4899cc #22c55e #ef4444 #f97316 #eab308 #06b6d4 #3b82f6 #8b5cf6 #ec4899",
		"CLDR's plural category, shown as the identifier it is": "other",
		"keys that have one letter":                             "J L M",
		"the text a search demo starts with":                    "a",
	})
	// keptInSpanish are spelled the same in Spanish.
	keptInSpanish = words(map[string]string{
		"the same word in Spanish": "Avatar Markdown Video Total Error Manual Plan Pro Popover Toast Tooltip Horizontal Vertical",
	})
	// keptInArabic are names Arabic keeps in Latin letters.
	keptInArabic = words(map[string]string{
		"a name": "Markdown",
	})
)

// codeStarts begin a text that is Go: the Introduction's program, the
// snippets and the calls of the Internationalization page's rows. So does the
// address that the share dialog copies.
var codeStarts = []string{"https://", "func Hello() tela.Node", "kit.TitleBar{", "Div(Class(", "t(", "f.", `plural \"`, `selectordinal \"`}

func words(groups map[string]string) map[string]bool {
	set := map[string]bool{}
	for _, g := range groups {
		for _, w := range strings.Fields(g) {
			set[w] = true
		}
	}
	return set
}

// fixedContent is what a page shows that is not in the window's language: the
// calendars in locales of their own, the English documents of the Markdown
// page and the digits of the Internationalization page. It is drawn alone to
// know its texts.
func fixedContent(page string) []tela.Child {
	switch page {
	case "Calendar":
		return localeCalendars()
	case "Internationalization":
		return []tela.Child{digits("ar"), digits("ar-EG"), digits("ar-EG-u-nu-latn"), digits("ar-AE"), digits("es")}
	case "Markdown":
		return []tela.Child{
			kit.Markdown{Source: readmeDoc}, kit.Markdown{Source: tasksDoc}, kit.Markdown{Source: linksDoc},
			kit.Markdown{Source: tableDoc}, kit.Markdown{Source: imageDoc}, kit.Markdown{Source: rawDoc},
		}
	}
	return nil
}

type fixedPage struct{ children []tela.Child }

func (f fixedPage) Build() tela.Node {
	return i18n.Provider("en", Div(Class("flex flex-col"), Fragment(f.children...)))
}

// ariaLine is one line of an aria snapshot: a role, a name, states and a
// value.
var ariaLine = regexp.MustCompile(`^(\w+)(?: "((?:[^"\\]|\\.)*)")?(?: \[[^\]]*\])*(?::(?: (.*))?)?$`)

// ariaTexts counts the names and values of an aria snapshot. A row's name is
// left out: it is the names of its cells, which are counted themselves.
func ariaTexts(t *testing.T, snapshot string) map[string]int {
	t.Helper()
	texts := map[string]int{}
	for _, line := range strings.Split(snapshot, "\n") {
		line, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		if !ok || strings.HasPrefix(line, "/url:") { // a link's address
			continue
		}
		// YAML quotes a key that has a ": " or a quote in it.
		if strings.HasPrefix(line, "'") {
			i := strings.LastIndex(line, "'")
			line = strings.ReplaceAll(line[1:i], "''", "'") + line[i+1:]
		}
		m := ariaLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("unreadable line of an aria snapshot: %q", line)
		}
		value := m[3]
		if u, err := strconv.Unquote(value); err == nil {
			value = u
		}
		if m[2] != "" && m[1] != "row" {
			texts[m[2]]++
		}
		if value != "" {
			texts[value]++
		}
	}
	return texts
}

var word = regexp.MustCompile(`[\p{L}\p{M}\p{N}_.@#-]+`)

// untranslated reports whether text, shown in English and in another
// language alike, is something that should have been translated.
func untranslated(text string, kept map[string]bool) bool {
	for _, start := range codeStarts {
		if strings.HasPrefix(text, start) {
			return false
		}
	}
	for _, w := range word.FindAllString(text, -1) {
		w = strings.Trim(w, ".-")
		if strings.ContainsFunc(w, unicode.IsLetter) && !keptEverywhere[w] && !kept[w] {
			return true
		}
	}
	return false
}

// TestEveryPageIsTranslated compares each page's aria snapshot in English with
// the Spanish and the Arabic one: no name, heading, paragraph or value may be
// the same, but for the words kept on purpose and the content that has a
// language of its own. A page added to the sidebar is checked by itself.
func TestEveryPageIsTranslated(t *testing.T) {
	t.Parallel()
	for _, p := range sidebar() {
		t.Run(p.Name, func(t *testing.T) {
			texts := func(tag string) map[string]int {
				return ariaTexts(t, mount(t, Stage{Page: p.Name, Locale: tag}).AriaSnapshot())
			}
			fixed := map[string]int{}
			if c := fixedContent(p.Name); c != nil {
				fixed = ariaTexts(t, mount(t, fixedPage{c}).AriaSnapshot())
			}
			english := texts("en")
			for tag, kept := range map[string]map[string]bool{"es": keptInSpanish, "ar": keptInArabic} {
				other := texts(tag)
				for text := range english {
					// Only what the fixed content does not account for.
					if english[text] > fixed[text] && other[text] > fixed[text] && untranslated(text, kept) {
						t.Errorf("%s: %q is the same as in English: translate it with tr", tag, text)
					}
				}
			}
		})
	}
}

// TestOpenOverlaysAreTranslated opens what the pages' snapshots above do not
// show, a popover or a dialog, and compares its names the same way: the texts
// that kit says by itself there (tela.Labels) follow the language.
func TestOpenOverlaysAreTranslated(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		page string
		open func(tr trFunc) telatest.Locator
	}{
		{"ColorInput", func(trFunc) telatest.Locator { return telatest.ByRole("button", "#6366f1") }},
		{"DatePicker", func(tr trFunc) telatest.Locator { return telatest.ByRole("button", tr("picker.date", "Date")) }},
		{"Dialog", func(tr trFunc) telatest.Locator { return telatest.ByRole("button", tr("dialog.share", "Share")) }},
		{"AlertDialog", func(tr trFunc) telatest.Locator {
			return telatest.ByRole("button", tr("alertDialog.publish", "Publish"))
		}},
	} {
		t.Run(c.page, func(t *testing.T) {
			texts := func(tag string) map[string]int {
				a := mount(t, Stage{Page: c.page, Locale: tag})
				a.Click(c.open(trFor(i18n.For(tag))))
				return ariaTexts(t, a.AriaSnapshot())
			}
			english := texts("en")
			for tag, kept := range map[string]map[string]bool{"es": keptInSpanish, "ar": keptInArabic} {
				other := texts(tag)
				for text := range english {
					if other[text] > 0 && untranslated(text, kept) {
						t.Errorf("%s: %q is the same as in English", tag, text)
					}
				}
			}
		})
	}
}

// TestColorValueTextsAreTranslated: what a screen reader is told of the color
// picker's thumbs, which an aria snapshot does not hold.
func TestColorValueTextsAreTranslated(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ tag, area, areaValue, hue, hueValue string }{
		{"es", "Área de color", "Saturación 59%, Brillo 95%", "Tono", "Tono 239°"},
		{"ar", "منطقة اللون", "التشبع 59%، السطوع 95%", "تدرج اللون", "تدرج اللون 239°"},
	} {
		t.Run(c.tag, func(t *testing.T) {
			a := mount(t, Stage{Page: "ColorInput", Locale: c.tag})
			a.Click(telatest.ByRole("button", "#6366f1"))
			a.Expect(telatest.ByRole("slider", c.area), telatest.HasValue(c.areaValue))
			a.Expect(telatest.ByRole("slider", c.hue), telatest.HasValue(c.hueValue))
		})
	}
}

// TestSwitchingLanguageTranslatesEveryPage chooses a language in the header of
// each page: the page is then the one that starts in that language, so nothing
// keeps a text of the language before.
func TestSwitchingLanguageTranslatesEveryPage(t *testing.T) {
	t.Parallel()
	for i, p := range sidebar() {
		for j, c := range []struct{ tag, name string }{{"es", "Español"}, {"ar", "العربية"}} {
			if testing.Short() && j != i%2 {
				continue
			}
			t.Run(p.Name+"/"+c.tag, func(t *testing.T) {
				switched := mount(t, Gallery{Page: p.Name})
				chooseLanguage(switched, c.name)
				started := mount(t, Gallery{Page: p.Name, Locale: c.tag})
				got := ariaTexts(t, switched.AriaSnapshot())
				for text, n := range ariaTexts(t, started.AriaSnapshot()) {
					if got[text] != n {
						t.Errorf("%q is %d times on the page after switching, %d on the page that starts in %s", text, got[text], n, c.tag)
					}
				}
			})
		}
	}
}
