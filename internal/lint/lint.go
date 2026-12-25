// Package lint is the engine of `tela lint` (ADR-173): it checks Go source
// statically for the mistakes that dev mode reports at run time, so that
// they fail in CI with dev mode off.
//
// The rules of values call the runtime's own check: the class parser and its
// suggestions (internal/style), the role list (internal/semantics) and the
// token checks of the props (internal/core), so the messages are the ones
// dev mode prints and there is one source of truth for what is valid.
// Packages are type-checked with the standard library (go/parser and
// go/types), found with `go list`; no dependency outside it is needed.
//
// A value is checked when it is a constant: a string literal, a const, a
// concatenation of constants. Anything computed is skipped, never guessed.
// A package that fails to type-check is reported and skipped.
//
// The rules (the names `//tela:ignore` takes):
//
//	class  a constant class string with an unknown, unsupported or invalid class
//	role   h.Role with an unknown ARIA role
//	aria   an Aria prop with a value outside its fixed set of tokens
//	prop   h.Dir, h.Type and tela.Ease with a value they do not take
//	key    duplicate keys among siblings; a Map without keys
//	hooks  React's rules of hooks, as dev mode applies them
//	fragment   a Fragment of a single child, redundant since ADR-205 (has a fix)
//	prop-node  a Prop where a tela.Node is expected (compiles, panics at run time)
//	stale-set  a second Setter.Set computed from the state of the same build (has a fix)
//	if-eager   an argument of h.If or h.IfElse that panics when its condition is false
//	migrate    an API spelling that a release removed or renamed (has a fix, ADR-305)
//
// This package is used only by cmd/tela and by the test that checks
// docs/llms.txt and docs/llms/ (internal/gen/llmsdoc, ADR-177, ADR-313).
package lint

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/kuronosu/tela/internal/style"
)

// The rules.
const (
	RuleClass = "class"
	RuleRole  = "role"
	RuleAria  = "aria"
	RuleProp  = "prop"
	RuleKey   = "key"
	RuleHooks = "hooks"
	// RuleFragment is a redundant single-argument h.Fragment (ADR-205); it
	// has a fix.
	RuleFragment = "fragment"
	// RulePropNode is a Prop where a tela.Node is expected (ADR-205).
	RulePropNode = "prop-node"
	// RuleStaleSet is a Setter.Set computed from the state variable after
	// another Set or Update of the same run; it has a fix when the argument
	// can be moved into an Update.
	RuleStaleSet = "stale-set"
	// RuleIfEager is an argument of h.If or h.IfElse that dereferences or
	// indexes what the condition checks: Go evaluates it anyway.
	RuleIfEager = "if-eager"
	// RuleMigrate is a use of an API a release removed or renamed; it has
	// a fix (ADR-305).
	RuleMigrate = "migrate"
)

// Rules lists the rule names.
var Rules = []string{RuleClass, RuleRole, RuleAria, RuleProp, RuleKey, RuleHooks, RuleFragment, RulePropNode, RuleStaleSet, RuleIfEager, RuleMigrate}

// Severities of a Diagnostic.
const (
	// SeverityError is a mistake dev mode reports as an error or a panic,
	// or a bug that no message tells at run time (stale-set).
	SeverityError = "error"
	// SeverityWarning is a likely mistake that dev mode only warns about.
	SeverityWarning = "warning"
)

// Diagnostic is one finding.
type Diagnostic struct {
	// File is the path of the file, relative to the working directory when
	// it is inside it.
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Rule string `json:"rule"`
	// Severity is "error", or "warning" for what dev mode only warns about.
	Severity string `json:"severity,omitempty"`
	Message  string `json:"message"`
	// Suggestion is the replacement the message proposes, when it does.
	Suggestion string `json:"suggestion,omitempty"`
	// Fixable is true when -fix can apply a fix for the finding.
	Fixable bool `json:"fixable,omitempty"`
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s", d.File, d.Line, d.Col, d.Rule, d.Message)
}

