//go:build !js

package core

import "github.com/kuronosu/tela/internal/text"

// webFonts: fonts come from the page (webfonts.go).
const webFonts = false

func addWebFonts(*text.Collection) {}

// webFiles returns no files: Font.Check refuses the fonts of a page here.
func webFiles(string, []string) []*text.RemoteFile { return nil }
