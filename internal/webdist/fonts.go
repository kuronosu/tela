package webdist

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/assets/fonts/jetbrainsmono"
	"github.com/kuronosu/tela/internal/assets/fonts/notocoloremoji"
	"github.com/kuronosu/tela/internal/assets/fonts/notosansarabic"
	"github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
)

// Font is a font file of a site, which the program fetches when its text
// first needs it (ADR-353).
type Font struct {
	// Family is the family of Tela's that the program looks the file up by
	// (internal/core's webFamilies), and empty for a file the app names
	// itself (tela.FontURL).
	Family string
	Name   string // the file's path in the site
	Data   []byte
}

// fontFile matches the names of Tela's fonts, and their copies.
var fontFile = regexp.MustCompile(`^[a-z-]+\.[0-9a-f]{12}\.ttf(\.br|\.gz)?(\.tmp)?$`)

// fontDir is the folder of a site that has Tela's fonts.
const fontDir = "fonts"

// Fonts returns Tela's fonts, for the text of an app that brings none: the
// first is the one that every app without a sans-serif font of its own
// draws with.
func Fonts() []Font {
	var out []Font
	add := func(family, name string, data []byte) {
		h := sha256.Sum256(data)
		out = append(out, Font{family, fontDir + "/" + name + "." + hex.EncodeToString(h[:6]) + ".ttf", data})
	}
	add(inter.Family, "inter", inter.Upright)
	add(inter.Family, "inter-italic", inter.Italic)
	add(jetbrainsmono.Family, "jetbrains-mono", jetbrainsmono.Upright)
	add(jetbrainsmono.Family, "jetbrains-mono-italic", jetbrainsmono.Italic)
	add(notosansarabic.Family, "noto-sans-arabic", notosansarabic.Data)
	add(notocoloremoji.Family, "noto-color-emoji", notocoloremoji.Data)
	add(sourceserif4.Family, "source-serif", sourceserif4.Upright)
	add(sourceserif4.Family, "source-serif-italic", sourceserif4.Italic)
	return out
}

// fontNames are the files of each family, for the loader.
func (s Site) fontNames() map[string][]string {
	m := map[string][]string{}
	for _, f := range s.Fonts {
		m[f.Family] = append(m[f.Family], f.Name)
	}
	return m
}