// Options say what to lint.
type Options struct {
	// Dir is the directory the patterns are relative to; empty is the
	// working directory.
	Dir string
	// Patterns are package patterns as `go list` takes them; empty is
	// "./...".
	Patterns []string
	// Context are package patterns, like Patterns, of packages that are
	// read but not linted: the class aliases and theme colors they declare
	// are known to the packages that are. Only the packages that mention
	// ClassAliases or SchemeColor, and what they import in the module, are
	// type-checked, so the context can be a whole module (tela lsp lints
	// one package, and an app's aliases are usually declared in another).
	Context []string
	// Migrations are the rewrites of the migrate rule; nil is the table
	// Migrations. Tests give their own.
	Migrations []Migration
	// Tests also lints the _test.go files.
	Tests bool
	// Fix applies the fixes of the findings that have one (Fixable),
	// writing the files; the findings that were fixed move from
	// Result.Diagnostics to Result.Fixed.
	Fix bool
	// Overlay replaces the content of files, by absolute path, for what
	// the run reads: the source of a file is the overlay's, not the
	// disk's, and a file that is not on disk may be given. This is how an
	// editor lints a buffer it has not saved (tela lsp). The go command
	// sees the overlay too, so an import added in a buffer is listed.
	Overlay map[string][]byte
	// AbsPaths makes Diagnostic.File an absolute path instead of one
	// relative to the working directory.
	AbsPaths bool
	// Cache keeps the packages a run checks from source but does not lint
	// for the runs after it (tela lsp's context); nil checks everything
	// again. See Cache.
	Cache *Cache
	// Lenient lints a package that does not type-check, with what was
	// resolved of it, instead of skipping it: a buffer being typed is
	// rarely well-formed. The type errors are still in Result.LoadErrors.
	Lenient bool
}

// Result is the outcome of a Run.
type Result struct {
	// Diagnostics are the findings, sorted by position.
	Diagnostics []Diagnostic
	// LoadErrors are the packages that could not be loaded or
	// type-checked, one message each; they were skipped.
	LoadErrors []string
	// Packages is the number of packages linted.
	Packages int
	// Reused is the number of packages that Options.Cache had checked
	// already, of those the run read from source.
	Reused int
	// Fixed are the findings that Options.Fix fixed, and FixedFiles the
	// number of files it wrote.
	Fixed      []Diagnostic
	FixedFiles int
	// FixError is the first problem applying the fixes (a file left as it
	// was); the findings of that file stay in Diagnostics.
	FixError error
	// Parser is the class parser of the run: the default theme plus the
	// aliases and theme colors found in the linted packages. Editors
	// complete and describe classes with it.
	Parser *style.Parser
	// ClassStrings are the string literals the class rule checked, which
	// is what tells an editor which strings are classes.
	ClassStrings []ClassString
}

// ClassString is a string literal that reaches the class parser.
type ClassString struct {
	// File is the path of the file, as in Diagnostic.
	File string
	// Start and End are the byte offsets of the literal in the file,
	// quotes included.
	Start, End int
}

// Run lints the packages the options name. It returns an error when no
// package can be listed (a bad pattern, no go command); problems in single
// packages are in Result.LoadErrors.
func Run(opts Options) (res *Result, err error) {
	defer func() {
		if v := recover(); v != nil {
			res, err = nil, fmt.Errorf("internal error: %v (please report it)", v)
		}
	}()
	dir := opts.Dir
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		dir = wd
	}
	patterns := opts.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	r := &run{opts: opts, dir: dir}
	res, err = r.run(patterns)
	if err != nil || !opts.Fix {
		return res, err
	}
	// A migration makes a package that did not type-check compile, and the
	// other rules, their fixes among them, can then look at it: go on
	// until a pass fixes nothing.
	for range 3 {
		if !fixedRule(res.Fixed, RuleMigrate) {
			break
		}
		next, err := (&run{opts: opts, dir: dir}).run(patterns)
		if err != nil {
			return res, err
		}
		fixedBefore := res.Fixed
		next.Fixed = append(append([]Diagnostic(nil), fixedBefore...), next.Fixed...)
		next.FixedFiles += res.FixedFiles
		if next.FixError == nil {
			next.FixError = res.FixError
		}
		again := fixedRule(next.Fixed[len(fixedBefore):], RuleMigrate)
		res = next
		if !again {
			break
		}
	}
	return res, nil
}

// fixedRule reports whether a finding of the rule is among the fixed ones.
func fixedRule(fixed []Diagnostic, rule string) bool {
	for _, d := range fixed {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

// WriteText prints the diagnostics one per line, as go vet does.
func WriteText(w io.Writer, diags []Diagnostic) {
	for _, d := range diags {
		fmt.Fprintln(w, d.String())
	}
}

// WriteJSON prints the diagnostics as a JSON array (an empty one is []).
func WriteJSON(w io.Writer, diags []Diagnostic) error {
	if diags == nil {
		diags = []Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(diags)
}

func sortDiagnostics(ds []Diagnostic) {
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Message < b.Message
	})
}

// suggestionOf returns the replacement a dev-mode message proposes
// ("...; did you mean \"x\"?"), or "".
func suggestionOf(msg string) string {
	const marker = `did you mean "`
	i := strings.Index(msg, marker)
	if i < 0 {
		return ""
	}
	rest := msg[i+len(marker):]
	if j := strings.Index(rest, `"?`); j >= 0 {
		return rest[:j]
	}
	return ""
}
