package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// applyPatch applies a unified diff, with its paths under a/ and b/, to the
// files under dir, as patch -p1 does, so that no patch program is needed. A
// hunk fits only at the lines it names: the patches that tela applies are for
// one version of what they change.
func applyPatch(dir string, patch []byte) error {
	lines := strings.Split(strings.ReplaceAll(string(patch), "\r\n", "\n"), "\n")
	files := 0
	for i := 0; i < len(lines); {
		from, ok := strings.CutPrefix(lines[i], "--- ")
		if !ok {
			i++ // the text before the first file
			continue
		}
		if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ b/") {
			return fmt.Errorf("patch line %d: no +++ b/ line after ---", i+2)
		}
		name := strings.TrimPrefix(lines[i+1], "+++ b/")
		if !filepath.IsLocal(name) {
			return fmt.Errorf("patch: %q is outside the folder", name)
		}
		next, err := patchFile(filepath.Join(dir, name), from == "/dev/null", lines, i+2)
		if err != nil {
			return fmt.Errorf("patch: %s: %w", name, err)
		}
		i, files = next, files+1
	}
	if files == 0 {
		return errors.New("patch: no file in it")
	}
	return nil
}

var hunkHeader = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+[0-9]+(?:,([0-9]+))? @@`)

// patchFile applies the hunks that start at lines[i] to the file at path, and
// returns the line after them.
func patchFile(path string, create bool, lines []string, i int) (int, error) {
	var old []string // each with its newline
	data, err := os.ReadFile(path)
	switch {
	case create && err == nil:
		return 0, errors.New("the file to create exists")
	case create && errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return 0, err
	default:
		old = strings.SplitAfter(string(data), "\n")
		if old[len(old)-1] == "" {
			old = old[:len(old)-1]
		}
	}
	var out strings.Builder
	done := 0 // lines of old written or removed
	hunks := 0
	for ; i < len(lines) && strings.HasPrefix(lines[i], "@@"); hunks++ {
		m := hunkHeader.FindStringSubmatch(lines[i])
		if m == nil {
			return 0, fmt.Errorf("bad hunk header %q", lines[i])
		}
		header := lines[i]
		count := func(s string) int {
			if s == "" {
				return 1
			}
			n, _ := strconv.Atoi(s)
			return n
		}
		start, _ := strconv.Atoi(m[1])
		oldLeft, newLeft := count(m[2]), count(m[3])
		if oldLeft > 0 {
			start-- // of the first line; without old lines, of the one before
		}
		if start < done || start > len(old) {
			return 0, fmt.Errorf("hunk %q does not fit: the file has %d lines", header, len(old))
		}
		for _, l := range old[done:start] {
			out.WriteString(l)
		}
		done = start
		for i++; oldLeft > 0 || newLeft > 0; i++ {
			if i >= len(lines) {
				return 0, fmt.Errorf("hunk %q is cut short", header)
			}
			op, text := byte(' '), ""
			if lines[i] != "" { // an editor may strip the space of an empty line
				op, text = lines[i][0], lines[i][1:]
			}
			if op == ' ' || op == '-' {
				if done >= len(old) || strings.TrimSuffix(old[done], "\n") != text {
					return 0, fmt.Errorf("hunk %q does not fit at line %d", header, done+1)
				}
				done++
				oldLeft--
			}
			switch op {
			case ' ', '+':
				out.WriteString(text + "\n")
				newLeft--
			case '-':
			default:
				return 0, fmt.Errorf("hunk %q has the line %q", header, lines[i])
			}
			if oldLeft < 0 || newLeft < 0 {
				return 0, fmt.Errorf("hunk %q has more lines than its header says", header)
			}
		}
	}
	if hunks == 0 {
		return 0, errors.New("no hunk")
	}
	for _, l := range old[done:] {
		out.WriteString(l)
	}
	return i, os.WriteFile(path, []byte(out.String()), 0o644)
}
