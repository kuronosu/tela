package web

import (
	"fmt"
	"path/filepath"
	"strings"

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

// telaType maps a type of the browser's to Tela's: domType's inverse.
func telaType(t string) string {
	if t == "text/plain" {
		return platform.MIMEText
	}
	return strings.TrimPrefix(t, "web ")
}

// mimeTypes are the types of the files that browsers share, by extension:
// Chromium refuses the others, and one without its type.
var mimeTypes = map[string]string{
	".txt": "text/plain", ".md": "text/plain", ".csv": "text/csv", ".html": "text/html", ".css": "text/css",
	".pdf": "application/pdf",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".bmp": "image/bmp", ".svg": "image/svg+xml",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".flac": "audio/flac",
	".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
}

// mimeOf is the type of a file by its name.
func mimeOf(path string) string {
	if t := mimeTypes[strings.ToLower(filepath.Ext(path))]; t != "" {
		return t
	}
	return "application/octet-stream"
}
