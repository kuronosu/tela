// Ported from goldmark v1.8.7 (parser/link.go, parser/emphasis.go and
// parser/delimiter.go), Copyright (c) 2019 Yusuke Inuzuka, licensed under the
// MIT License. See THIRD_PARTY.md.
//
// Diverges: goldmark looks again and again through what is open in a paragraph,
// so that 80 KB of "[a](b" took it 2 seconds and 1 MB some minutes. This one
// keeps, as cmark does, where a search has already failed, and so takes a time
// in proportion to the text, with the same result. Also as cmark, a destination
// has 32 parentheses in each other at most and no "<" between "<" and ">", and
// references do not make a document much longer than it is.

package gfm

import (
	"bytes"

	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// inlines is what is open in the block whose text is parsed: runs of "*", "_"
// and "~", and brackets.
type inlines struct {
	first, last *parser.Delimiter
	brackets    []*bracket
	// Of the brackets, those before inactive that are not of an image have a
	// link inside, so that they are none.
	inactive int
	// referred is how long the destinations and the titles of the document's
	// references are, each time that they are used.
	referred int
}

var inlinesKey = parser.NewContextKey()

func inlinesOf(pc parser.Context) *inlines {
	return pc.ComputeIfAbsent(inlinesKey, func() any { return &inlines{} }).(*inlines)
}

// bracket is a "[" or a "![" until its "]" comes.
type bracket struct {
	gast.BaseInline
	segment text.Segment
	image   bool
	before  *parser.Delimiter // the last one that was open
}

var kindBracket = gast.NewNodeKind("Bracket")

func (b *bracket) Kind() gast.NodeKind { return kindBracket }

func (b *bracket) Dump(source []byte, level int) { gast.DumpHelper(b, source, level, nil, nil) }

func (s *inlines) push(d *parser.Delimiter) {
	d.PreviousDelimiter = s.last
	if s.last == nil {
		s.first = d
	} else {
		s.last.NextDelimiter = d
	}
	s.last = d
}

// remove takes d out of the list, and what is left of it becomes text.
func (s *inlines) remove(d *parser.Delimiter) {
	if d.PreviousDelimiter == nil {
		s.first = d.NextDelimiter
	} else {
		d.PreviousDelimiter.NextDelimiter = d.NextDelimiter
	}
	if d.NextDelimiter == nil {
		s.last = d.PreviousDelimiter
	} else {
		d.NextDelimiter.PreviousDelimiter = d.PreviousDelimiter
	}
	d.PreviousDelimiter, d.NextDelimiter = nil, nil
	if d.Length != 0 {
		gast.MergeOrReplaceTextSegment(d.Parent(), d, d.Segment)
	} else {
		d.Parent().RemoveChild(d.Parent(), d)
	}
}

// class is what decides, in a closer, which openers it takes: the character,
// and the "multiple of 3" rule of CommonMark.
func class(d *parser.Delimiter) int {
	n := bytes.IndexByte([]byte("*_~"), d.Char)*6 + d.OriginalLength%3
	if d.CanOpen {
		n += 3
	}
	return n
}

// process makes the emphasis of the delimiters after bottom, nil for all, and
// leaves none of them.
func (s *inlines) process(bottom *parser.Delimiter) {
	closer := s.first
	if bottom != nil {
		closer = bottom.NextDelimiter
	}
	// From where in the source there may be an opener for a closer of each
	// class: one before found none.
	var from [18]int
	for closer != nil {
		if !closer.CanClose {
			closer = closer.NextDelimiter
			continue
		}
		consume := 0
		opener := closer.PreviousDelimiter
		for ; opener != bottom && opener != nil && opener.Segment.Start >= from[class(closer)]; opener = opener.PreviousDelimiter {
			if opener.CanOpen && opener.Processor.CanOpenCloser(opener, closer) {
				if consume = opener.CalcComsumption(closer); consume > 0 {
					break
				}
			}
		}
		if consume == 0 {
			from[class(closer)] = closer.Segment.Start
			next := closer.NextDelimiter
			if !closer.CanOpen {
				s.remove(closer)
			}
			closer = next
			continue
		}
		opener.ConsumeCharacters(consume)
		closer.ConsumeCharacters(consume)

		node := opener.Processor.OnMatch(consume)
		node.(interface{ SetPos(int) }).SetPos(opener.Segment.Start)
		parent := opener.Parent()
		for child := opener.NextSibling(); child != nil && child != closer; {
			next := child.NextSibling()
			node.AppendChild(node, child)
			child = next
		}
		parent.InsertAfter(parent, opener, node)
		for d := opener.NextDelimiter; d != nil && d != closer; {
			next := d.NextDelimiter
			s.remove(d)
			d = next
		}
		if opener.Length == 0 {
			s.remove(opener)
		}
		if closer.Length == 0 {
			next := closer.NextDelimiter
			s.remove(closer)
			closer = next
		}
	}
	for s.last != nil && s.last != bottom {
		s.remove(s.last)
	}
}

// emphasisProcessor is goldmark's.
type emphasisProcessor struct{}

func (emphasisProcessor) IsDelimiter(b byte) bool { return b == '*' || b == '_' }

func (emphasisProcessor) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

func (emphasisProcessor) OnMatch(consumes int) gast.Node { return gast.NewEmphasis(consumes) }

type emphasisParser struct{}

func (emphasisParser) Trigger() []byte { return []byte{'*', '_'} }

func (emphasisParser) Parse(_ gast.Node, block text.Reader, pc parser.Context) gast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 1, emphasisProcessor{})
	if node == nil {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	inlinesOf(pc).push(node)
	return node
}

