package main

import (
	"regexp"
	"strconv"

	"github.com/kuronosu/tela"
)

// Prefs is the whole form: comparable, so edited != saved means "unsaved".
type Prefs struct {
	// General
	Library, Import string
	SkipDuplicates  bool
	Language        string
	// Develop
	Look             string
	Sharpen, Noise   float64
	Lens, Straighten bool
	// Export
	Format, ColorSpace string
	Quality            float64
	Resize, Custom     string
	Watermark          bool
	WmText, WmColor    string
	// Safelight
	Theme, Density string
	Accent         tela.Color
	Thumb          float64
	// Account
	Name, Email string
}

var defaults = Prefs{
	Library: "/home/ana/Pictures/Darkroom Library", Import: "copy", SkipDuplicates: true, Language: "en",
	Look: "portra", Sharpen: 40, Noise: 25, Lens: true, Straighten: false,
	Format: "jpeg", ColorSpace: "srgb", Quality: 90, Resize: "off", Custom: "3000",
	Watermark: false, WmText: "© Ana Ruiz", WmColor: "white",
	Theme: "system", Density: "default", Accent: safelight, Thumb: 160,
	Name: "Ana Ruiz", Email: "ana.ruiz@darkroom.app",
}

var emailRE = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]{2,}$`)

func emailError(s string) string {
	if !emailRE.MatchString(s) {
		return "That address doesn't look right. Try name@domain.com."
	}
	return ""
}

func customError(p Prefs) string {
	if p.Resize != "custom" {
		return ""
	}
	n, err := strconv.Atoi(p.Custom)
	if err != nil || n < 256 || n > 16384 {
		return "Enter a whole number of pixels between 256 and 16384."
	}
	return ""
}

func (p Prefs) valid() bool { return emailError(p.Email) == "" && customError(p) == "" }

// changed reports whether the fields of a section differ from base's.
func (p Prefs) changed(section string, base Prefs) bool {
	q := base
	switch section {
	case "General":
		q.Library, q.Import, q.SkipDuplicates, q.Language = p.Library, p.Import, p.SkipDuplicates, p.Language
	case "Develop":
		q.Look, q.Sharpen, q.Noise, q.Lens, q.Straighten = p.Look, p.Sharpen, p.Noise, p.Lens, p.Straighten
	case "Export":
		q.Format, q.ColorSpace, q.Quality, q.Resize, q.Custom = p.Format, p.ColorSpace, p.Quality, p.Resize, p.Custom
		q.Watermark, q.WmText, q.WmColor = p.Watermark, p.WmText, p.WmColor
	case "Safelight":
		q.Theme, q.Density, q.Accent, q.Thumb = p.Theme, p.Density, p.Accent, p.Thumb
	case "Account":
		q.Name, q.Email = p.Name, p.Email
	}
	return q != base
}
