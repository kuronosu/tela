// Package gfm is the parser of kit.Markdown's documents: goldmark's CommonMark
// with the GitHub Flavored Markdown extensions (tables, strikethrough, task
// lists, links that are plain text). The extensions are ported from
// goldmark's package extension, without its HTML renderers and options, for
// one reason: that package imports package goldmark, which makes a parser and
// a renderer of HTML when the program starts, so every app that imports kit
// linked them, about 50 KB of a web app's download, with no Markdown in it
// (ADR-353).
package gfm

import (
	"regexp"
	"sync"

	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/util"
)

// Parser returns the parser, made at the first call. It keeps no state
// between documents.
func Parser() parser.Parser {
	once.Do(func() {
		shared = parser.NewParser(
			parser.WithBlockParsers(parser.DefaultBlockParsers()...),
			parser.WithInlineParsers(parser.DefaultInlineParsers()...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
			// The priorities are those of goldmark's extensions.
			parser.WithInlineParsers(
				util.Prioritized(NewLinkifyParser(), 999),
				util.Prioritized(NewStrikethroughParser(), 500),
				util.Prioritized(NewTaskCheckBoxParser(), 0),
			),
			parser.WithParagraphTransformers(util.Prioritized(NewTableParagraphTransformer(), 200)),
			parser.WithASTTransformers(util.Prioritized(defaultTableASTTransformer, 0)),
		)
	})
	return shared
}

var (
	once   sync.Once
	shared parser.Parser
)

// lazy is a regular expression compiled at its first use: compiling is work
// at the start of a program that has no Markdown.
type lazy struct {
	once sync.Once
	re   *regexp.Regexp
}

func (l *lazy) get(expr string) *regexp.Regexp {
	l.once.Do(func() { l.re = regexp.MustCompile(expr) })
	return l.re
}

var linkRe, wwwRe, taskRe, alignLeftRe, alignRightRe, alignCenterRe, alignNoneRe lazy
