package webdist

import (
	"cmp"
	"encoding/binary"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// ProgramSizes is what a program is made of.
type ProgramSizes struct {
	// Code and Data are the bytes of those sections of the file.
	Code, Data int64
	// Packages are the Go packages by the size of their code, the largest
	// first; "" holds the functions of none (the compiler's own).
	Packages []PackageSize
}

// PackageSize is the code of one package.
type PackageSize struct {
	Path string
	Code int64
}

var errWasm = errors.New("webdist: not a WebAssembly program with function names")

// Sizes reads the sizes of a program linked with its function names (without
// -s); packages are the import paths of the packages it may hold. Data has no
// names in a WebAssembly file, so it is one number.
func Sizes(wasm []byte, packages []string) (ProgramSizes, error) {
	var s ProgramSizes
	if len(wasm) < 8 || string(wasm[:4]) != "\x00asm" {
		return s, errWasm
	}
	var bodies []int64 // the size of each defined function
	names := map[int]string{}
	imported := 0
	for r := (reader{b: wasm[8:]}); len(r.b) > 0; {
		id := r.byte()
		sec := reader{b: r.take(r.uint())}
		if r.bad {
			return s, errWasm
		}
		switch id {
		case 0: // custom
			if string(sec.take(sec.uint())) == "name" {
				sec.functionNames(names)
			}
		case 2: // import: Go imports functions only
			imported = int(sec.uint())
		case 10:
			s.Code = int64(len(sec.b))
			for n := sec.uint(); n > 0 && !sec.bad; n-- {
				size := sec.uint()
				sec.take(size)
				bodies = append(bodies, int64(size))
			}
		case 11:
			s.Data = int64(len(sec.b))
		}
		if sec.bad {
			return s, errWasm
		}
	}
	if len(names) == 0 {
		return s, errWasm
	}
	paths := map[string]string{"main": "main"}
	for _, p := range packages {
		paths[symbolPrefix(p)] = p
	}
	sums := map[string]int64{}
	for i, n := range bodies {
		sums[packageOf(names[imported+i], paths)] += n
	}
	for p, n := range sums {
		s.Packages = append(s.Packages, PackageSize{p, n})
	}
	slices.SortFunc(s.Packages, func(a, b PackageSize) int {
		return cmp.Or(cmp.Compare(b.Code, a.Code), strings.Compare(a.Path, b.Path))
	})
	return s, nil
}

var notWord = regexp.MustCompile(`[^\w.]`)

// symbolPrefix is how the names of the functions of a package start in the
// name section: the linker escapes the dots of the last element of the
// path, and writes '_' for anything but letters, digits, '.' and '_'.
func symbolPrefix(path string) string {
	i := strings.LastIndexByte(path, '/') + 1
	return notWord.ReplaceAllString(path[:i]+strings.ReplaceAll(path[i:], ".", "%2e"), "_")
}

// packageOf returns the package of the function name: the longest prefix
// before a '.' that is one of paths.
func packageOf(name string, paths map[string]string) string {
	for i := len(name); i > 0; i = strings.LastIndexByte(name[:i], '.') {
		if p, ok := paths[name[:i]]; ok {
			return p
		}
	}
	return ""
}

// reader reads the encoding of a WebAssembly file; bad says it ended early.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) byte() byte {
	b := r.take(1)
	if r.bad {
		return 0
	}
	return b[0]
}

func (r *reader) uint() uint64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.b, r.bad = nil, true
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) take(n uint64) []byte {
	if n > uint64(len(r.b)) {
		r.b, r.bad = nil, true
		return nil
	}
	b := r.b[:n]
	r.b = r.b[n:]
	return b
}

// functionNames reads the function names of a name section into names.
func (r *reader) functionNames(names map[int]string) {
	for len(r.b) > 0 {
		id := r.byte()
		sub := reader{b: r.take(r.uint())}
		if id != 1 {
			continue
		}
		for n := sub.uint(); n > 0 && !sub.bad; n-- {
			i := sub.uint()
			names[int(i)] = string(sub.take(sub.uint()))
		}
		r.bad = r.bad || sub.bad
	}
}
