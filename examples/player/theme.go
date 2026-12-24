package main

import "github.com/kuronosu/tela/kit"

// theme is the window's: kit's own. App forces its dark scheme.
var theme = kit.Theme()

// playerStyle is kit's default style with two button sizes for the
// transport: "transport" (previous, next) and "play". Their icons are
// filled (Lucide draws outlines; fill-current makes the triangle and the
// bars solid, as players do). A recipe edit, not a component of its own:
// kit.StyleProvider applies it to the player.
var playerStyle = func() *kit.Style {
	s := kit.DefaultStyle()
	s.Button.Sizes["transport"] = "size-12 rounded-full"
	s.Button.IconSizes["transport"] = "size-5"
	s.Button.Sizes["play"] = "size-16 rounded-full"
	s.Button.IconSizes["play"] = "size-7"
	s.Button.Icon += " fill-current"
	return &s
}()

const (
	transport kit.Size = "transport"
	play      kit.Size = "play"
)
