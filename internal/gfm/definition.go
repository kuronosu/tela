// Ported from goldmark v1.8.7 (parser/link_ref.go), Copyright (c) 2019 Yusuke
// Inuzuka, licensed under the MIT License. See THIRD_PARTY.md.
//
// Diverges: the lines of the definitions are taken out of their paragraph at
// once. goldmark moves all that follow after each one, a minute for a megabyte
// of definitions.

package gfm

import (
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// definitions takes the definitions of links, "[label]: destination "title"",
// from the start of a paragraph.
type definitions struct{}

func (definitions) Transform(node *gast.Paragraph, reader text.Reader, pc parser.Context) {
	lines := node.Lines()
	block := text.NewBlockReader(reader.Source(), lines)
	rest, done := text.NewSegments(), 0
	for {
		ref, start, end := definition(block, pc)
		if ref == nil {
			break
		}
		if start == 0 {
			ref.SetBlankPreviousLines(node.HasBlankPreviousLines())
		}
		node.Parent().InsertBefore(node.Parent(), node, ref)
		for i := start + 1; i < end; i++ {
			ref.Lines().Append(lines.At(i))
		}
		last := ref.Lines().Len() - 1
		seg := ref.Lines().At(last)
		ref.Lines().Set(last, seg.TrimRightSpace(reader.Source()))
		// Between two there may be a line, that of a title without an end.
		rest.AppendAll(lines.Sliced(done, start))
		done = max(end, start+1)
	}
	if done == 0 {
		return
	}
	if rest.AppendAll(lines.Sliced(min(done, lines.Len()), lines.Len())); rest.Len() == 0 {
		node.Parent().RemoveChild(node.Parent(), node)
		return
	}
	node.SetLines(rest)
}

// definition reads the definition at the start of the block, which is from the
// line start to the line end; nil for none.
func definition(block text.Reader, pc parser.Context) (ref *gast.LinkReferenceDefinition, start, end int) {
	block.SkipSpaces()
	line, _ := block.PeekLine()
	if line == nil {
		return nil, 0, 0
	}
	start, startPos := block.Position()
	width, pos := util.IndentWidth(line, 0)
	if width > 3 {
		return nil, 0, 0
	}
	if width != 0 {
		pos++
	}
	if line[pos] != '[' {
		return nil, 0, 0
	}
	block.Advance(pos + 1)
	segments, ok := block.FindClosure('[', ']', closure)
	if !ok {
		return nil, 0, 0
	}
	label := joined(segments, block.Source())
	if util.IsBlank(label) || block.Peek() != ':' {
		return nil, 0, 0
	}
	block.Advance(1)
	block.SkipSpaces()
	dest, ok := destination(block)
	if !ok {
		return nil, 0, 0
	}
	line, _ = block.PeekLine()
	alone := line == nil || util.IsBlank(line) // nothing after it in its line
	end, _ = block.Position()
	define := func(title []byte) {
		ref = gast.NewLinkReferenceDefinition(label, dest, title)
		ref.Lines().Append(startPos)
		pc.AddReference(parser.NewReference(label, dest, title))
	}

	_, spaces, _ := block.SkipSpaces()
	if c := block.Peek(); c != '"' && c != '\'' && c != '(' {
		if !alone {
			return nil, 0, 0
		}
		define(nil)
		return ref, start, end + 1
	}
	if spaces == 0 {
		return nil, 0, 0
	}
	words, ok := title(block)
	if !ok {
		if !alone {
			return nil, 0, 0
		}
		define(nil)
		block.AdvanceLine()
		return ref, start, end + 1
	}
	if line, _ = block.PeekLine(); line != nil && !util.IsBlank(line) {
		if !alone {
			return nil, 0, 0
		}
		define(words)
		return ref, start, end
	}
	end, _ = block.Position()
	define(words)
	return ref, start, end + 1
}
