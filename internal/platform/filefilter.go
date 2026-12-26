package platform

import "strings"

// FilterExtensions returns the file name extensions of the patterns (".png" of
// "*.png", ".gz" of "*.tar.gz"), and nil when one of them is not of that
// kind: a browser filters by extension only.
func FilterExtensions(patterns []string) []string {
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

// AcceptList is the accept attribute of a file input of HTML for a dialog's
// filters: all the types together, since the browser shows no list to choose
// from; empty for every file.
func AcceptList(filters []FileFilter) string {
	var all []string
	for _, f := range filters {
		exts := FilterExtensions(f.Patterns)
		if exts == nil {
			return ""
		}
		all = append(all, exts...)
	}
	return strings.Join(all, ",")
}
