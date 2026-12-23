package wire

import (
	"encoding"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Marshal returns the JSON of v. The keys of maps are sorted, so equal values
// have equal texts.
func Marshal(v any) ([]byte, error) {
	var e encoder
	if err := e.value(reflect.ValueOf(v), 0); err != nil {
		return nil, err
	}
	return e.b, nil
}

type encoder struct{ b []byte }

// at adds where in the value an error is: the path is made on the way out.
func at(step string, err error) error {
	if e, ok := err.(*pathError); ok {
		e.path = step + e.path
		return e
	}
	return &pathError{path: step, err: err}
}

type pathError struct {
	path string
	err  error
}

func (e *pathError) Error() string { return e.path + ": " + e.err.Error() }
func (e *pathError) Unwrap() error { return e.err }

// addressable returns v, or a copy of it that has an address, for the methods
// of a pointer to its type.
func addressable(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return v
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

func (e *encoder) value(v reflect.Value, depth int) error {
	if depth > maxDepth {
		return errDepth
	}
	if !v.IsValid() {
		e.b = append(e.b, "null"...)
		return nil
	}
	t := v.Type()
	k := t.Kind()
	if k == reflect.Pointer || k == reflect.Interface {
		// A nil pointer is null, whatever methods it has.
		if v.IsNil() {
			e.b = append(e.b, "null"...)
			return nil
		}
		if k == reflect.Interface && t.NumMethod() > 0 {
			return fmt.Errorf("the interface %s cannot be sent", t)
		}
		return e.value(v.Elem(), depth+1)
	}
	in := infoOf(t)
	switch {
	case in.json:
		b, err := addressable(v).Addr().Interface().(jsonMarshaler).MarshalJSON()
		if err != nil {
			return err
		}
		e.b, err = compact(e.b, b)
		if err != nil {
			return fmt.Errorf("MarshalJSON of %s wrote invalid JSON: %w", t, err)
		}
		return nil
	case in.text:
		b, err := addressable(v).Addr().Interface().(encoding.TextMarshaler).MarshalText()
		if err != nil {
			return err
		}
		e.b = appendString(e.b, string(b))
		return nil
	}
	switch k {
	case reflect.Bool:
		e.b = strconv.AppendBool(e.b, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.b = strconv.AppendInt(e.b, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		e.b = strconv.AppendUint(e.b, v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		e.b = appendFloat(e.b, v.Float(), t.Bits())
	case reflect.String:
		e.b = appendString(e.b, v.String())
	case reflect.Slice:
		if v.IsNil() {
			e.b = append(e.b, "null"...)
			return nil
		}
		if isBytes(t) {
			e.b = append(e.b, '"')
			e.b = base64.StdEncoding.AppendEncode(e.b, v.Bytes())
			e.b = append(e.b, '"')
			return nil
		}
		return e.list(v, depth)
	case reflect.Array:
		return e.list(v, depth)
	case reflect.Map:
		return e.mapping(v, depth)
	case reflect.Struct:
		return e.object(v, in, depth)
	default:
		return fmt.Errorf("a %s cannot be sent", t)
	}
	return nil
}

// isBytes reports whether a slice type is written in base64.
func isBytes(t reflect.Type) bool {
	if t.Elem().Kind() != reflect.Uint8 {
		return false
	}
	in := infoOf(t.Elem())
	return !in.json && !in.text
}

func (e *encoder) list(v reflect.Value, depth int) error {
	e.b = append(e.b, '[')
	for i := range v.Len() {
		if i > 0 {
			e.b = append(e.b, ',')
		}
		if err := e.value(v.Index(i), depth+1); err != nil {
			return at("["+strconv.Itoa(i)+"]", err)
		}
	}
	e.b = append(e.b, ']')
	return nil
}

func (e *encoder) mapping(v reflect.Value, depth int) error {
	if v.IsNil() {
		e.b = append(e.b, "null"...)
		return nil
	}
	type entry struct {
		key string
		val reflect.Value
	}
	entries := make([]entry, 0, v.Len())
	for it := v.MapRange(); it.Next(); {
		key, err := keyText(it.Key())
		if err != nil {
			return err
		}
		entries = append(entries, entry{key, it.Value()})
	}
	slices.SortFunc(entries, func(a, b entry) int {
		switch {
		case a.key < b.key:
			return -1
		case a.key > b.key:
			return 1
		}
		return 0
	})
	e.b = append(e.b, '{')
	for i, en := range entries {
		if i > 0 {
			e.b = append(e.b, ',')
		}
		e.b = append(appendString(e.b, en.key), ':')
		if err := e.value(en.val, depth+1); err != nil {
			return at("["+strconv.Quote(en.key)+"]", err)
		}
	}
	e.b = append(e.b, '}')
	return nil
}

func keyText(k reflect.Value) (string, error) {
	if k.Kind() != reflect.String && infoOf(k.Type()).text {
		b, err := addressable(k).Addr().Interface().(encoding.TextMarshaler).MarshalText()
		return string(b), err
	}
	switch k.Kind() {
	case reflect.String:
		return k.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(k.Uint(), 10), nil
	}
	return "", fmt.Errorf("a map with keys of type %s cannot be sent", k.Type())
}

func (e *encoder) object(v reflect.Value, in *typeInfo, depth int) error {
	e.b = append(e.b, '{')
	first := true
	for i := range in.fields {
		f := &in.fields[i]
		fv, ok := fieldAt(v, f.index)
		if !ok || f.omitEmpty && isEmpty(fv) || f.omitZero && isZero(fv) {
			continue
		}
		if !first {
			e.b = append(e.b, ',')
		}
		first = false
		e.b = append(appendString(e.b, f.name), ':')
		if err := e.value(fv, depth+1); err != nil {
			return at("."+goPath(v.Type(), f.index), err)
		}
	}
	e.b = append(e.b, '}')
	return nil
}

// fieldAt returns the field at index, false when it is in an embedded struct
// whose pointer is nil.
func fieldAt(v reflect.Value, index []int) (reflect.Value, bool) {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return v, false
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}

// isEmpty is the "omitempty" of encoding/json.
func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return v.IsZero()
}

func isZero(v reflect.Value) bool {
	if z, ok := v.Interface().(interface{ IsZero() bool }); ok && (v.Kind() != reflect.Pointer || !v.IsNil()) {
		return z.IsZero()
	}
	return v.IsZero()
}

func appendFloat(b []byte, f float64, bits int) []byte {
	switch {
	case math.IsNaN(f):
		return append(b, `"NaN"`...)
	case math.IsInf(f, 1):
		return append(b, `"Infinity"`...)
	case math.IsInf(f, -1):
		return append(b, `"-Infinity"`...)
	}
	// The format of JavaScript, as encoding/json: an exponent only for the very
	// large and the very small, without its leading zero.
	format := byte('f')
	if a := math.Abs(f); a != 0 && (bits == 64 && (a < 1e-6 || a >= 1e21) || bits == 32 && (float32(a) < 1e-6 || float32(a) >= 1e21)) {
		format = 'e'
	}
	b = strconv.AppendFloat(b, f, format, -1, bits)
	if n := len(b); format == 'e' && n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
		b[n-2] = b[n-1]
		b = b[:n-1]
	}
	return b
}

const hexDigits = "0123456789abcdef"

func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= ' ' && c != '"' && c != '\\' && c != '<' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&15])
			}
			i++
			start = i
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b = append(append(b, s[start:i]...), `\ufffd`...)
			i++
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' { // line ends in the JavaScript of old browsers
			b = append(append(b, s[start:i]...), '\\', 'u', '2', '0', '2', hexDigits[r&15])
			i += n
			start = i
			continue
		}
		i += n
	}
	return append(append(b, s[start:]...), '"')
}

