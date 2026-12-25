// Package de embeds the German hyphenation dictionary for apps whose text
// uses the hyphens-auto class: the patterns Chromium hyphenates German
// with, for the spelling in use since 2006. Importing it adds about 72 KB to
// the binary; an app that does not import it carries no German patterns.
//
//	import "github.com/kuronosu/tela/hyphen/de"
//
//	tela.Main(tela.App{
//	    Title:       "Notizen",
//	    Hyphenation: []tela.Hyphenation{de.German},
//	    Root:        Notizen(),
//	})
//
// Text breaks with it where its language is German (h.Lang("de"), or
// tela.SetDefaultLang for the whole app), in every region ("de-DE",
// "de-AT", "de-CH"...). The dictionary is compiled when text first needs
// it.
//
// License: MIT, Copyright (c) 2013-2017 Stephan Hennig, Werner Lemberg,
// Guenter Milde, Sander van Geloven, Georg Pfeiffer, Gisbert W. Selke,
// Tobias Wendorf. See THIRD_PARTY.md.
package de

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/hyphen/de"
)

// German hyphenates German (Chromium's de-1996 dictionary: dehyphn-x
// 2017-03-31).
var German = tela.HyphenationPatterns("de-1996", asset.German, "")
