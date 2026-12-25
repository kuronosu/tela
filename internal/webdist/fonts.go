package webdist

import (
	"path"
	"sync"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/assets/fonts/jetbrainsmono"
	"github.com/kuronosu/tela/internal/assets/fonts/notocoloremoji"
	"github.com/kuronosu/tela/internal/assets/fonts/notosansarabic"
	"github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/webfont"
)

// Font is a font of a site, whose file the program fetches when its text
// first needs it (ADR-353).
type Font struct {
	// Family is the family of Tela's that the program looks the file up by
	// (internal/core's webFamilies), and empty for a file the app names
	// itself (tela.FontURL).
	Family string
	Name   string // the file's path in the site
	Data   []byte
	Italic bool
	// Latin is a smaller file with the characters of webfont.Latin, and
	// LatinName its path: the program asks for it first, and for the whole
	// file when its text has another character. The pages rendered ahead
	// name the same two (internal/webhtml).
	LatinName string
	Latin     []byte
}

// Fonts returns Tela's fonts, for the text of an app that brings none: the
// first is the one that every app without a sans-serif font of its own
// draws with.
func Fonts() []Font { return append([]Font(nil), telaFonts()...) }

var telaFonts = sync.OnceValue(func() (out []Font) {
	add := func(family string, data []byte, italic, cut bool) {
		f := Font{Family: family, Name: webfont.FileName(data, ".ttf"), Data: data, Italic: italic}
		if cut {
			latin, _, err := webfont.Subset(data, webfont.Latin)
			if err != nil {
				panic(err) // a test cuts them
			}
			f.LatinName, f.Latin = webfont.FileName(latin, ".ttf"), latin
		}
		out = append(out, f)
	}
	add(inter.Family, inter.Upright, false, true)
	add(inter.Family, inter.Italic, true, true)
	add(jetbrainsmono.Family, jetbrainsmono.Upright, false, true)
	add(jetbrainsmono.Family, jetbrainsmono.Italic, true, true)
	add(notosansarabic.Family, notosansarabic.Data, false, false)
	add(notocoloremoji.Family, notocoloremoji.Data, false, false)
	add(sourceserif4.Family, sourceserif4.Upright, false, true)
	add(sourceserif4.Family, sourceserif4.Italic, true, true)
	return out
})

// First is the name of the file that text asks for first.
func (f Font) First() string {
	if f.LatinName != "" {
		return f.LatinName
	}
	return f.Name
}

// fontFile is a file as the loader and the program know it.
type fontFile struct {
	URL    string `json:"url"`
	Latin  string `json:"latin,omitempty"`
	Italic bool   `json:"italic,omitempty"`
}

// fontFiles are the files of each family, for the loader.
func (s Site) fontFiles() map[string][]fontFile {
	m := map[string][]fontFile{}
	for _, f := range s.Fonts {
		m[f.Family] = append(m[f.Family], fontFile{f.Name, f.LatinName, f.Italic})
	}
	return m
}

// workletScript is the script of the program's sound (webaudio, ADR-421), as a
// site has it.
var workletScript = sync.OnceValue(func() File {
	data := tightJS(worklet.Script)
	return File{Name: webfont.FileName(data, ".js"), Type: types[".js"], Data: data}
})

// ProgramFiles are the files that the program asks for: those of s.Fonts, and
// the script of its sound.
func (s Site) ProgramFiles() []File {
	var out []File
	if s.Audio {
		out = append(out, workletScript())
	}
	for _, f := range s.Fonts {
		out = append(out, File{Name: f.Name, Type: types[path.Ext(f.Name)], Data: f.Data})
		if f.LatinName != "" {
			out = append(out, File{Name: f.LatinName, Type: "font/ttf", Data: f.Latin})
		}
	}
	return out
}
