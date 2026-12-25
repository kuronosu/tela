package web

import (
	"strings"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/userfiles"
)

// acceptList is the accept attribute of a file input for a dialog's filters:
// all the types together, since the browser shows no list to choose from;
// empty for every file.
func acceptList(filters []platform.FileFilter) string {
	return strings.Join(userfiles.Types(filters), ",")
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
