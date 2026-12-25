// Package de embeds the German hyphenation dictionary, in the compact
// form internal/text reads (text.NewHyphenator), generated from the TeX
// patterns in ../src by ../gen.
//
// The package is a leaf: it depends on nothing but the standard library and
// is imported only by the packages that choose to embed German
// hyphenation (hyphen/de, tests; ADR-412). License: MIT, Copyright (c)
// 2013-2017 Stephan Hennig, Werner Lemberg, Guenter Milde, Sander van
// Geloven, Georg Pfeiffer, Gisbert W. Selke, Tobias Wendorf (../src/de/;
// THIRD_PARTY.md).
package de

import _ "embed"

// German is the dictionary of German (Chromium's hyph-de-1996: dehyphn-x
// 2017-03-31, the spelling of 2006).
//
//go:embed de.hyph
var German string
