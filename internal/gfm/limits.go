package gfm

import (
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// What a document may ask for. It may come from anyone, and the server of a web
// app renders it for each visitor: the work and the result are in proportion to
// its length, and never as deep, since a stack that is too deep ends a Go
// program for good. The links and the emphasis, which have the most ways to ask
// for more, are in link.go and definition.go.

// maxBlocks is how many quotes and lists there are in each other; a list counts
// twice, as its item. (cmark-gfm: 100 lists. Those of a kit.Markdown are 14 px
// each: 25 leave no place for the text in most windows, and the layout of more is
// slow.)
const maxBlocks = 50

// blockParsers, inlineParsers and paragraphTransformers are goldmark's own for
// CommonMark, with those of this package in the place of five.
func blockParsers() []util.PrioritizedValue {
	ps := parser.DefaultBlockParsers()
	for i := range ps {
		switch p := ps[i].Value; p {
		case parser.NewBlockquoteParser():
			ps[i].Value = nested{p.(parser.BlockParser)}
		case parser.NewListParser():
			ps[i].Value = listParser{nested{p.(parser.BlockParser)}}
		}
	}
	return ps
}

func inlineParsers() []util.PrioritizedValue {
	ps := parser.DefaultInlineParsers()
	for i := range ps {
		switch ps[i].Value {
		case parser.NewLinkParser():
			ps[i].Value = linkParser{}
		case parser.NewEmphasisParser():
			ps[i].Value = emphasisParser{}
		}
	}
	return ps
}

func paragraphTransformers() []util.PrioritizedValue {
	ps := parser.DefaultParagraphTransformers()
	for i := range ps {
		if ps[i].Value == parser.LinkReferenceParagraphTransformer {
			ps[i].Value = definitions{}
		}
	}
	return ps
}

// nested is a parser of blocks that have others inside, up to maxBlocks. What
// comes after is text.
type nested struct{ parser.BlockParser }

func (p nested) Open(parent gast.Node, reader text.Reader, pc parser.Context) (gast.Node, parser.State) {
	if _, list := parent.(*gast.List); !list { // where goldmark's parser of lists forgets its state
		n := 0
		for a := parent; a != nil; a = a.Parent() {
			n++
		}
		if n > maxBlocks {
			return nil, parser.NoChildren
		}
	}
	return p.BlockParser.Open(parent, reader, pc)
}

// listParser is goldmark's, with an end to blank lines. For each of them it
// remembers every list that is open until the last one closes: a hundred lists
// and a million blank lines took 5 GB.
type listParser struct{ nested }

// minBlanks is how many blank lines, times the lists they are in, any document
// may have.
const minBlanks = 100_000

var blanksKey = parser.NewContextKey()

func (p listParser) Continue(node gast.Node, reader text.Reader, pc parser.Context) parser.State {
	if line, _ := reader.PeekLine(); util.IsBlank(line) {
		n := pc.ComputeIfAbsent(blanksKey, func() any { return new(int) }).(*int)
		if *n++; *n > max(minBlanks, len(reader.Source())) {
			return parser.Close
		}
	}
	return p.nested.Continue(node, reader, pc)
}