// linkParser parses links and images, and ends the emphasis of a block.
type linkParser struct{}

func (linkParser) Trigger() []byte { return []byte{'!', '[', ']'} }

func (linkParser) Parse(parent gast.Node, block text.Reader, pc parser.Context) gast.Node {
	s := inlinesOf(pc)
	line, segment := block.PeekLine()
	if line[0] != ']' {
		n := 1
		if line[0] == '!' {
			if len(line) < 2 || line[1] != '[' {
				return nil
			}
			n = 2
		}
		b := &bracket{segment: segment.WithStop(segment.Start + n), image: n == 2, before: s.last}
		block.Advance(n)
		s.brackets = append(s.brackets, b)
		return b
	}

	at := len(s.brackets) - 1
	if at < 0 {
		return nil
	}
	b := s.brackets[at]
	s.brackets = s.brackets[:at]
	none := !b.image && at < s.inactive // a link in the text of a link is not allowed
	s.inactive = min(s.inactive, at)
	var link *gast.Link
	if !none {
		link = s.link(parent, b, block, segment.Start, pc)
	}
	if link == nil {
		gast.MergeOrReplaceTextSegment(parent, b, b.segment)
		return nil
	}
	s.process(b.before)
	for c := b.NextSibling(); c != nil; {
		next := c.NextSibling()
		link.AppendChild(link, c)
		c = next
	}
	parent.RemoveChild(parent, b)
	var n gast.Node = link
	if b.image {
		n = gast.NewImage(link)
	} else {
		s.inactive = at
	}
	n.(interface{ SetPos(int) }).SetPos(b.segment.Start)
	return n
}

// CloseBlock is after the text of each block.
func (linkParser) CloseBlock(_ gast.Node, _ text.Reader, pc parser.Context) {
	s, ok := pc.Get(inlinesKey).(*inlines)
	if !ok {
		return
	}
	s.process(nil)
	for _, b := range s.brackets {
		b.Parent().ReplaceChild(b.Parent(), b, gast.NewTextSegment(b.segment))
	}
	clear(s.brackets)
	s.brackets, s.inactive = s.brackets[:0], 0
}

// link reads what comes after the "]" at stop, which ends the text of b, and
// returns the link without its text, nil for none.
func (s *inlines) link(parent gast.Node, b *bracket, block text.Reader, stop int, pc parser.Context) *gast.Link {
	block.Advance(1)
	line, pos := block.Position()
	switch block.Peek() {
	case '(':
		if link := inlineLink(block); link != nil {
			return link
		}
	case '[':
		block.Advance(1)
		if segments, ok := block.FindClosure('[', ']', closure); ok {
			label, kind := joined(segments, block.Source()), gast.ReferenceLinkFull
			if util.IsBlank(label) {
				label, kind = labelText(parent.Lines(), line, block.Source(), b.segment.Stop, stop), gast.ReferenceLinkCollapsed
			}
			return s.reference(label, kind, block, pc)
		}
	}
	block.SetPosition(line, pos)
	return s.reference(labelText(parent.Lines(), line, block.Source(), b.segment.Stop, stop), gast.ReferenceLinkShortcut, block, pc)
}

