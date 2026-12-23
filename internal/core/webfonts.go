package core

import (
	"errors"
	"slices"
	"time"

	"github.com/go-text/typesetting/language"
	"github.com/kuronosu/tela/internal/text"
)

// The fonts of a page (ADR-353). A browser tells a program nothing about
// the installed fonts, so tela build -web puts Tela's own beside the
// program (internal/webdist) and text fetches the ones it needs: an app
// that names no font draws Inter, JetBrains Mono, Source Serif 4, Noto
// Sans Arabic and Noto Color Emoji without a byte of them in the program.

// webFamily is one of Tela's families as the program knows it before its
// files are here.
type webFamily struct {
	name     string
	generics []string
	scripts  []language.Script
	// covers reports the characters that are worth a download when the
	// families before it lack them; nil is all of them. A test holds it to
	// the font's own table.
	covers func(r rune) bool
}

// WebFonts returns the fonts of webFamilies as sources, for the pages that are
// made ahead of a program; files gives those of a family, and nil leaves it out.
func WebFonts(files func(family string) [][]byte) (out []*text.FontSource) {
	for _, f := range webFamilies {
		if data := files(f.name); data != nil {
			out = append(out, &text.FontSource{Family: f.name, Generics: f.generics, Scripts: f.scripts, Data: data})
		}
	}
	return out
}

// webFamilies are the families of a page, in the order text falls back
// through them, which is internal/stdfonts's.
var webFamilies = []webFamily{
	{"Inter", []string{"sans-serif", "system-ui", "ui-sans-serif"}, nil, func(r rune) bool { return r < 0x600 || r >= 0xE00 && inRanges(interRanges, r) }},
	{"JetBrains Mono", []string{"monospace", "ui-monospace"}, nil, func(r rune) bool { return r < 0x530 || inRanges(monoRanges, r) }},
	{"Noto Sans Arabic", nil, []language.Script{language.Arabic}, func(r rune) bool { return inRanges(arabicRanges, r) }},
	{"Noto Color Emoji", []string{"emoji"}, nil, text.IsEmoji},
	{"Source Serif 4", []string{"serif", "ui-serif"}, nil, func(r rune) bool { return r < 0x530 || inRanges(serifRanges, r) }},
}

