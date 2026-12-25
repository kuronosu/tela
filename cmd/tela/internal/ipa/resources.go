package ipa

import (
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/kuronosu/tela/internal/plist"
)

// rule says which files the signature of an app covers. The heaviest rule
// that matches a path decides.
type rule struct {
	pattern  string
	weight   int // 0 is the usual weight, 1, and is not written
	omit     bool
	optional bool // the file may be missing: a language that was removed
}

// The rules that codesign uses for an app without a Resources folder, as all
// of iOS are. The first ones are for the old list, `files`, of SHA-1 hashes.
var (
	rules1 = []rule{
		{pattern: `^.*`},
		{pattern: `^.*\.lproj/`, optional: true, weight: 1000},
		{pattern: `^Base\.lproj/`, weight: 1010},
		{pattern: `^.*\.lproj/locversion.plist$`, omit: true, weight: 1100},
		{pattern: `^version.plist$`},
	}
	rules2 = []rule{
		{pattern: `^.*`},
		{pattern: `.*\.dSYM($|/)`, weight: 11},
		{pattern: `^(.*/)?\.DS_Store$`, omit: true, weight: 2000},
		{pattern: `^.*\.lproj/`, optional: true, weight: 1000},
		{pattern: `^Base\.lproj/`, weight: 1010},
		{pattern: `^.*\.lproj/locversion.plist$`, omit: true, weight: 1100},
		{pattern: `^Info\.plist$`, omit: true, weight: 20},
		{pattern: `^PkgInfo$`, omit: true, weight: 20},
		{pattern: `^embedded\.provisionprofile$`, weight: 20},
		{pattern: `^version\.plist$`, weight: 20},
	}
)

// ruleDict is the rules as they go in CodeResources.
func ruleDict(rules []rule) plist.Dict {
	d := plist.Dict{}
	for _, r := range rules {
		if r.weight == 0 {
			d[r.pattern] = true
			continue
		}
		v := plist.Dict{"weight": float64(r.weight)}
		if r.omit {
			v["omit"] = true
		}
		if r.optional {
			v["optional"] = true
		}
		d[r.pattern] = v
	}
	return d
}

// matcher returns the function that finds the rule of a path.
func matcher(rules []rule) func(name string) rule {
	compiled := make([]*regexp.Regexp, len(rules))
	for i, r := range rules {
		compiled[i] = regexp.MustCompile(r.pattern)
	}
	return func(name string) rule {
		best := rule{omit: true, weight: -1}
		for i, r := range rules {
			if r.weight > best.weight && compiled[i].MatchString(name) {
				best = r
			}
		}
		return best
	}
}

// codeResources is the CodeResources of an app folder: the hashes of all its
// files but the executable, whose signature holds the hash of this list.
func codeResources(appDir, executable string) ([]byte, error) {
	files, files2 := plist.Dict{}, plist.Dict{}
	match, match2 := matcher(rules1), matcher(rules2)
	err := walk(appDir, func(name string, d fs.DirEntry) error {
		if d.IsDir() {
			if name == signatureDir {
				return fs.SkipDir
			}
			return nil
		}
		if name == executable {
			return nil
		}
		data, err := os.ReadFile(filepath.Join(appDir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		if isCode(data) {
			return fmt.Errorf("%s is a program or a library; only an app with a single executable can be signed", name)
		}
		if r := match(name); !r.omit {
			hash := sha1.Sum(data)
			files[name] = hash[:]
			if r.optional {
				files[name] = plist.Dict{"hash": hash[:], "optional": true}
			}
		}
		if r := match2(name); !r.omit {
			hash := sha256.Sum256(data)
			v := plist.Dict{"hash2": hash[:]}
			if r.optional {
				v["optional"] = true
			}
			files2[name] = v
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ipa: %w", err)
	}
	return plist.Marshal(plist.Dict{
		"files": files, "files2": files2,
		"rules": ruleDict(rules1), "rules2": ruleDict(rules2),
	})
}

// isCode reports whether data is a Mach-O, which needs its own signature.
func isCode(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	switch be.Uint32(data) {
	case 0xcffaedfe, 0xcefaedfe:
		return true
	case 0xcafebabe, 0xcafebabf:
		// So does a Java class start, with its version where a universal
		// Mach-O has the number of processors.
		return be.Uint32(data[4:]) < 32
	}
	return false
}
