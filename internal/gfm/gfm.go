// Package gfm is the parser of kit.Markdown's documents: goldmark's CommonMark
// with the GitHub Flavored Markdown extensions (tables, strikethrough, task
// lists, links that are plain text, footnotes). The extensions are ported from
// goldmark's package extension, without its HTML renderers and options, for
// one reason: that package imports package goldmark, which makes a parser and
// a renderer of HTML when the program starts, so every app that imports kit
// linked them, about 50 KB of a web app's download, with no Markdown in it
// (ADR-353). The parsers of links and emphasis are ported too, because a
// document may come from anyone: the work for one, and the tree, are in
// proportion to its length (limits.go).
package gfm

import (
	"regexp"
	"sync"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/util"
)

// Parser returns the parser, made at the first call. It keeps no state
// between documents.
func Parser() parser.Parser {
	once.Do(func() {
		shared = parser.NewParser(
			parser.WithBlockParsers(blockParsers()...),
			parser.WithInlineParsers(inlineParsers()...),
			parser.WithParagraphTransformers(paragraphTransformers()...),
			// The priorities are those of goldmark's extensions.
			parser.WithInlineParsers(
				util.Prioritized(NewLinkifyParser(), 999),
				util.Prioritized(NewStrikethroughParser(), 500),
				util.Prioritized(NewTaskCheckBoxParser(), 0),
			),
			parser.WithParagraphTransformers(util.Prioritized(NewTableParagraphTransformer(), 200)),
			parser.WithASTTransformers(util.Prioritized(defaultTableASTTransformer, 0)),
			parser.WithBlockParsers(util.Prioritized(footnoteBlockParser{}, 999)),
			parser.WithInlineParsers(util.Prioritized(footnoteParser{}, 101)),
			parser.WithASTTransformers(util.Prioritized(footnoteTransformer{}, 999)),
		)
	})
	return shared
}

var (
	once   sync.Once
	shared parser.Parser
)

// Each calls f with the nodes under root, in the order of the document. It is
// not a recursive function, for emphasis can be as deep as a document is long.
func Each(root ast.Node, f func(ast.Node)) {
	for n := root; ; {
		if c := n.FirstChild(); c != nil {
			n = c
		} else {
			for n != root && n.NextSibling() == nil {
				n = n.Parent()
			}
			if n == root {
				return
			}
			n = n.NextSibling()
		}
		f(n)
	}
}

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
