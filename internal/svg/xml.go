package svg

import (
	"bytes"
	"slices"

	"encoding/xml"
	"errors"
	"fmt"
	"github.com/kuronosu/tela/internal/gfx"
	"io"
	"strings"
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
	maxEntityValue = 128     // bytes of an entity's replacement text
	maxMarkupValue = 4096    // bytes of an entity's replacement text that holds markup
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
	children []*element

	// texts are the character data of the element (text.go): inside text
	// elements all of it, elsewhere what is not only white space (for
	// tref), each before the child at its index.
	texts []textData

	decl   *decls    // parsed presentation attributes and style, see props.go
	sheet  []cssDecl // declarations of the style sheet rules that match, in cascade order
	styled *style    // computed style at the element's own place in the tree
	size   int       // bytes of the attributes that each conversion reads again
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
// expanded; their values are short (maxEntityValue), so that expansion
// cannot blow up.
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
					e.size += len(a.value)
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
				e.parent = p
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
// them) to m. Parameter entities and external entities are ignored.
func declareEntities(m map[string]string, dir xml.Directive) error {
	s := string(dir)
	for {
		i := strings.Index(s, "<!ENTITY")
		if i < 0 {
			return nil
		}
		s = strings.TrimLeft(s[i+len("<!ENTITY"):], " \t\r\n")
		if strings.HasPrefix(s, "%") { // parameter entity
			continue
		}
		j := strings.IndexAny(s, " \t\r\n")
		if j <= 0 {
			return nil
		}
		name := s[:j]
		s = strings.TrimLeft(s[j:], " \t\r\n")
		if s == "" || (s[0] != '"' && s[0] != '\'') {
			continue // SYSTEM or PUBLIC: external, ignored
		}
		q := s[0]
		k := strings.IndexByte(s[1:], q)
		if k < 0 {
			return nil
		}
		value := s[1 : 1+k]
		s = s[2+k:]
		if strings.IndexByte(value, '<') >= 0 {
			continue // markup: expanded before decoding (expandMarkupEntities)
		}
		if len(m) >= maxEntities || len(value) > maxEntityValue {
			return ErrTooComplex
		}
		if _, ok := m[name]; !ok { // the first declaration is binding
			m[name] = value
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
// data. A replacement text is not scanned again, so expansion cannot
// recurse; the bytes it adds are bounded by maxMarkupBytes.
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
	subset := string(data[i+open+1 : bracket])
	var names, values []string
	for s := subset; ; {
		k := strings.Index(s, "<!ENTITY")
		if k < 0 {
			break
		}
		s = strings.TrimLeft(s[k+len("<!ENTITY"):], " \t\r\n")
		if strings.HasPrefix(s, "%") {
			continue
		}
		j := strings.IndexAny(s, " \t\r\n")
		if j <= 0 {
			break
		}
		name := s[:j]
		s = strings.TrimLeft(s[j:], " \t\r\n")
		if s == "" || (s[0] != '"' && s[0] != '\'') {
			continue
		}
		q := strings.IndexByte(s[1:], s[0])
		if q < 0 {
			break
		}
		value := s[1 : 1+q]
		s = s[2+q:]
		if strings.IndexByte(value, '<') < 0 || slices.Contains(names, name) {
			continue
		}
		if len(value) > maxMarkupValue || len(names) >= maxEntities {
			return nil, ErrTooComplex
		}
		names, values = append(names, name), append(values, value)
	}
	if len(names) == 0 {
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
		n := -1
		if semi > 1 {
			n = slices.Index(names, string(rest[1:semi]))
		}
		if n < 0 {
			out = append(out, '&')
			rest = rest[1:]
			continue
		}
		if added += len(values[n]); added > maxMarkupBytes {
			return nil, ErrTooComplex
		}
		out = append(out, values[n]...)
		rest = rest[semi+1:]
	}
	return out, nil
}
