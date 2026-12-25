package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"strconv"
	"strings"
	"unicode"

	"github.com/kuronosu/tela/internal/gfx"
)

// Namespaces.
const (
	nsSVG   = "http://www.w3.org/2000/svg"
	nsXLink = "http://www.w3.org/1999/xlink"
	nsXML   = "http://www.w3.org/XML/1998/namespace"
)

// Limits that keep hostile documents bounded. Parse returns ErrTooComplex
// when a document exceeds them.
const (
	maxElements    = 100_000 // SVG elements in the source
	maxDepth       = 256     // element nesting in the source
	maxNodes       = 200_000 // render nodes after use expansion
	maxEntities    = 64      // entities declared in the internal DTD subset
	maxEntityValue = 128     // bytes of an entity's replacement text, expanded
	maxMarkupValue = 4096    // the same when it holds markup
	maxMarkupBytes = 1 << 20 // bytes the references to markup entities add to a document
	maxRefChain    = 32      // gradient href chains, nested use instances
	maxPoints      = 4 << 20 // path points over all shapes and clip paths
	maxStyleText   = 1 << 20 // bytes of <style> text
	maxTextData    = 1 << 20 // bytes of character data kept for text (text.go)
)

// ErrTooComplex is returned by Parse for documents beyond the limits on
// elements, nesting, entities or expanded use instances.
var ErrTooComplex = errors.New("svg: document too complex")

// attr is an attribute of an SVG element: its local name (xlink:href is
// stored as "xlink:href") and value.
type attr struct {
	name, value string
}

// element is an element of the source document in the SVG namespace (or
// in no namespace). Elements of other namespaces are dropped with their
// content. The tree is read-only after decoding, except for the cached
// declarations and style.
type element struct {
	tag      string
	attrs    []attr
	parent   *element
	index    int // among the parent's children
	children []*element

	// texts are the character data of the element (text.go): inside text
	// elements all of it, elsewhere what is not only white space (for
	// tref), each before the child at its index.
	texts []textData

	decl   *decls    // parsed presentation attributes and style, see props.go
	sheet  []cssDecl // declarations of the style sheet rules that match, in cascade order
	styled *style    // computed style at the element's own place in the tree
	size   int       // the work of the attributes that each conversion reads again
	path   *gfx.Path // parsed d or points (they do not depend on the context)
}

// attr returns the value of the attribute name and whether it is present.
func (e *element) attr(name string) (string, bool) {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			return e.attrs[i].value, true
		}
	}
	return "", false
}

// textData is character data of an element, before children[before].
type textData struct {
	before int
	s      string
}

// href returns the element's link: href, or xlink:href when href is absent
// (SVG 2: the unprefixed attribute wins).
func (e *element) href() (string, bool) {
	if v, ok := e.attr("href"); ok {
		return v, true
	}
	return e.attr("xlink:href")
}

// decode reads the XML document and returns its root element. Only the
// entities of the internal DTD subset (and XML's predefined ones) are
// expanded, within limits (expandEntities).
func decode(data []byte) (*element, error) {
	data, err := expandMarkupEntities(data)
	if err != nil {
		return nil, err
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	d.Entity = map[string]string{}
	var root *element
	var stack []*element
	skip := 0 // depth inside a dropped (foreign) element
	count := 0
	// The text of the <style> element being read, and of those read.
	var css strings.Builder
	var sheets []string
	cssLen := 0
	inText, textLen := 0, 0 // open text elements, kept character data
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			if err := declareEntities(d.Entity, t); err != nil {
				return nil, err
			}
		case xml.StartElement:
			if len(stack)+skip >= maxDepth {
				return nil, ErrTooComplex
			}
			if skip > 0 || !(t.Name.Space == nsSVG || t.Name.Space == "") {
				if root == nil {
					return nil, errors.New("svg: the root element is not an svg element")
				}
				skip++
				continue
			}
			if count++; count > maxElements {
				return nil, ErrTooComplex
			}
			e := &element{tag: t.Name.Local}
			for _, a := range t.Attr {
				switch a.Name.Space {
				case "":
					e.attrs = append(e.attrs, attr{a.Name.Local, a.Value})
				case nsXLink, "xlink":
					if a.Name.Local == "href" {
						e.attrs = append(e.attrs, attr{"xlink:href", a.Value})
					}
				case nsXML, "xml":
					if a.Name.Local == "space" || a.Name.Local == "lang" {
						e.attrs = append(e.attrs, attr{"xml:" + a.Name.Local, a.Value})
					}
				}
			}
			for _, a := range e.attrs {
				switch a.name {
				case "d", "points", "href", "xlink:href", "style", "class", "id": // read once
				default:
					e.size += byteWork * len(a.value)
				}
			}
			if e.tag == "text" {
				inText++
			}
			if root == nil {
				if e.tag != "svg" {
					return nil, fmt.Errorf("svg: the root element is <%s>, not <svg>", e.tag)
				}
				root = e
			} else if len(stack) > 0 {
				p := stack[len(stack)-1]
				e.parent, e.index = p, len(p.children)
				p.children = append(p.children, e)
			}
			stack = append(stack, e)
		case xml.CharData:
			if skip == 0 && len(stack) > 0 && stack[len(stack)-1].tag == "style" && isCSS(stack[len(stack)-1]) {
				if cssLen += len(t); cssLen > maxStyleText {
					return nil, ErrTooComplex
				}
				css.Write(t)
			} else if skip == 0 && len(stack) > 0 && (inText > 0 || !onlySpace(t)) {
				if textLen += len(t); textLen > maxTextData {
					return nil, ErrTooComplex
				}
				e := stack[len(stack)-1]
				if n := len(e.texts); n > 0 && e.texts[n-1].before == len(e.children) {
					e.texts[n-1].s += string(t)
				} else {
					e.texts = append(e.texts, textData{len(e.children), string(t)})
				}
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) > 0 {
				if stack[len(stack)-1].tag == "style" && css.Len() > 0 {
					// Each element is a sheet of its own: an unclosed block
					// ends with it.
					sheets = append(sheets, css.String())
					css.Reset()
				}
				if stack[len(stack)-1].tag == "text" {
					inText--
				}
				stack = stack[:len(stack)-1]
			}
		}
	}
	if root == nil {
		return nil, errors.New("svg: no svg element")
	}
	if len(sheets) > 0 {
		var rules []cssRule
		for _, sh := range sheets {
			rules = parseSheet(sh, rules)
		}
		if len(rules) > 0 {
			if err := applySheet(indexRules(rules), root); err != nil {
				return nil, err
			}
		}
	}
	return root, nil
}