// Ranges of characters, first and last, sorted.
var (
	// webLatin is webfont.Latin: the characters of the small file of a font,
	// which text fetches before the whole one.
	webLatin = []uint16{
		0x20, 0xFF, 0x131, 0x131, 0x152, 0x153, 0x2BB, 0x2BC, 0x2C6, 0x2C6, 0x2DA, 0x2DA, 0x2DC, 0x2DC, 0x300, 0x304, 0x308, 0x308,
		0x329, 0x329, 0x2000, 0x206F, 0x20AC, 0x20AC, 0x2122, 0x2122, 0x2190, 0x2193, 0x2212, 0x2212, 0x2215, 0x2215, 0x2318, 0x2318,
		0x2713, 0x2713, 0xFEFF, 0xFEFF, 0xFFFD, 0xFFFD,
	}
	interRanges = []uint16{0xE3F, 0xE3F, 0x1D00, 0x2BFF, 0x2C60, 0x2C7F, 0x2E00, 0x2E7F, 0xA640, 0xA9FF, 0xE000, 0xF8FF, 0xFE00, 0xFE6F}
	monoRanges  = []uint16{
		0x1E80, 0x1E85, 0x1E9E, 0x1EF9, 0x2001, 0x200B, 0x2010, 0x2026, 0x2030, 0x2046, 0x2070, 0x2070, 0x2074, 0x2089, 0x20AB, 0x20B4,
		0x20BD, 0x20BF, 0x2102, 0x2102, 0x210D, 0x210D, 0x2113, 0x2124, 0x212E, 0x212E, 0x2140, 0x2140, 0x218A, 0x218B, 0x2190, 0x2199,
		0x219D, 0x21AD, 0x21BE, 0x21BE, 0x21C9, 0x21C9, 0x21D0, 0x21D4, 0x21DB, 0x21DF, 0x21E5, 0x21EA, 0x2200, 0x221A, 0x221E, 0x221E,
		0x2223, 0x222B, 0x2234, 0x223E, 0x2243, 0x224D, 0x2254, 0x2257, 0x225F, 0x2265, 0x226A, 0x2273, 0x227A, 0x227C, 0x2282, 0x2289,
		0x228E, 0x22A5, 0x22B4, 0x22B4, 0x22B8, 0x22BD, 0x22C2, 0x22CA, 0x22CE, 0x22D0, 0x22E2, 0x22E2, 0x22EE, 0x22F1, 0x2302, 0x230B,
		0x2318, 0x2318, 0x231C, 0x231F, 0x2324, 0x232B, 0x2336, 0x237A, 0x2389, 0x238B, 0x2395, 0x2395, 0x239B, 0x23AD, 0x23CE, 0x23CE,
		0x23FB, 0x2424, 0x2500, 0x25A1, 0x25AA, 0x25AB, 0x25B2, 0x25CF, 0x25D4, 0x25D5, 0x25E6, 0x25EB, 0x25EF, 0x25EF, 0x25F6, 0x25F6,
		0x266D, 0x266F, 0x2687, 0x2687, 0x26A0, 0x26A1, 0x2713, 0x2717, 0x2736, 0x2736, 0x276E, 0x2771, 0x2794, 0x2794, 0x279C, 0x279E,
		0x27C5, 0x27C6, 0x27DC, 0x27DC, 0x27E6, 0x27EB, 0x27F5, 0x27F7, 0x2916, 0x2916, 0x294A, 0x294A, 0x2987, 0x2988, 0x2A00, 0x2A00,
		0x2A05, 0x2A06, 0x2B58, 0x2B58, 0xE0A0, 0xE0B3, 0xFF5B, 0xFF5D,
	}
	serifRanges = []uint16{
		0x1D43, 0x1D43, 0x1D47, 0x1D49, 0x1D4D, 0x1D52, 0x1D56, 0x1D5B, 0x1D9C, 0x1D9C, 0x1DA0, 0x1DA0, 0x1DBB, 0x1DBB, 0x1E0C, 0x1E97,
		0x1E9E, 0x1EF9, 0x2002, 0x200B, 0x2010, 0x2026, 0x202F, 0x2049, 0x2070, 0x208E, 0x20A1, 0x20BF, 0x2113, 0x2117, 0x2120, 0x2122,
		0x2126, 0x2126, 0x212E, 0x212E, 0x2153, 0x215E, 0x2190, 0x2199, 0x2202, 0x2206, 0x220F, 0x2215, 0x2219, 0x221A, 0x221E, 0x221E,
		0x222B, 0x222B, 0x2248, 0x2248, 0x2260, 0x2260, 0x2264, 0x2265, 0x25A0, 0x25A0, 0x25B2, 0x25CA, 0x2610, 0x2611, 0x266A, 0x266A,
		0x2713, 0x2713, 0x2752, 0x2752, 0x2E3A, 0x2E3B, 0xFB00, 0xFB04,
	}
	arabicRanges = []uint16{
		0x20, 0x7E, 0x600, 0x6FF, 0x750, 0x77F, 0x870, 0x8FF, 0x2009, 0x2026, 0x25CC, 0x25CC, 0xFB50, 0xFDFF, 0xFE70, 0xFEFF,
	}
)

func inRanges(ranges []uint16, r rune) bool {
	i, found := slices.BinarySearchFunc(ranges, r, func(v uint16, r rune) int { return int(rune(v) - r) })
	return found || i%2 == 1
}

// awaitDefaultFont asks for the font of the app's plain text before
// anything is built, and gives it a moment: the page began its download with
// the program's, so it is usually here already and the first build lays its
// text out once.
func awaitDefaultFont(c *text.Collection) {
	arrived := make(chan struct{}, 1)
	c.OnFontsArrived(func() {
		select {
		case arrived <- struct{}{}:
		default:
		}
	})
	defer c.OnFontsArrived(nil) // the Host sets its own (watchFonts)
	if c.Face(text.Query{Families: []string{"sans-serif"}}, 16); !c.WaitingForFonts() {
		return
	}
	select {
	case <-arrived:
	case <-time.After(50 * time.Millisecond):
	}
}

// WebFont returns the family of a page that Tela's font packages stand for
// in a browser, where they embed nothing.
func WebFont(family string) Font { return Font{b: &fontBase{given: family, web: true}} }

// FontURL returns the font of files that a page fetches when text first
// needs them.
func FontURL(family string, urls ...string) Font {
	b := &fontBase{given: family, web: true, urls: slices.Clone(urls)}
	switch {
	case family == "":
		b.err = errors.New("tela.FontURL: give the font a family name, such as tela.FontURL(\"Lora\", \"fonts/Lora.ttf\")")
	case len(urls) == 0 || slices.Contains(urls, ""):
		b.err = errors.New("tela.FontURL: give the URL of at least one font file, such as tela.FontURL(\"Lora\", \"fonts/Lora.ttf\")")
	case !webFonts:
		b.err = errors.New("tela.FontURL is for web builds, whose page fetches the file; give the other systems the font with tela.FontData, choosing with a //go:build js file and a //go:build !js one")
	}
	return Font{b: b}
}