// compact appends the one JSON value of src to dst without the spaces between
// its tokens, checking it.
func compact(dst, src []byte) ([]byte, error) {
	d := decoder{b: src}
	n := len(dst)
	if err := d.skip(0, &dst); err != nil {
		return dst[:n], err
	}
	if d.space(); d.i < len(d.b) {
		return dst[:n], errors.New("there is more after the value")
	}
	return dst, nil
}

// Lost returns the path in v of an unexported struct field that holds a value,
// which its JSON does not have ("Note.draft"), or "" when there is none. It is
// for a warning in dev mode.
func Lost(v any) string {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return ""
	}
	t := rv.Type()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return lost(rv, typeName(t), 0)
}

func lost(v reflect.Value, path string, depth int) string {
	if !v.IsValid() || depth > maxDepth {
		return ""
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return lost(v.Elem(), path, depth+1)
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
	default:
		return ""
	}
	in := infoOf(v.Type())
	if in.json || in.text {
		return ""
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		if !holdsStructs(v.Type().Elem()) {
			return ""
		}
		for i := range v.Len() {
			if p := lost(v.Index(i), path+"["+strconv.Itoa(i)+"]", depth+1); p != "" {
				return p
			}
		}
	case reflect.Map:
		if !holdsStructs(v.Type().Elem()) {
			return ""
		}
		for it := v.MapRange(); it.Next(); {
			if p := lost(it.Value(), path+"["+fmt.Sprint(it.Key())+"]", depth+1); p != "" {
				return p
			}
		}
	case reflect.Struct:
		t := v.Type()
		for _, i := range in.hidden {
			if !v.Field(i).IsZero() {
				return path + "." + t.Field(i).Name
			}
		}
		for _, f := range in.fields {
			if fv, ok := fieldAt(v, f.index); ok {
				if p := lost(fv, path+"."+goPath(t, f.index), depth+1); p != "" {
					return p
				}
			}
		}
	}
	return ""
}

// holdsStructs reports whether values of type t can have struct fields: a slice
// of numbers is not walked.
func holdsStructs(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct, reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Array, reflect.Map:
		return true
	}
	return false
}