// onlySpace reports whether b is XML white space only.
func onlySpace(b []byte) bool {
	for _, c := range b {
		if !isSpace(c) {
			return false
		}
	}
	return true
}

// isCSS reports whether a <style> element holds CSS: no type, or
// text/css.
func isCSS(e *element) bool {
	t, ok := e.attr("type")
	t = strings.TrimSpace(t)
	return !ok || t == "" || strings.EqualFold(t, "text/css")
}

// declareEntities adds the general entities of an internal DTD subset
// (<!DOCTYPE svg [ <!ENTITY name "value"> ]>, as Adobe Illustrator writes
// them) whose text has no markup to m; expandMarkupEntities has expanded the
// others by then. Parameter entities and external entities are ignored.
func declareEntities(m map[string]string, dir xml.Directive) error {
	es, err := expandEntities(string(dir))
	if err != nil {
		return err
	}
	for name, e := range es {
		if e.state == entityText {
			m[name] = decodeRefs(e.text)
		}
	}
	return nil
}

// entity is a general entity: its replacement text, with the references to
// other entities replaced once it is expanded.
type entity struct {
	text  string
	state entityState
}

type entityState uint8

const (
	entityRaw    entityState = iota
	entityOpen               // being expanded: a reference to it is a cycle
	entityBad                // refers to itself: as if it were not declared
	entityText               // expanded, without markup
	entityMarkup             // expanded, with markup
)

// expandEntities returns the general entities that an internal DTD subset
// declares, expanded. Each one is expanded once and to at most
// maxEntityValue bytes (maxMarkupValue with markup), so that entities made
// of entities cannot blow up (the "billion laughs").
func expandEntities(subset string) (map[string]*entity, error) {
	es := map[string]*entity{}
	for name, value := range entityDecls(subset) {
		if _, ok := es[name]; ok {
			continue // the first declaration is binding
		}
		if len(es) >= maxEntities || len(value) > maxMarkupValue {
			return nil, ErrTooComplex
		}
		// Character references are replaced in the declaration, the others
		// where the entity is used (XML 1.0, section 4.4).
		es[name] = &entity{text: replaceRefs(value, charRef)}
	}
	for _, e := range es {
		if err := e.expand(es); err != nil {
			return nil, err
		}
	}
	return es, nil
}

func (e *entity) expand(es map[string]*entity) error {
	if e.state != entityRaw {
		return nil
	}
	e.state = entityOpen
	size, bad := 0, false
	var err error
	out := replaceRefs(e.text, func(name string) (string, bool) {
		o := es[name]
		if o == nil || err != nil || bad {
			return "", false
		}
		if err = o.expand(es); err != nil {
			return "", false
		}
		if o.state == entityOpen || o.state == entityBad {
			bad = true
			return "", false
		}
		if size += len(o.text); size > maxMarkupValue {
			err = ErrTooComplex
			return "", false
		}
		return o.text, true
	})
	switch {
	case err != nil:
		return err
	case bad:
		e.state = entityBad
		return nil
	case strings.IndexByte(out, '<') >= 0:
		e.state = entityMarkup
	case len(out) > maxEntityValue:
		return ErrTooComplex
	default:
		e.state = entityText
	}
	if len(out) > maxMarkupValue {
		return ErrTooComplex
	}
	e.text = out
	return nil
}

// replaceRefs replaces the references &name; of s for which ref has a text.
func replaceRefs(s string, ref func(name string) (string, bool)) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			break
		}
		b.WriteString(s[:i])
		s = s[i:]
		if j := strings.IndexByte(s, ';'); j > 0 {
			if t, ok := ref(s[1:j]); ok {
				b.WriteString(t)
				s = s[j+1:]
				continue
			}
		}
		b.WriteByte('&')
		s = s[1:]
	}
	if b.Len() == 0 {
		return s
	}
	b.WriteString(s)
	return b.String()
}

