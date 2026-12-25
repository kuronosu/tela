// Ported from goldmark v1.8.7 (extension/footnote.go), Copyright (c) 2019
// Yusuke Inuzuka, licensed under the MIT License. See THIRD_PARTY.md.
//
// Diverges, since a document may come from anyone: a definition inside another
// one is text (goldmark moves the outer definition into a list that is inside
// it); the definitions are found by their label in a map, not by reading all of
// them for each reference; they are sorted by their number at once, not by
// insertion; the links back are those of the references that the document still
// has, so a reference in a definition that nothing refers to makes none; and
// labels are the same as a link's are, without case (as cmark-gfm).

package gfm

import (
	"cmp"
	"slices"

	gast "github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// footnoteLabelLimit is the length of the longest label, that of a link's.
const footnoteLabelLimit = 999

var footnotesKey = parser.NewContextKey()

// footnotes are the definitions of a document: the list that holds them and
// each by its label (util.ToLinkReference).
type footnotes struct {
	list  *east.FootnoteList
	byRef map[string]*east.Footnote
}

// labelEnd returns where the bracket that ends the label at the start of line
// is, or -1: it is on that line, and a label has no bracket that is not escaped.
func labelEnd(line []byte) int {
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && i < len(line)-1 && util.IsPunct(line[i+1]):
			i++
		case c == '[':
			return -1
		case c == ']':
			return i
		}
	}
	return -1
}

// footnoteBlockParser parses the definitions, "[^label]: text", with the
// blocks that are indented under them.
type footnoteBlockParser struct{}

func (footnoteBlockParser) Trigger() []byte { return []byte{'['} }

func (footnoteBlockParser) Open(parent gast.Node, reader text.Reader, pc parser.Context) (gast.Node, parser.State) {
	line, segment := reader.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || line[pos] != '[' {
		return nil, parser.NoChildren
	}
	pos++
	if pos > len(line)-1 || line[pos] != '^' {
		return nil, parser.NoChildren
	}
	for a := parent; a != nil; a = a.Parent() {
		if _, ok := a.(*east.Footnote); ok {
			return nil, parser.NoChildren
		}
	}
	open := pos + 1
	closure := labelEnd(line[pos+1 : min(len(line), pos+1+footnoteLabelLimit)])
	closes := pos + 1 + closure
	next := closes + 1
	if closure < 0 || next >= len(line) || line[next] != ':' {
		return nil, parser.NoChildren
	}
	padding := segment.Padding
	label := reader.Value(text.NewSegment(segment.Start+open-padding, segment.Start+closes-padding))
	if util.IsBlank(label) {
		return nil, parser.NoChildren
	}
	item := east.NewFootnote(label)

	pos = next + 1 - padding
	if pos >= len(line) {
		reader.Advance(pos)
		return item, parser.NoChildren
	}
	reader.AdvanceAndSetPadding(pos, padding)
	return item, parser.HasChildren
}

func (footnoteBlockParser) Continue(node gast.Node, reader text.Reader, pc parser.Context) parser.State {
	line, _ := reader.PeekLine()
	if util.IsBlank(line) {
		return parser.Continue | parser.HasChildren
	}
	childpos, padding := util.IndentPosition(line, reader.LineOffset(), 4)
	if childpos < 0 {
		return parser.Close
	}
	reader.AdvanceAndSetPadding(childpos, padding)
	return parser.Continue | parser.HasChildren
}

func (footnoteBlockParser) Close(node gast.Node, reader text.Reader, pc parser.Context) {
	f, _ := pc.Get(footnotesKey).(*footnotes)
	if f == nil {
		f = &footnotes{list: east.NewFootnoteList(), byRef: map[string]*east.Footnote{}}
		pc.Set(footnotesKey, f)
		node.Parent().InsertBefore(node.Parent(), node, f.list)
	}
	node.Parent().RemoveChild(node.Parent(), node)
	f.list.AppendChild(f.list, node)
	d := node.(*east.Footnote)
	if k := util.ToLinkReference(d.Ref); f.byRef[k] == nil { // the first of a label counts
		f.byRef[k] = d
	}
}

func (footnoteBlockParser) CanInterruptParagraph() bool { return true }

func (footnoteBlockParser) CanAcceptIndentedLine() bool { return false }

// footnoteParser parses the references, "[^label]", of the definitions that
// the document has. A reference gets the number of its definition, which is
// the order of the first reference to each.
type footnoteParser struct{}

// A footnote may follow a "!", which is then text and not an image.
func (footnoteParser) Trigger() []byte { return []byte{'!', '['} }

func (footnoteParser) Parse(parent gast.Node, block text.Reader, pc parser.Context) gast.Node {
	f, _ := pc.Get(footnotesKey).(*footnotes)
	if f == nil {
		return nil
	}
	line, segment := block.PeekLine()
	pos := 1
	if len(line) > 0 && line[0] == '!' {
		pos++
	}
	if pos >= len(line) || line[pos] != '^' {
		return nil
	}
	pos++
	if pos >= len(line) {
		return nil
	}
	closure := labelEnd(line[pos:min(len(line), pos+footnoteLabelLimit)])
	if closure < 0 {
		return nil
	}
	closes := pos + closure
	value := block.Value(text.NewSegment(segment.Start+pos, segment.Start+closes))
	block.Advance(closes + 1)
	d := f.byRef[util.ToLinkReference(value)]
	if d == nil {
		return nil // the reader goes back
	}
	if d.Index < 0 {
		f.list.Count++
		d.Index = f.list.Count
	}
	if line[0] == '!' {
		parent.AppendChild(parent, gast.NewTextSegment(text.NewSegment(segment.Start, segment.Start+1)))
	}
	return east.NewFootnoteLink(d.Index)
}

// footnoteTransformer puts the definitions that are referred to at the end of
// the document, in the order of their numbers, each with a link back to every
// reference, after the text of its last paragraph.
type footnoteTransformer struct{}

func (footnoteTransformer) Transform(node *gast.Document, reader text.Reader, pc parser.Context) {
	f, _ := pc.Get(footnotesKey).(*footnotes)
	if f == nil {
		return
	}
	pc.Set(footnotesKey, nil)
	list := f.list
	var used []*east.Footnote
	for c := list.FirstChild(); c != nil; c = c.NextSibling() {
		if d := c.(*east.Footnote); d.Index >= 0 {
			used = append(used, d)
		}
	}
	slices.SortFunc(used, func(a, b *east.Footnote) int { return cmp.Compare(a.Index, b.Index) })
	list.RemoveChildren(list)
	list.Parent().RemoveChild(list.Parent(), list)
	if len(used) == 0 {
		return
	}
	for _, d := range used {
		list.AppendChild(list, d)
	}
	node.AppendChild(node, list)

	// The references of the document, as it is now: in its order, and those of
	// each footnote counted.
	var refs []*east.FootnoteLink
	Each(node, func(n gast.Node) {
		if l, ok := n.(*east.FootnoteLink); ok {
			refs = append(refs, l)
		}
	})
	count := map[int]int{}
	for _, l := range refs {
		l.RefIndex = count[l.Index]
		count[l.Index]++
	}
	for _, l := range refs {
		l.RefCount = count[l.Index]
	}
	for _, d := range used {
		var container gast.Node = d
		if last := d.LastChild(); last != nil && gast.IsParagraph(last) {
			container = last
		}
		for i := range count[d.Index] {
			back := east.NewFootnoteBacklink(d.Index)
			back.RefCount, back.RefIndex = count[d.Index], i
			container.AppendChild(container, back)
		}
	}
}
