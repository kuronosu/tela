package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Avatar page, and the pictures it uses. What a page shows is written
// with tr: in English here, and in Spanish and Arabic in the catalogs.

// avatarColors are the nine named colors of the recipe, each with a person.
var avatarColors = []struct{ Color, Name string }{
	{"red", "Rosa Díaz"}, {"orange", "Omar Haddad"}, {"amber", "Ana García"}, {"emerald", "Emma Weber"}, {"teal", "Tomás Vega"},
	{"sky", "Sofía Ríos"}, {"indigo", "Ines Silva"}, {"violet", "Victor Hugo"}, {"pink", "Paula Ortiz"},
}

func avatarPage() tela.Node {
	tr := useTr()
	people := []struct{ Name, Initials string }{
		{"Mei Tanaka", "MT"}, {"Ana García", "AG"}, {"Omar Haddad", "OH"}, {"Lena Fischer", "LF"},
	}
	// team is a group of people, some with a picture and the others with
	// their initials, each with the color its name gives.
	team := []kit.Avatar{
		{Name: "Mei Tanaka", Src: SrcBytes(portrait(0))},
		{Name: "Ana García", Color: kit.AvatarAuto},
		{Name: "Omar Haddad", Src: SrcBytes(portrait(1))},
		{Name: "Lena Fischer", Color: kit.AvatarAuto},
		{Name: "Tomás Vega", Color: kit.AvatarAuto},
		{Name: "Sofía Ríos", Src: SrcBytes(portrait(2))},
	}
	var auto []kit.Avatar
	var list []tela.Child
	for _, p := range people {
		auto = append(auto, kit.Avatar{Name: p.Name, Color: kit.AvatarAuto})
		list = append(list, Div(Key(p.Name), Class("flex items-center gap-3"),
			kit.Avatar{Alt: p.Name, Fallback: p.Initials},
			Div(Class("flex flex-col text-sm"), Span(Class("font-medium"), Text(p.Name)),
				muted(fmt.Sprintf("%s@telaui.dev", strings.ToLower(p.Initials))))))
	}
	var named []tela.Child
	for _, c := range avatarColors {
		named = append(named, Div(Key(c.Color), Class("flex flex-col items-center gap-1.5"),
			kit.Avatar{Name: c.Name, Color: kit.AvatarColor(c.Color), Size: kit.Lg},
			Span(Dir("ltr"), Class("font-mono text-xs text-muted-foreground"), Text(c.Color))))
	}
	return grid(
		demo(tr("avatar.sizesDemo", "Sizes"), tr("avatar.sizesNote", "Sm (24 px), the default (32 px) and Lg (40 px). Without a Src the fallback is shown; with one, the picture is painted over it."), "",
			kit.Avatar{Size: kit.Sm, Fallback: "SM"},
			kit.Avatar{Fallback: "MD"},
			kit.Avatar{Size: kit.Lg, Fallback: "LG"},
			kit.Avatar{Size: kit.Lg, Src: SrcBytes(portrait(3)), Alt: tr("avatar.alt", "A portrait"), Fallback: "PT"},
		),
		demo(tr("avatar.namedColorsDemo", "Named colors"), tr("avatar.namedColorsNote", "Color is a name from the recipe: the nine of Tailwind's palette that read well under white text."), "flex flex-wrap items-start gap-x-5 gap-y-4", Fragment(named...)),
		demo(tr("avatar.automaticColorAndInitialsDemo", "Automatic color and initials"), tr("avatar.automaticColorAndInitialsNote", "Name gives the initials (the first letters of its first and last words) and, with Color AvatarAuto, a color that stays the same for the same name everywhere."), "",
			Fragment(avatarsOf(auto)...)),
		demo(tr("avatar.nameAltAndFallbackDemo", "Name, Alt and Fallback"), tr("avatar.nameAltAndFallbackNote", "Name is the alt of a picture and the source of the initials; a Fallback of your own and an Alt do the same by hand."), "",
			kit.Avatar{Name: "Mei Tanaka", Src: SrcBytes(portrait(0)), Size: kit.Lg},
			kit.Avatar{Name: "Mei Tanaka", Color: kit.AvatarAuto, Size: kit.Lg},
			kit.Avatar{Alt: tr("avatar.alt", "A portrait"), Fallback: "?", Size: kit.Lg},
			kit.Avatar{Name: "Ada Lovelace", Fallback: "AL", FallbackClass: "bg-linear-to-br from-fuchsia-500 to-indigo-500 text-white", Size: kit.Lg},
		),
		demo(tr("avatar.groupDemo", "Group"), tr("avatar.groupNote", "kit.AvatarGroup overlaps avatars with a ring in the background color and counts the rest: Max draws that many, Total says how many there are."), col,
			kit.AvatarGroup{Avatars: team[:4], Max: 3, Total: 8, Size: kit.Lg, AriaLabel: tr("avatar.team", "Team")},
			kit.AvatarGroup{Avatars: team, Max: 4, AriaLabel: tr("avatar.team", "Team")},
			kit.AvatarGroup{Avatars: team[:3], Size: kit.Sm, AriaLabel: tr("avatar.team", "Team")},
		),
		demo(tr("avatar.picturesAndInitialsDemo", "Pictures and initials"), tr("avatar.picturesAndInitialsNote", "Avatars with a picture and avatars with initials mix in one group; the ring is as wide as the surface."), "",
			kit.AvatarGroup{Avatars: team[:3], Total: 12, Size: kit.Lg, AriaLabel: tr("avatar.team", "Team")},
		),
		demo(tr("avatar.onACardDemo", "On a card"), tr("avatar.onACardNote", "On a different surface the ring takes its color: AvatarClass \"ring-card\"."), "",
			kit.Card{Class: "w-full max-w-sm", TitleLevel: 2, Title: tr("avatar.cardTitle", "Design team"),
				Description: tr("avatar.cardText", "Eight people work on this project."),
				Children:    kit.AvatarGroup{Avatars: team, Max: 5, Total: 8, AvatarClass: "ring-card", AriaLabel: tr("avatar.team", "Team")}}),
		demo(tr("avatar.inAListDemo", "In a list"), tr("avatar.inAListNote", "A person, as a row."), col, Fragment(list...)),
	)
}