// charRef returns the character of a character reference: #65 or #x41.
func charRef(name string) (string, bool) {
	digits, ok := strings.CutPrefix(name, "#")
	if !ok {
		return "", false
	}
	base := 10
	if hex, ok := strings.CutPrefix(digits, "x"); ok {
		digits, base = hex, 16
	}
	n, err := strconv.ParseUint(digits, base, 32)
	if err != nil || n == 0 || n > unicode.MaxRune || n >= 0xd800 && n < 0xe000 {
		return "", false
	}
	return string(rune(n)), true
}

// decodeRefs decodes the character references and XML's predefined entities
// of the text of an entity, which encoding/xml inserts as it is.
func decodeRefs(s string) string {
	return replaceRefs(s, func(name string) (string, bool) {
		switch name {
		case "lt":
			return "<", true
		case "gt":
			return ">", true
		case "amp":
			return "&", true
		case "quot":
			return `"`, true
		case "apos":
			return "'", true
		}
		return charRef(name)
	})
}

// entityDecls yields the names and values of the internal general entities
// that an internal DTD subset declares, up to a malformed declaration.
func entityDecls(s string) iter.Seq2[string, string] {
	return func(yield func(name, value string) bool) {
		for {
			i := strings.Index(s, "<!ENTITY")
			if i < 0 {
				return
			}
			s = strings.TrimLeft(s[i+len("<!ENTITY"):], " \t\r\n")
			if strings.HasPrefix(s, "%") { // parameter entity
				continue
			}
			j := strings.IndexAny(s, " \t\r\n")
			if j <= 0 {
				return
			}
			name := s[:j]
			s = strings.TrimLeft(s[j:], " \t\r\n")
			if s == "" || (s[0] != '"' && s[0] != '\'') {
				continue // SYSTEM or PUBLIC: external, ignored
			}
			k := strings.IndexByte(s[1:], s[0])
			if k < 0 {
				return
			}
			value := s[1 : 1+k]
			s = s[2+k:]
			if !yield(name, value) {
				return
			}
		}
	}
}

// subsetEnd returns the index of the bracket that closes the internal DTD
// subset that starts at data[i], and the index after the DOCTYPE's >,
// which white space may precede; -1 when it is not closed. Brackets in
// quoted values and comments do not close it.
func subsetEnd(data []byte, i int) (bracket, end int) {
	for i < len(data) {
		switch ch := data[i]; {
		case ch == '"' || ch == '\'':
			j := bytes.IndexByte(data[i+1:], ch)
			if j < 0 {
				return -1, -1
			}
			i += 1 + j
		case bytes.HasPrefix(data[i:], []byte("<!--")):
			j := bytes.Index(data[i+4:], []byte("-->"))
			if j < 0 {
				return -1, -1
			}
			i += 4 + j + 2
		case ch == ']':
			j := i + 1
			for j < len(data) && strings.IndexByte(" \t\r\n", data[j]) >= 0 {
				j++
			}
			if j < len(data) && data[j] == '>' {
				return i, j + 1
			}
		}
		i++
	}
	return -1, -1
}

// expandMarkupEntities replaces the references to the general entities of
// the internal DTD subset whose replacement text holds markup (elements,
// as in <!ENTITY Rect "<rect .../>">) with that text, in the document
// after the DOCTYPE: encoding/xml expands entities only as character
// data. The bytes it adds are bounded by maxMarkupBytes.
func expandMarkupEntities(data []byte) ([]byte, error) {
	i := bytes.Index(data, []byte("<!DOCTYPE"))
	if i < 0 {
		return data, nil
	}
	open := bytes.IndexByte(data[i:], '[')
	gt := bytes.IndexByte(data[i:], '>')
	if open < 0 || (gt >= 0 && gt < open) {
		return data, nil // no internal subset
	}
	bracket, end := subsetEnd(data, i+open+1)
	if end < 0 {
		return data, nil
	}
	es, err := expandEntities(string(data[i+open+1 : bracket]))
	if err != nil {
		return nil, err
	}
	markup := false
	for _, e := range es {
		markup = markup || e.state == entityMarkup
	}
	if !markup {
		return data, nil
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[:end]...)
	added := 0
	for rest := data[end:]; ; {
		k := bytes.IndexByte(rest, '&')
		if k < 0 {
			out = append(out, rest...)
			break
		}
		out = append(out, rest[:k]...)
		rest = rest[k:]
		semi := bytes.IndexByte(rest[:min(len(rest), 256)], ';') // names are short
		var e *entity
		if semi > 1 {
			e = es[string(rest[1:semi])]
		}
		if e == nil || e.state != entityMarkup {
			out = append(out, '&')
			rest = rest[1:]
			continue
		}
		if added += len(e.text); added > maxMarkupBytes {
			return nil, ErrTooComplex
		}
		out = append(out, e.text...)
		rest = rest[semi+1:]
	}
	return out, nil
}
