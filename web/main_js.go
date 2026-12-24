//go:build js

package web

import "github.com/kuronosu/tela"

// Main runs the app in the page: the main function of an app with a server.
func Main(app tela.App) { tela.Main(app) }

// ParseFlags reports false: a page has no command line, and the flags of the
// app keep their defaults.
func ParseFlags() (serving bool) { return false }