// avatarsOf is the avatars as children.
func avatarsOf(as []kit.Avatar) []tela.Child {
	out := make([]tela.Child, len(as))
	for i, a := range as {
		a.Size = kit.Lg
		out[i] = a
	}
	return out
}

// portraits are the pictures the Avatar demos use: a head and shoulders over
// a gradient, drawn here so that the gallery needs no image file and the
// pictures are the same on every run. Each has its own two colors.
var portraits = [][2]color.RGBA{
	{{0xfb, 0xbf, 0x24, 255}, {0xea, 0x58, 0x0c, 255}},
	{{0x38, 0xbd, 0xf8, 255}, {0x4f, 0x46, 0xe5, 255}},
	{{0x34, 0xd3, 0x99, 255}, {0x0d, 0x94, 0x88, 255}},
	{{0xf4, 0x72, 0xb6, 255}, {0x7c, 0x3a, 0xed, 255}},
}

var portraitBytes sync.Map

// portrait is the PNG of the i-th picture (a 96 px square).
func portrait(i int) []byte {
	if b, ok := portraitBytes.Load(i); ok {
		return b.([]byte)
	}
	const n = 96
	c := portraits[i%len(portraits)]
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	mix := func(a, b uint8, t float64) uint8 { return uint8(float64(a)*(1-t) + float64(b)*t) }
	for y := range n {
		for x := range n {
			t := float64(x+y) / float64(2*n)
			px := color.RGBA{mix(c[0].R, c[1].R, t), mix(c[0].G, c[1].G, t), mix(c[0].B, c[1].B, t), 255}
			// The head: a disc; the shoulders: a wide ellipse below it.
			dx, dy := float64(x)-48, float64(y)-38
			shoulders := (float64(x)-48)*(float64(x)-48)/(36*36) + (float64(y)-100)*(float64(y)-100)/(34*34)
			if dx*dx+dy*dy < 17*17 || shoulders < 1 {
				px = color.RGBA{0xff, 0xff, 0xff, 255}
				if dx*dx+dy*dy >= 17*17 {
					px = color.RGBA{0xf5, 0xf5, 0xf4, 255}
				}
			}
			img.SetRGBA(x, y, px)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	portraitBytes.Store(i, buf.Bytes())
	return buf.Bytes()
}