// maxLabel is CommonMark's.
const maxLabel = 999

// labelText returns the text of a block between two places of the source, the
// second in its line at or in the one before; nil when it is too long for a
// label.
func labelText(lines *text.Segments, at int, source []byte, start, stop int) []byte {
	at = min(at, lines.Len()-1)
	for at > 0 && lines.At(at).Start > stop {
		at--
	}
	var parts [][]byte
	for n := 0; ; at-- {
		l := lines.At(at)
		part := source[max(start, l.Start):max(start, min(stop, l.Stop))]
		if n += len(part); n > maxLabel {
			return nil
		}
		parts = append(parts, part)
		if l.Start <= start || at == 0 {
			break
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	var out []byte
	for i := len(parts) - 1; i >= 0; i-- {
		out = append(out, parts[i]...)
	}
	return out
}

// minReferred is how much references may add to a short document, and a longer
// one may double: a definition with a long destination, used many times, would
// make megabytes of a comment.
const minReferred = 100_000

func (s *inlines) reference(label []byte, kind gast.ReferenceLinkType, block text.Reader, pc parser.Context) *gast.Link {
	if len(label) == 0 || len(label) > maxLabel {
		return nil
	}
	ref, ok := pc.Reference(util.ToLinkReference(label))
	if !ok {
		return nil
	}
	s.referred += len(ref.Destination()) + len(ref.Title())
	if s.referred > max(minReferred, len(block.Source())) {
		return nil
	}
	link := gast.NewLink()
	link.Destination, link.Title = ref.Destination(), ref.Title()
	link.Reference = gast.NewReferenceLink(kind, label)
	return link
}

var closure = text.FindClosureOptions{Newline: true, Advance: true}

// joined is the text of the segments of a FindClosure.
func joined(segments *text.Segments, source []byte) []byte {
	if segments.Len() == 1 {
		s := segments.At(0)
		return s.Value(source)
	}
	var out []byte
	for i := range segments.Len() {
		s := segments.At(i)
		out = append(out, s.Value(source)...)
	}
	return out
}

// inlineLink reads "(destination "title")".
func inlineLink(block text.Reader) *gast.Link {
	block.Advance(1)
	block.SkipSpaces()
	link := gast.NewLink()
	if block.Peek() != ')' {
		var ok bool
		if link.Destination, ok = destination(block); !ok {
			return nil
		}
		block.SkipSpaces()
		if block.Peek() != ')' {
			if link.Title, ok = title(block); !ok {
				return nil
			}
			block.SkipSpaces()
			if block.Peek() != ')' {
				return nil
			}
		}
	}
	block.Advance(1)
	return link
}

// maxParentheses is cmark's.
const maxParentheses = 32

func destination(block text.Reader) ([]byte, bool) {
	line, _ := block.PeekLine()
	escaped := func(i int) bool { return line[i] == '\\' && i < len(line)-1 && util.IsPunct(line[i+1]) }
	if block.Peek() == '<' {
		for i := 1; i < len(line); i++ {
			switch {
			case escaped(i):
				i++
			case line[i] == '<':
				return nil, false
			case line[i] == '>':
				block.Advance(i + 1)
				return line[1:i], true
			}
		}
		return nil, false
	}
	open, i := 0, 0
scan:
	for ; i < len(line); i++ {
		switch c := line[i]; {
		case escaped(i):
			i++
		case c == '(':
			if open++; open > maxParentheses {
				return nil, false
			}
		case c == ')':
			if open--; open < 0 {
				break scan
			}
		case util.IsSpace(c):
			break scan
		}
	}
	block.Advance(i)
	return line[:i], i > 0
}

func title(block text.Reader) ([]byte, bool) {
	opener := block.Peek()
	closer := opener
	switch opener {
	case '"', '\'':
	case '(':
		closer = ')'
	default:
		return nil, false
	}
	block.Advance(1)
	segments, ok := block.FindClosure(opener, closer, closure)
	if !ok {
		return nil, false
	}
	return joined(segments, block.Source()), true
}
