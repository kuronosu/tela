package wire

import (
	"fmt"
	"iter"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Form is a struct that the fields of an HTML form fill in, whose values are
// texts: each of its fields is a string, a number, a pointer to a number, a bool,
// or a file, which Put sets.
type Form struct {
	fields []field
	file   reflect.Type
}

// FormOf returns the form of t, whose files are of the type file, or an error that
// names what in it is none of those.
func FormOf(t, file reflect.Type) (*Form, error) {
	in := infoOf(t)
	if t.Kind() != reflect.Struct || in.json || in.text {
		return nil, fmt.Errorf("%s is not a struct with a field for each one of the form", typeName(t))
	}
	for _, f := range in.fields {
		if f.typ == file {
			continue
		}
		in, typ, optional := f.info, f.typ, f.typ.Kind() == reflect.Pointer
		if optional {
			in, typ = in.elem, typ.Elem()
		}
		switch k := typ.Kind(); {
		case f.info.json || f.info.text || in.json || in.text:
		case (k == reflect.String || k == reflect.Bool) && !optional, k >= reflect.Int && k <= reflect.Uint64, k == reflect.Float32, k == reflect.Float64:
			continue
		}
		return nil, fmt.Errorf("%s.%s is a %s, and a form has only strings, numbers, pointers to numbers, bools and files (%s)", typeName(t), goPath(t, f.index), typeName(f.typ), typeName(file))
	}
	return &Form{in.fields, file}, nil
}

// find returns the field that decoding gives the value of a name to.
func (f *Form) find(name string) int {
	for i := range f.fields {
		if f.fields[i].name == name {
			return i
		}
	}
	for i := range f.fields {
		if strings.EqualFold(f.fields[i].name, name) {
			return i
		}
	}
	return -1
}

// Has reports whether the struct has a field of this name.
func (f *Form) Has(name string) bool { return f.find(name) >= 0 }

// Files reports whether a field of the struct is a file.
func (f *Form) Files() bool {
	return slices.ContainsFunc(f.fields, func(fd field) bool { return fd.typ == f.file })
}

// IsFile reports whether the field of a name is a file.
func (f *Form) IsFile(name string) bool {
	i := f.find(name)
	return i >= 0 && f.fields[i].typ == f.file
}

// Put sets the field of a name in the struct that ptr points to to a file, if
// it is one.
func (f *Form) Put(ptr any, name string, file any) {
	if !f.IsFile(name) {
		return
	}
	v := reflect.ValueOf(ptr).Elem()
	for _, at := range f.fields[f.find(name)].index {
		if v.Kind() == reflect.Pointer { // an embedded struct
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(at)
	}
	v.Set(reflect.ValueOf(file))
}

// Encode returns the struct as JSON from the names and the texts of a form,
// and what is wrong with the texts that are no value of their field, by name.
// The first of a name counts. A field without a text, and a number whose text
// is empty, is the zero value: nil for a pointer.
func (f *Form) Encode(each iter.Seq2[string, string]) (json []byte, wrong map[string]string) {
	has := make([]bool, len(f.fields))
	b := []byte{'{'}
	for name, text := range each {
		i := f.find(name)
		if i < 0 || has[i] {
			continue
		}
		has[i] = true
		t := f.fields[i].typ
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		var v []byte
		not := "is not a file"
		if t != f.file {
			v, not = encodeText(t, text)
		}
		if not != "" {
			if wrong == nil {
				wrong = map[string]string{}
			}
			wrong[name] = not
			continue
		}
		if len(v) > 0 {
			if len(b) > 1 {
				b = append(b, ',')
			}
			b = append(append(b, f.fields[i].text...), v...)
		}
	}
	return append(b, '}'), wrong
}

// encodeText returns a text as a value of type t, nil for the zero one, and
// what is wrong with it.
func encodeText(t reflect.Type, text string) (json []byte, wrong string) {
	k := t.Kind()
	if k == reflect.String {
		return appendString(nil, text), ""
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ""
	}
	var err error
	switch {
	case k == reflect.Bool:
		switch strings.ToLower(text) {
		case "true", "on", "1": // "on" is what a checkbox of HTML sends
			return []byte("true"), ""
		case "false", "off", "0":
			return nil, ""
		}
		return nil, "is not true or false"
	case k >= reflect.Int && k <= reflect.Int64:
		var n int64
		if n, err = strconv.ParseInt(text, 10, t.Bits()); err == nil {
			return strconv.AppendInt(nil, n, 10), ""
		}
	case k >= reflect.Uint && k <= reflect.Uint64:
		var n uint64
		if n, err = strconv.ParseUint(strings.TrimPrefix(text, "+"), 10, t.Bits()); err == nil {
			return strconv.AppendUint(nil, n, 10), ""
		}
		if strings.HasPrefix(text, "-") {
			return nil, "is less than zero"
		}
	default:
		var n float64
		if n, err = strconv.ParseFloat(text, t.Bits()); err == nil && n-n == 0 { // not an infinity nor NaN
			return strconv.AppendFloat(nil, n, 'g', -1, t.Bits()), ""
		}
	}
	if e, ok := err.(*strconv.NumError); ok && e.Err == strconv.ErrRange {
		return nil, "is too large"
	}
	if k < reflect.Float32 {
		return nil, "is not a whole number"
	}
	return nil, "is not a number"
}
