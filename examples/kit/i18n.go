package main

import (
	"embed"
	"fmt"
	"strings"

	"github.com/kuronosu/tela/i18n"
)

// The gallery speaks three languages: English, Spanish and Arabic (which
// also lays the window out right to left). Their catalogs are
// locales/*.json, ICU MessageFormat embedded here and loaded at startup.
// They hold the Internationalization page's messages (with the texts its
// DatePicker passes to kit's fields, "kit.*"), under "tela.*" the
// texts that Tela's components say by themselves (tela.Labels: the date
// pickers' placeholders, the month buttons, the color picker's names, the
// video player's controls and the rest, so no page passes them) and, under "gallery.<id>", every other word of the gallery: the
// header, the sidebar, the titles, summaries and notes of the pages and what
// their stages show (see tr). What stays English is Go (identifiers, code
// and snippets), names of people, brands and files, and the documents of the
// Markdown page.

//go:embed locales/*.json
var locales embed.FS

func init() {
	if err := i18n.Load(locales, "locales/*.json"); err != nil {
		panic(err)
	}
}

// languages are the locales of the header's Language menu, in its order.
// Each is named in its own language by the catalog's "language" key.
var languages = []string{"en", "es", "ar"}

// kitText are the texts that the Internationalization page passes to the
// fields of its DatePicker, from the kit.* keys: a field wins over the
// built-in label.
type kitText struct{ PickDate, Previous, Next string }

// kitTextFor reads the kit.* keys of the formatter's language.
func kitTextFor(f i18n.Formatter) kitText {
	return kitText{PickDate: f.T("kit.pickDate"), Previous: f.T("kit.previous"), Next: f.T("kit.next")}
}

// narrowWeekdays asks the calendars for one-letter weekday names: Arabic's
// short ones are as long as words and do not fit a 32 px cell.
func narrowWeekdays(f i18n.Formatter) bool { return f.Locale() == "ar" }

// trFunc is a text of the gallery in the language of the window: English in
// the code, Spanish and Arabic in the catalogs under "gallery.<id>", the way
// every text the gallery shows is written:
//
//	tr := useTr()
//	Text(tr("alert.heads", "Heads up!"))
//	Text(tr("button.clicked", "Clicked {n} times", "n", f.Number(3)))
//
// The English text may have {name} placeholders, filled from the name/value
// pairs of args in every language; a translation may choose a plural form
// with them ("{n, plural, ...}"). TestCatalogsHaveEveryText reads the sources
// and the table of pages, so an id without a Spanish and an Arabic message,
// or a message no code uses, fails it, and TestEveryPageIsTranslated fails
// for a text written without tr.
type trFunc func(id, en string, args ...any) string

// trFor is tr for the formatter's language.
func trFor(f i18n.Formatter) trFunc {
	if f.Locale() == "en" {
		return func(_, en string, args ...any) string {
			for i := 0; i+1 < len(args); i += 2 {
				name, _ := args[i].(string)
				en = strings.ReplaceAll(en, "{"+name+"}", fmt.Sprint(args[i+1]))
			}
			return en
		}
	}
	return func(id, _ string, args ...any) string { return f.T("gallery."+id, args...) }
}

// useTr is trFor for the language of the window; the component builds
// again when it changes.
func useTr() trFunc { return trFor(i18n.UseFormatter()) }
