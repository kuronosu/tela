package web

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// extensions returns the file name extensions of the patterns (".png" of
// "*.png", ".gz" of "*.tar.gz"), and nil when one of them is not of that
// kind: a browser filters by extension only.
func extensions(patterns []string) []string {
	var out []string
	for _, p := range patterns {
		ext := ""
		if i := strings.LastIndexByte(p, '.'); i > 0 && p[0] == '*' {
			ext = p[i:]
		}
		if len(ext) < 2 || len(ext) > 16 || strings.ContainsAny(ext, "*?[]{}, ") {
			return nil
		}
		out = append(out, ext)
	}
	return out
}

// acceptList is the accept attribute of a file input for a dialog's filters:
// all the types together, since the browser shows no list to choose from;
// empty for every file.
func acceptList(filters []platform.FileFilter) string {
	var all []string
	for _, f := range filters {
		exts := extensions(f.Patterns)
		if exts == nil {
			return ""
		}
		all = append(all, exts...)
	}
	return strings.Join(all, ",")
}

// saveName is the suggested name of a file to save, one element of a path.
func saveName(opts platform.FileDialogOptions) string {
	name := opts.Name
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if name != "" && name != "." && name != ".." {
		return name
	}
	for _, f := range opts.Filters {
		if exts := extensions(f.Patterns); exts != nil {
			return "untitled" + exts[0]
		}
	}
	return "untitled"
}

// distinct gives the files of a drop or a paste, of which several may have one
// name, names of their own: the second a.txt is a-2.txt.
func distinct(names []string) []string {
	out := make([]string, len(names))
	used := map[string]bool{}
	for i, name := range names {
		ext := filepath.Ext(name)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(names[i], ext), n, ext)
		}
		used[name], out[i] = true, name
	}
	return out
}

// dragTypes are the types of a DataTransfer: "Files" is a list of paths.
func dragTypes(dom []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range dom {
		if t == "Files" {
			t = platform.MIMEURIList
		}
		t = telaType(t)
		if strings.Contains(t, "/") && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// dropAllowed maps DataTransfer.effectAllowed.
func dropAllowed(s string) platform.DropEffect {
	var e platform.DropEffect
	l := strings.ToLower(s)
	if strings.Contains(l, "copy") {
		e |= platform.DropCopy
	}
	if strings.Contains(l, "move") {
		e |= platform.DropMove
	}
	if strings.Contains(l, "link") {
		e |= platform.DropLink
	}
	if l == "all" || l == "uninitialized" {
		return platform.DropAll
	}
	return e
}

// effectAllowed is dropAllowed's inverse.
func effectAllowed(e platform.DropEffect) string {
	switch e {
	case platform.DropCopy | platform.DropMove:
		return "copyMove"
	case platform.DropCopy | platform.DropLink:
		return "copyLink"
	case platform.DropLink | platform.DropMove:
		return "linkMove"
	case platform.DropAll:
		return "all"
	}
	return e.String()
}

// outgoing is what a drag of the app gives to other pages and programs: the
// data that is text, and the path of its first file. What is not text goes
// empty: they see the type, and a browser drags nothing without any. The
// app's paths say nothing outside it.
func outgoing(data platform.Data) (text platform.Data, file string) {
	for _, e := range data {
		if e.Type == platform.MIMEURIList {
			if paths, ok := data.Paths(); ok {
				file = paths[0]
			}
			links := slices.DeleteFunc(platform.ParseURIList(e.Bytes), func(u string) bool {
				return len(u) >= 5 && strings.EqualFold(u[:5], "file:")
			})
			if len(links) == 0 {
				continue
			}
			e.Bytes = platform.URIList(links)
		} else if !utf8.Valid(e.Bytes) {
			e.Bytes = nil
		}
		text = append(text, e)
	}
	return text, file
}

// straight returns img, whose colors are multiplied by their alpha, with the
// colors as a canvas takes them.
func straight(img *image.RGBA) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy()))
	for y := range out.Rect.Dy() {
		row := out.Pix[y*out.Stride:][:out.Stride]
		copy(row, img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):])
		for i := 0; i < len(row); i += 4 {
			if a := int(row[i+3]); a != 0 && a != 255 {
				for c := i; c < i+3; c++ {
					row[c] = uint8(min((int(row[c])*255+a/2)/a, 255))
				}
			}
		}
	}
	return out
}

// telaType maps a type of the browser's to Tela's: domType's inverse.
func telaType(t string) string {
	if t == "text/plain" {
		return platform.MIMEText
	}
	return strings.TrimPrefix(t, "web ")
}
