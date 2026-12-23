package wire

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// maxDepth is how deep values nest, to encode (a cycle of pointers ends there)
// and to decode (so does an attack).
const maxDepth = 1000

var errDepth = errors.New("it is nested more than 1000 levels deep (a pointer to itself?)")

// The interfaces of encoding/json, declared here so that it is not linked.
type (
	jsonMarshaler   interface{ MarshalJSON() ([]byte, error) }
	jsonUnmarshaler interface{ UnmarshalJSON([]byte) error }
)

var (
	jsonMarshalerType   = reflect.TypeFor[jsonMarshaler]()
	jsonUnmarshalerType = reflect.TypeFor[jsonUnmarshaler]()
	textMarshalerType   = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// typeInfo is what encoding and decoding ask of a type, computed once.
type typeInfo struct {
	// json and text: a pointer to the type has both halves of the interface
	// (MarshalJSON and UnmarshalJSON, or MarshalText and UnmarshalText). A type
	// with one half is encoded by its kind, which both ends can read.
	json, text bool
	// elem is of what a pointer, slice, array or map holds.
	elem *typeInfo
	// base64: a []byte, written as a string.
	base64 bool
	// keeps: decoding goes on from what the value had, so that a field starts
	// from zero when its name comes twice.
	keeps  bool
	fields []field
	byName map[string]int
	// hidden are the unexported fields that are not embedded nor tagged "-":
	// what Lost looks at.
	hidden []int
	// opaque: a struct whose fields are all unexported, which has nothing to
	// send.
	opaque bool
}

// field is one field of a struct as the JSON object shows it, the promoted
// ones of embedded structs included.
type field struct {
	name      string
	index     []int
	typ       reflect.Type
	info      *typeInfo
	text      []byte // the encoded name and its colon
	omitEmpty bool
	omitZero  bool
	tagged    bool
}

var (
	infos   sync.Map // reflect.Type -> *typeInfo
	infosMu sync.Mutex
)

// infoOf returns what is known of t. An info leads to those of its parts, so
// that a list asks once and not for each number in it.
func infoOf(t reflect.Type) *typeInfo {
	if v, ok := infos.Load(t); ok {
		return v.(*typeInfo)
	}
	infosMu.Lock()
	defer infosMu.Unlock()
	made := map[reflect.Type]*typeInfo{}
	in := newInfo(t, made)
	for t, in := range made { // only when they are whole
		infos.Store(t, in)
	}
	return in
}

func newInfo(t reflect.Type, made map[reflect.Type]*typeInfo) *typeInfo {
	if v, ok := infos.Load(t); ok {
		return v.(*typeInfo)
	}
	if in := made[t]; in != nil {
		return in // a type that has itself in it
	}
	in := &typeInfo{}
	made[t] = in
	in.json, in.text = halves(t)
	k := t.Kind()
	in.keeps = in.json || in.text || k == reflect.Pointer || k == reflect.Struct || k == reflect.Array
	switch k {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		in.elem = newInfo(t.Elem(), made)
		in.base64 = k == reflect.Slice && t.Elem().Kind() == reflect.Uint8 && !in.elem.json && !in.elem.text
	}
	if k == reflect.Struct && !in.json && !in.text {
		in.fields = structFields(t)
		in.byName = make(map[string]int, len(in.fields))
		for i := range in.fields {
			f := &in.fields[i]
			f.info = newInfo(f.typ, made)
			f.text = append(appendString(nil, f.name), ':')
			in.byName[f.name] = i
		}
		for i := range t.NumField() {
			if f := t.Field(i); !f.IsExported() && !f.Anonymous && f.Tag.Get("json") != "-" && f.Name != "_" {
				in.hidden = append(in.hidden, i)
			}
		}
		in.opaque = len(in.fields) == 0 && len(in.hidden) > 0
	}
	return in
}

// structFields returns the fields of struct type t in the order they are
// written: its own, and those of the structs embedded in it, where the least
// nested field of a name wins, then the tagged one, and two alike cancel each
// other out (the rules of Go's selectors, as encoding/json applies them).
func structFields(t reflect.Type) []field {
	type embedded struct {
		t     reflect.Type
		index []int
	}
	var all []field
	seen := map[reflect.Type]bool{t: true}
	for level := []embedded{{t: t}}; len(level) > 0; {
		var next []embedded
		times := map[reflect.Type]int{}
		for _, e := range level {
			for i := range e.t.NumField() {
				f := e.t.Field(i)
				index := append(append([]int(nil), e.index...), i)
				tag := f.Tag.Get("json")
				if tag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if !validName(name) {
					name = ""
				}
				if st, ok := promotes(f, name); ok {
					times[st]++
					if times[st] <= 2 && !seen[st] { // twice at a level: they cancel out
						next = append(next, embedded{st, index})
					}
					continue
				}
				if !f.IsExported() {
					continue
				}
				fd := field{name: name, index: index, typ: f.Type, tagged: name != ""}
				if name == "" {
					fd.name = f.Name
				}
				for o := range strings.SplitSeq(opts, ",") {
					fd.omitEmpty = fd.omitEmpty || o == "omitempty"
					fd.omitZero = fd.omitZero || o == "omitzero"
				}
				all = append(all, fd)
			}
		}
		for _, e := range next {
			seen[e.t] = true
		}
		level = next
	}
	// The winner of each name.
	best := map[string]int{} // name -> index in all, or -1 for a tie
	for i, f := range all {
		j, ok := best[f.name]
		switch {
		case !ok:
			best[f.name] = i
		case j < 0:
			// A tie of a level above or this one; a deeper field never wins,
			// and one more of the same level is a tie too, unless it is the
			// first tagged one.
			if k := -j - 1; len(all[k].index) == len(f.index) && f.tagged && !all[k].tagged {
				best[f.name] = i
			}
		case len(all[j].index) < len(f.index), all[j].tagged && !f.tagged:
		case f.tagged && !all[j].tagged:
			best[f.name] = i
		default:
			best[f.name] = -j - 1
		}
	}
	out := all[:0:0]
	for i, f := range all {
		if best[f.name] == i {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return lessIndex(out[i].index, out[j].index) })
	return out
}

func lessIndex(a, b []int) bool {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// validName reports whether a tag's name can be used, as encoding/json does.
func validName(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// promotes returns the struct type of an embedded field whose fields are
// promoted, whether or not its own name is exported. A struct that writes
// itself (time.Time) is a field like any other, under the name of its type.
func promotes(f reflect.StructField, name string) (reflect.Type, bool) {
	if !f.Anonymous || name != "" {
		return nil, false
	}
	t := f.Type
	if t.Kind() == reflect.Pointer {
		if !f.IsExported() {
			return nil, false // reflect cannot allocate it (Check says so)
		}
		t = t.Elem()
	}
	if j, tx := halves(t); t.Kind() != reflect.Struct || j || tx {
		return nil, false
	}
	return t, true
}

// halves reports whether t, or a pointer to it, has both methods of
// encoding/json's interfaces, and both of the text ones.
func halves(t reflect.Type) (json, text bool) {
	p := reflect.PointerTo(t)
	return p.Implements(jsonMarshalerType) && p.Implements(jsonUnmarshalerType),
		p.Implements(textMarshalerType) && p.Implements(textUnmarshalerType)
}

// Check returns an error that says what in type t can never cross, such as a
// func or a chan, and how to fix it; nil when every value of the type can be
// encoded and decoded.
func Check(t reflect.Type) error {
	return check(t, typeName(t), map[reflect.Type]bool{})
}

func check(t reflect.Type, path string, seen map[reflect.Type]bool) error {
	if t == nil || seen[t] {
		return nil
	}
	seen[t] = true
	in := infoOf(t)
	if in.json || in.text {
		return nil
	}
	switch t.Kind() {
	case reflect.Func, reflect.Chan, reflect.Complex64, reflect.Complex128, reflect.UnsafePointer, reflect.Uintptr:
		return fmt.Errorf("%s is a %s, which cannot be sent; leave it out with the tag `json:\"-\"`", path, t.Kind())
	case reflect.Interface:
		if t.NumMethod() > 0 {
			hint := "use a struct type"
			if t == reflect.TypeFor[error]() {
				hint = "use a string, or return a *web.Error from the handler"
			}
			return fmt.Errorf("%s is the interface %s, and the other end could not know which type to make; %s", path, typeName(t), hint)
		}
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return check(t.Elem(), path, seen)
	case reflect.Map:
		if !keyOK(t.Key()) {
			return fmt.Errorf("%s has keys of type %s; use strings, integers or a type with MarshalText and UnmarshalText", path, typeName(t.Key()))
		}
		return check(t.Elem(), path, seen)
	case reflect.Struct:
		if in.opaque {
			return fmt.Errorf("%s has no exported fields, so nothing of it would be sent; export them (Name, not name) or give it MarshalText and UnmarshalText", path)
		}
		for _, f := range in.fields {
			if err := check(f.typ, path+"."+goPath(t, f.index), seen); err != nil {
				return err
			}
		}
		for i := range t.NumField() {
			if f := t.Field(i); f.Anonymous && f.Type.Kind() == reflect.Pointer && !f.IsExported() && f.Type.Elem().Kind() == reflect.Struct && f.Tag.Get("json") != "-" {
				return fmt.Errorf("%s embeds %s, a pointer to an unexported struct; embed the struct itself", path, typeName(f.Type))
			}
		}
	}
	return nil
}

func keyOK(t reflect.Type) bool {
	if infoOf(t).text {
		return true
	}
	switch t.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

// goPath names the field at index of struct type t as Go code does.
func goPath(t reflect.Type, index []int) string { return t.FieldByIndex(index).Name }

func typeName(t reflect.Type) string {
	if t == nil {
		return "nil"
	}
	return t.String()
}
