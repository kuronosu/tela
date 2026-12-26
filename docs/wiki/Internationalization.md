# Internationalization

Package [`i18n`](https://pkg.go.dev/github.com/kuronosu/tela/i18n)
translates an app and formats numbers, dates and lists for the user's
locale, and switches the language while the app runs.

```go
import "github.com/kuronosu/tela/i18n"
```

| You want | Use |
|---|---|
| Messages in several languages | One JSON file per locale, loaded with [`i18n.Load`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Load) |
| To translate in a component | [`i18n.UseT`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#UseT) |
| To translate in a handler or a goroutine | [`i18n.T`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#T) |
| To switch the language | [`i18n.SetLocale`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#SetLocale) |
| Numbers, dates, times and lists | [`FormatNumber`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#FormatNumber), [`FormatDate`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#FormatDate), [`FormatTime`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#FormatTime), [`FormatList`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#FormatList), or the methods of [`UseFormatter`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#UseFormatter) |
| Calendar data | [`Formatter.MonthName`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Formatter.MonthName), [`Formatter.WeekdayName`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Formatter.WeekdayName), [`FirstDayOfWeek`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#FirstDayOfWeek) |
| Whether to lay out right to left | [`i18n.Dir`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Dir) |
| A fixed locale in a test or a preview | [`i18n.Provider`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Provider) |

## Catalogs

A catalog is a JSON object of messages in
[ICU MessageFormat](https://unicode-org.github.io/icu/userguide/format_parse/messages/),
one file per locale, named after it: `locales/en.json`, `locales/es.json`,
`locales/pt-BR.json`. Nested objects give dotted keys (`nav.home`).

```json
{
  "hello": "Hello, {name}!",
  "files": "{count, plural, =0 {No files} one {# file} other {# files}}",
  "nav": { "home": "Home" }
}
```

Embed the files and load them once, from `init` or `main`:

```go
//go:embed locales/*.json
var locales embed.FS

func init() {
	if err := i18n.Load(locales, "locales/*.json"); err != nil {
		log.Fatal(err)
	}
}
```

Every message is parsed when it is loaded, so a mistake is reported at
startup with its file, key and position, for example
`i18n: locales/en.json: message "files": 1:30: {count, plural, ...} needs an "other" case: other {...}`
for `"{count, plural, one {# file}}"`, and nothing is loaded. Loading may be repeated: a locale loaded again adds
its messages. Catalogs that change while the program runs (a reload in development, a language pack the user
installs) go through [`i18n.Replace`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Replace), which makes the
files the only catalogs in one step, and [`i18n.Unload`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Unload)
removes the catalogs of some locales, or all of them (a test leaves none behind).

### Message syntax

| Syntax | Example |
|---|---|
| Argument | `Hello, {name}!` |
| Number | `{n, number}`, `{n, number, integer}`, `{n, number, percent}`, `{n, number, currency}` (the locale's currency: its `-u-cu-`, else its region's); a plain `{n}` formats numbers for the locale too |
| Number skeleton | `{n, number, ::currency/EUR}`, `::compact-short`, `::scientific`, `::sign-always`, `::.00`; see [Number skeletons](#number-skeletons) |
| Date and time | `{when, date, long}`, `{when, time, short}` (styles `short`, `medium`, `long`, `full`; the argument is a `time.Time`) |
| Plural | `{n, plural, =0 {none} one {# item} other {# items}}`; categories `zero one two few many other` (as the language has them), `=N` for exact values, `offset:1`, and `#` for the number, formatted for the locale |
| Ordinal | `{n, selectordinal, one {#st} two {#nd} few {#rd} other {#th}}` |
| Select | `{gender, select, female {her} male {his} other {their}}` |
| Nesting | Cases hold messages, which may hold more arguments: a plural inside a select inside a plural; `#` is always the innermost enclosing plural's |
| Quoting | `''` is an apostrophe; an apostrophe quotes only when it comes right before `{`, `}` (or `#` in a plural), up to the next apostrophe: `'{'name'}'` is `{name}`; `don't` needs nothing |

A plural needs an `other` case. Number patterns (`{n, number, #,##0.00}`),
units, spellout and `choice` are not supported and fail at load time.

### Number skeletons

A number style that starts with `::` is an
[ICU skeleton](https://unicode-org.github.io/icu/userguide/format_parse/numbers/skeletons.html):
stems separated by spaces, written the long or the concise way, at most one
of each kind (one unit, one scale, one sign...): their order does not
matter, and a second stem of a kind fails at load time, as in ICU.

| What | Stems |
|---|---|
| Notation | `compact-short` `K`, `compact-long` `KK`, `scientific` `E0`, `engineering` `EE0`, `notation-simple`; `scientific/+ee/sign-always` `E+!00` (two exponent digits and its sign; also `sign-never`, and `E00`, `EE+!0`...) |
| Unit | `currency/EUR`, `percent` `%` (no scaling: 50 is "50%"), `%x100` (0.5 is "50%"), `permille`, `base-unit` |
| Currency display | `unit-width-short` (symbol), `unit-width-narrow`, `unit-width-iso-code`, `unit-width-full-name` |
| Precision | `precision-integer` `.`, `.00`, `.0#`, `.##`, `.00+`, `precision-unlimited` `.+`, `@@@`, `@@#`, `@+`, `precision-currency-standard`, `precision-currency-cash` (CHF to 0.05), `precision-increment/0.05` |
| Integer width | `integer-width/+000` `000` (three digits or more), `integer-width/##00` (two to four, the ones before dropped), `integer-width-trunc` |
| Sign | `sign-auto`, `sign-always` `+!`, `sign-never` `+_`, `sign-except-zero` `+?`, `sign-negative` `+-`, `sign-accounting` `()`, `sign-accounting-always` `()!`, `sign-accounting-except-zero` `()?`, `sign-accounting-negative` `()-` |
| Grouping | `group-off` `,_`, `group-min2` `,?`, `group-auto`, `group-on-aligned` `,!`, `group-thousands` `,=` |
| Rounding | `rounding-mode-half-even` (the default), `-half-up`, `-half-down`, `-half-ceiling`, `-half-floor`, `-ceiling`, `-floor`, `-up`, `-down` (see the modes below) |
| Other | `scale/100` (powers of ten), `latin`, `numbering-system/arab`, `decimal-auto` |

Other stems (measure units, the modes `half-odd` and `unnecessary`,
options after a precision stem) fail when the catalog loads, and a unit width
names only a currency. As in ICU, an exponent shows a plus sign only with
`sign-always` (`+!`). A percentage or per mille without a precision has no
fraction digits, and another
skeleton without a precision rounds to 3 fraction digits, as `{n, number}`
does and as `Intl.NumberFormat` does; ICU's own NumberFormatter keeps 6.

## Translating

```go
func Files(n int) tela.Node {
	t := i18n.UseT()
	return Text(t("files", "count", n)) // "3 files", "3 archivos"
}
```

Arguments are name/value pairs, like `log/slog`. A number argument is
formatted for the locale and picks the plural; a `time.Time` is a date; a
string is itself. A key that is in no catalog is returned as is, and in dev
mode (on unless the program is a release build, the app's mode under
`App.Dev`, `TELA_DEV=0` or `1` overriding) reported once on stderr; an argument that the message uses but the
call does not pass keeps its `{name}` and is reported in dev mode too.

Messages are looked up in the locale's catalog, then its parents (es-MX
uses es) and the fallback locale, which is `en` when loaded, else the first
catalog loaded, unless [`SetFallback`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#SetFallback)
says otherwise. A message that comes from another language (the fallback's)
uses its own language's plural rules.

`UseT` is a hook, so call it at the top of a component. In a handler or a
goroutine use `i18n.T`, which does not subscribe anything.

## The locale

Until you call `SetLocale`, the locale is the system's when a loaded catalog
covers its language, else the fallback: `LC_ALL`, `LC_MESSAGES` or `LANG` on
Linux, the user's default locale on Windows, the preferred languages of the
system settings on macOS, the browser's languages in a browser. Of a list of
languages, the first that a catalog covers wins. `i18n.Locale()` returns the
locale as a BCP 47 string ("es-MX").

On macOS `LC_ALL` and `LC_MESSAGES` override the system settings, but `LANG`
does not, because Terminal sets it by itself. To try an app in another language
from a terminal, run it with `LC_ALL=es_ES.UTF-8`.

```go
Button(OnClick(func(tela.MouseEvent) { i18n.SetLocale("es") }), Text("Español"))
```

`SetLocale` is safe from any goroutine. Only the components that called
`UseT`, `UseLocale` or `UseFormatter` build again, and only when the locale
really changes; the rest of the tree is untouched. `SetLocale("")` follows
the system again. A locale without a catalog still formats numbers, dates and
lists for itself (`SetLocale("fr")` with only English messages shows English
text and French numbers). [`i18n.Locales()`](https://pkg.go.dev/github.com/kuronosu/tela/i18n#Locales)
lists the loaded catalogs, for a language picker.

## Numbers, dates, times and lists

```go
f := i18n.UseFormatter() // rebuilds the component when the locale changes

f.Number(1234.5)                       // "1,234.5", "1.234,5" (de), "١٬٢٣٤٫٥" (ar-EG)
f.Number(0.12, i18n.Percent())         // "12%"
f.Number(2, i18n.MinFractionDigits(2)) // "2.00"
f.Date(t, i18n.Long)                   // "January 5, 2026", "5 de enero de 2026"
f.Date(t, i18n.Full)                   // "Monday, January 5, 2026"
f.Time(t, i18n.Short)                  // "3:04 PM", "15:04"
f.List([]string{"a", "b", "c"})        // "a, b, and c", "a, b y c", "a、b、c"
```

`i18n.FormatNumber`, `FormatDate`, `FormatTime`, `FormatDateTime` and
`FormatList` do the same for the current locale without a hook: pair them
with `UseLocale` in a component so that it rebuilds. `i18n.For("de")` is the
formatter of any locale.

### Currencies, signs and notations

The number options are those of JavaScript's `Intl.NumberFormat`, with its
defaults:

```go
f.Number(-1234.5, i18n.Currency("EUR"))  // "-€1,234.50", "-1.234,50 €" (de), "-1234,50 €" (es)
f.Number(-1234.5, i18n.Currency("USD"), i18n.CurrencySign(i18n.CurrencySignAccounting)) // "($1,234.50)"
f.Number(1234.5, i18n.Currency("USD"), i18n.CurrencyDisplay(i18n.CurrencyCode))        // "USD 1,234.50"
f.Number(1, i18n.Currency("USD"), i18n.CurrencyDisplay(i18n.CurrencyName))             // "1.00 US dollars"
f.Number(5, i18n.Currency("RUB"), i18n.CurrencyDisplay(i18n.CurrencyName),
	i18n.MaxFractionDigits(0))                     // "5 российских рублей" (ru)
f.Number(5, i18n.SignDisplay(i18n.SignAlways))   // "+5"; also SignExceptZero, SignNegative, SignNever
f.Number(1234567, i18n.Notation(i18n.NotationCompact)) // "1.2M", "1,2 Mio." (de), "123万" (ja), "12 लाख" (hi)
f.Number(2000000, i18n.Notation(i18n.NotationCompact),
	i18n.CompactDisplay(i18n.CompactLong))         // "2 million", "2 millones" (es)
f.Number(123456, i18n.Notation(i18n.NotationScientific))  // "1.235E5"
f.Number(123456, i18n.Notation(i18n.NotationEngineering)) // "123.456E3"
```

An amount has the currency's digits (2, 0 for JPY, 3 for BHD) unless the
fraction options say otherwise; a currency name takes the plural form of the
number as it is shown ("1.00 US dollars", but "1 US dollar" with no
fraction digits). Compact numbers keep two significant digits ("1.2K",
"12K", "123K") and numbers below the locale's first abbreviation are
written in full (German and Japanese do not abbreviate thousands). Ties are
rounded to the even digit by default, where `Intl.NumberFormat` rounds them
away from zero (`2.5` with no fraction digits is "2" here, "3" there);
`i18n.RoundingMode` takes Intl's nine modes, in every style and notation:

```go
f.Number(2.5, i18n.MaxFractionDigits(0), i18n.RoundingMode(i18n.RoundHalfExpand)) // "3", as Intl
f.Number(1.21, i18n.MaxFractionDigits(1), i18n.RoundingMode(i18n.RoundCeil))      // "1.3"
f.Number(1999, i18n.Notation(i18n.NotationCompact), i18n.RoundingMode(i18n.RoundTrunc)) // "1.9K"
```

| Mode | Rounds | Skeleton stem |
|---|---|---|
| `RoundHalfEven` (default) | to the nearest, ties to the even digit | `rounding-mode-half-even` |
| `RoundHalfExpand` | to the nearest, ties away from zero (Intl's default) | `rounding-mode-half-up` |
| `RoundHalfTrunc` | to the nearest, ties toward zero | `rounding-mode-half-down` |
| `RoundHalfCeil` | to the nearest, ties toward +∞ | `rounding-mode-half-ceiling` |
| `RoundHalfFloor` | to the nearest, ties toward −∞ | `rounding-mode-half-floor` |
| `RoundCeil` | toward +∞ | `rounding-mode-ceiling` |
| `RoundFloor` | toward −∞ | `rounding-mode-floor` |
| `RoundExpand` | away from zero | `rounding-mode-up` |
| `RoundTrunc` | toward zero | `rounding-mode-down` |

Currency symbols and patterns come from every CLDR locale ("S/" for PEN in
es-PE, "$" for CAD in en-CA); currency names and compact patterns from the
113 generated locales, so other locales use the closest one's. The
currencies in use, and those that ended since 2020, have data; others are
written with their code ("XYZ 1,234.50").

For calendars and date pickers, a Formatter also has the names of months and
weekdays on their own (CLDR's stand-alone form, which differs from the one in
a date in languages such as Russian: "октябрь", "5 октября") in four widths,
and the first day of the week:

```go
f.MonthName(time.October, i18n.NameWide)        // "October", "octubre", "октябрь"
f.MonthName(time.October, i18n.NameAbbreviated) // "Oct"
f.WeekdayName(time.Monday, i18n.NameShort)      // "Mo", "LU" (es), "月" (ja)
f.WeekdayName(time.Monday, i18n.NameNarrow)     // "M"
f.MonthYear(t)                                  // "October 2026", "octubre de 2026", "2026年10月", "2026. október"
f.FirstDayOfWeek()                              // time.Sunday for en-US, time.Monday for de or es-ES
i18n.FirstDayOfWeek("ar-EG")                    // time.Saturday
```

`MonthYear` is the heading of a calendar (CLDR's `yMMMM` format): the month
on its own and the year, in the locale's order and with its words
("октябрь 2026 г." in Russian, where a date says "5 октября").

The first day goes by region: the tag's own, else its language's most likely
one (`en` is the United States, `ar` Egypt), Monday when CLDR has no data;
`-u-fw-mon` and `-u-rg-gbzzzz` in the tag override it.

Plural rules are CLDR 48's, as ICU's (1,000,000 is `many` in Spanish,
French, Italian, Portuguese and Catalan); number symbols and patterns come
from CLDR 48 tables for every locale;
compact patterns, currency names, dates, lists and week data from CLDR 48
tables generated into the package for 113 locales. Other locales use the
closest one (en-SG uses en-001, es-PE uses es-419). Dates are Gregorian and
in the time's own zone, with zone abbreviations rather than localized names.

A tag can ask for any numeric numbering system with `-u-nu-`
(`en-u-nu-thai`, `ar-EG-u-nu-latn`): the digits are that system's, with the
symbols the locale has for it, else the root's (Arabic-Indic), else the
locale's Latin ones, as ICU does; an unknown or algorithmic system
(`-u-nu-roman`) is ignored.

## Tela's own texts

Tela says a few texts by itself: the names of the window buttons, the color
picker and its value texts, "Choose date" and "Pick a date", a calendar's
arrows, a combobox's button, a dialog's close
button, an alert dialog's Cancel and Continue, the buttons of a number field, the two texts of a file field, the video player's controls,
the footnotes of `kit.Markdown`, the toasts, message boxes, the standard menu items and the names of
roles that VoiceOver says and macOS lacks (`tela.role.navigation`). Each is a built-in
label with an ID and an English text ([`tela.Labels`](https://pkg.go.dev/github.com/kuronosu/tela#Labels)
lists them). A catalog message with the ID as its key translates it, and no
component needs to be told:

```json
{"tela": {"titlebar": {"close": "Cerrar"},
          "color": {"hue": "Tono", "hueValue": "Tono {value}°"},
          "video": {"minute": "{n} minuto", "minutes": "{n} minutos"}}}
```

A `{name}` in the English text is an argument of the message. `{n}` is a
number, so a message may choose a plural form with it
(`{n, plural, two {دقيقتان} few {# دقائق} other {# دقيقة}}`); `{value}`,
`{elapsed}` and the others arrive already written. A component's field, such as
`kit.Dialog.CloseLabel`, wins over the label for that component.

## Right to left

`i18n.Dir("ar")` is `i18n.RTL`, `Dir("en")` is `i18n.LTR`: the direction of
the locale's script (Arabic, Hebrew, Persian, Urdu and the other
right-to-left scripts). Give it to [`h.Dir`](https://pkg.go.dev/github.com/kuronosu/tela/h#Dir),
the `dir` attribute of HTML, at the top of the screen:

```go
func App() tela.Node {
	f := i18n.UseFormatter() // rebuilds when the locale changes
	return Div(Dir(f.Dir().String()), Class("min-h-screen p-6"), // "RTL" or "LTR"
		Header(), Content(),
	)
}
```

Direction is inherited, and under `Dir("rtl")` the layout mirrors like a
browser's:

- flex rows (and `row-reverse`) start at the right; `justify-start`,
  `justify-end`, `gap-*`, `order-*` and auto margins follow;
- grid column 1 is the rightmost; explicit and automatic placement, spans
  and `justify-*` follow;
- paragraphs are right to left: they align right by default (`text-start`
  and `text-end` follow, `text-left` and `text-right` do not), and Latin
  words, numbers and punctuation inside Arabic text are ordered by the
  Unicode bidi algorithm with a right-to-left base;
- the logical classes (`ms-*`, `ps-*`, `start-*`...) use the right as the
  start and the physical ones (`ml-*`, `left-*`...) stay where they are: see
  the table in [Styling](Styling#right-to-left);
- an absolutely positioned box without horizontal insets starts at the
  right of where it would be in flow;
- scroll containers start scrolled to the right, content overflows to the
  left, and the vertical scrollbar is on the left; `ScrollOffset`,
  `ScrollTo`, `UseScroll` and `OnScroll` use the DOM's convention (x is 0
  at the right and negative toward the left);
- `Input` and `Textarea` type right to left and align right.

`Dir("ltr")` inside a right-to-left screen goes back to left to right for
its subtree (a code sample, a phone number field).

`Dir("auto")` takes the direction of the first strong letter of the
element's text (of its value in an `Input` or `Textarea`, as you type),
like HTML's `dir="auto"`, for user content in either direction:

```go
P(Dir("auto"), Text(comment.Body)) // an Arabic comment is right to left
```

The direction is not part of `i18n.Provider`: a Provider is a context
without a box of its own, so it cannot lay anything out. Put the `Dir` on
the element under it, as above.

`Dir` on an inline element inside a paragraph (`Span`, `Strong`, `A`)
isolates its text, as in HTML: it is ordered by itself and does not
reorder the words around it. Use it for a name or a number of unknown
direction in a sentence:

```go
P(Text("Written by "), Span(Dir("auto"), Text(comment.Author)), Text(" (3 replies)"))
```

`divide-x-*` is direction-aware: the line is on the inline end of each
child but the last, so in an `rtl` row it is on the left.

The [`examples/kit`](https://github.com/kuronosu/tela/tree/main/examples/kit)
gallery switches between English, Spanish and Arabic, right to left included:
`tela dev --preview Internationalization ./examples/kit`.

## Testing

`i18n.Provider` fixes the locale of its subtree, so a test does not touch the
process-wide locale:

```go
func TestSettingsInSpanish(t *testing.T) {
	app := telatest.Mount(t, i18n.Provider("es", Settings()))
	app.ExpectText("Ajustes")
}
```

The catalogs themselves are loaded globally; tests that call `SetLocale` or
`Load` should not run in parallel with each other.
