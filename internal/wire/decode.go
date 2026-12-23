package wire

import (
	"encoding"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// Unmarshal reads the one JSON value of data into the value that ptr points
// to. What the value has no field for is skipped, and what the JSON does not
// have is left as it is, so that two versions of a program understand each
// other. A null leaves the zero value.
func Unmarshal(data []byte, ptr any) error {
	v := reflect.ValueOf(ptr)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return errors.New("wire: Unmarshal takes a pointer")
	}
	d := decoder{b: data}
	if err := d.value(v.Elem(), infoOf(v.Type().Elem()), 0); err != nil {
		return err
	}
	if d.space(); d.i < len(d.b) {
		return d.syntax("the end")
	}
	return nil
}

// Valid returns why data is not one JSON value, or nil.
func Valid(data []byte) error {
	_, err := compact(nil, data)
	return err
}

type decoder struct {
	b []byte
	i int
}

func (d *decoder) space() {
	for d.i < len(d.b) {
		switch d.b[d.i] {
		case ' ', '\t', '\n', '\r':
			d.i++
		default:
			return
		}
	}
}

// peek returns the next byte that is not a space, 0 at the end.
func (d *decoder) peek() byte {
	d.space()
	if d.i < len(d.b) {
		return d.b[d.i]
	}
	return 0
}

// take skips c when it is next.
func (d *decoder) take(c byte) bool {
	if d.peek() != c || d.i >= len(d.b) {
		return false
	}
	d.i++
	return true
}

func (d *decoder) syntax(want string) error {
	if d.i >= len(d.b) {
		return errors.New("the JSON ends early")
	}
	return fmt.Errorf("invalid JSON at byte %d: %q where %s goes", d.i, d.b[d.i], want)
}

func (d *decoder) literal(s string) bool {
	if len(d.b)-d.i >= len(s) && string(d.b[d.i:d.i+len(s)]) == s {
		d.i += len(s)
		return true
	}
	return false
}

// kindOf says what the next value is, for an error.
func kindOf(c byte) string {
	switch c {
	case '{':
		return "an object"
	case '[':
		return "an array"
	case '"':
		return "a string"
	case 't', 'f':
		return "a boolean"
	}
	return "a number"
}

func (d *decoder) mismatch(t reflect.Type) error {
	c := d.peek()
	switch {
	case d.i >= len(d.b):
		return d.syntax("")
	case c == '{', c == '[', c == '"', c == 't', c == 'f', c == '-', '0' <= c && c <= '9':
		return fmt.Errorf("%s where a %s goes", kindOf(c), t)
	}
	return d.syntax("a value")
}

// value reads the next value into v, whose type in is of.
func (d *decoder) value(v reflect.Value, in *typeInfo, depth int) error {
	if depth > maxDepth {
		return errDepth
	}
	t := v.Type()
	k := t.Kind()
	c := d.peek()
	if c == 'n' {
		if !d.literal("null") {
			return d.syntax("a value")
		}
		v.SetZero()
		return nil
	}
	if k == reflect.Pointer {
		if v.IsNil() {
			v.Set(reflect.New(t.Elem()))
		}
		return d.value(v.Elem(), in.elem, depth+1)
	}
	switch {
	case in.json:
		raw, err := d.raw(depth)
		if err != nil {
			return err
		}
		return v.Addr().Interface().(jsonUnmarshaler).UnmarshalJSON(raw)
	case in.text:
		if c != '"' {
			return d.mismatch(t)
		}
		s, err := d.string()
		if err != nil {
			return err
		}
		return v.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(s))
	}
	switch k {
	case reflect.Bool:
		switch {
		case c == 't' && d.literal("true"):
			v.SetBool(true)
		case c == 'f' && d.literal("false"):
			v.SetBool(false)
		default:
			return d.mismatch(t)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		s, err := d.number(t)
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(s, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("the number %s does not fit in a %s", s, t)
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		s, err := d.number(t)
		if err != nil {
			return err
		}
		n, err := strconv.ParseUint(s, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("the number %s does not fit in a %s", s, t)
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := d.float(t)
		if err != nil {
			return err
		}
		v.SetFloat(f)
	case reflect.String:
		if c != '"' {
			return d.mismatch(t)
		}
		s, err := d.string()
		if err != nil {
			return err
		}
		v.SetString(s)
	case reflect.Slice:
		if in.base64 {
			if c != '"' {
				return d.mismatch(t)
			}
			s, err := d.string()
			if err != nil {
				return err
			}
			b, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return err
			}
			v.SetBytes(b)
			return nil
		}
		return d.slice(v, in, depth)
	case reflect.Array:
		return d.array(v, in, depth)
	case reflect.Map:
		return d.mapping(v, in, depth)
	case reflect.Struct:
		return d.object(v, in, depth)
	case reflect.Interface:
		if t.NumMethod() > 0 {
			return fmt.Errorf("the interface %s cannot be received", t)
		}
		x, err := d.any(depth)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(x)) // null was handled above
	default:
		return fmt.Errorf("a %s cannot be received", t)
	}
	return nil
}

func (d *decoder) slice(v reflect.Value, in *typeInfo, depth int) error {
	if d.peek() != '[' {
		return d.mismatch(v.Type())
	}
	d.i++
	v.Set(reflect.MakeSlice(v.Type(), 0, 0)) // not over the elements it had
	if d.take(']') {
		return nil
	}
	for i := 0; ; i++ {
		v.Grow(1) // with zeros
		v.SetLen(i + 1)
		if err := d.value(v.Index(i), in.elem, depth+1); err != nil {
			return at("["+strconv.Itoa(i)+"]", err)
		}
		if d.take(']') {
			return nil
		}
		if !d.take(',') {
			return d.syntax("a comma or ]")
		}
	}
}

func (d *decoder) array(v reflect.Value, in *typeInfo, depth int) error {
	if d.peek() != '[' {
		return d.mismatch(v.Type())
	}
	d.i++
	i := 0
	if !d.take(']') {
		for ; ; i++ {
			if i >= v.Len() {
				return fmt.Errorf("more values than the %d of a %s", v.Len(), v.Type())
			}
			if err := d.value(v.Index(i), in.elem, depth+1); err != nil {
				return at("["+strconv.Itoa(i)+"]", err)
			}
			if d.take(']') {
				i++
				break
			}
			if !d.take(',') {
				return d.syntax("a comma or ]")
			}
		}
	}
	for ; i < v.Len(); i++ {
		v.Index(i).SetZero()
	}
	return nil
}

// members calls f for each member of the object that comes next, after its
// colon; f reads the value. known, unless nil, skips a name and its colon when
// they are the ones expected, and f gets "".
func (d *decoder) members(t reflect.Type, known func() bool, f func(key string) error) error {
	if d.peek() != '{' {
		return d.mismatch(t)
	}
	d.i++
	if d.take('}') {
		return nil
	}
	for {
		if d.peek() != '"' {
			return d.syntax("a name")
		}
		key := ""
		if known == nil || !known() {
			var err error
			if key, err = d.string(); err != nil {
				return err
			}
			if !d.take(':') {
				return d.syntax("a colon")
			}
		}
		if err := f(key); err != nil {
			return err
		}
		if d.take('}') {
			return nil
		}
		if !d.take(',') {
			return d.syntax("a comma or }")
		}
	}
}

func (d *decoder) mapping(v reflect.Value, in *typeInfo, depth int) error {
	t := v.Type()
	out := reflect.MakeMap(t)
	err := d.members(t, nil, func(key string) error {
		k := reflect.New(t.Key()).Elem()
		if err := setKey(k, key); err != nil {
			return err
		}
		e := reflect.New(t.Elem()).Elem()
		if err := d.value(e, in.elem, depth+1); err != nil {
			return at("["+strconv.Quote(key)+"]", err)
		}
		out.SetMapIndex(k, e)
		return nil
	})
	if err == nil {
		v.Set(out)
	}
	return err
}

func setKey(k reflect.Value, s string) error {
	if k.Kind() != reflect.String && infoOf(k.Type()).text {
		return k.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(s))
	}
	switch k.Kind() {
	case reflect.String:
		k.SetString(s)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n, err := strconv.ParseInt(s, 10, k.Type().Bits()); err == nil {
			k.SetInt(n)
			return nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n, err := strconv.ParseUint(s, 10, k.Type().Bits()); err == nil {
			k.SetUint(n)
			return nil
		}
	}
	return fmt.Errorf("the key %q is not a %s", s, k.Type())
}

func (d *decoder) object(v reflect.Value, in *typeInfo, depth int) error {
	// Marshal writes the fields in order, and names that are compared whole need
	// no string: i is the field that came, and next the one after it.
	i, next := -1, 0
	known := func() bool {
		for i = next; i < len(in.fields); i++ {
			if text := in.fields[i].text; len(d.b)-d.i > len(text) && string(d.b[d.i:d.i+len(text)]) == string(text) {
				d.i += len(text)
				next = i + 1
				return true
			}
			if o := &in.fields[i]; !o.omitEmpty && !o.omitZero {
				break // it is never left out
			}
		}
		i = -1
		return false
	}
	return d.members(v.Type(), known, func(key string) error {
		if i < 0 {
			var ok bool
			if i, ok = in.byName[key]; !ok {
				return d.skip(depth+1, nil)
			}
			next = i + 1
		}
		f := &in.fields[i]
		fv := v
		for j, x := range f.index {
			if j > 0 && fv.Kind() == reflect.Pointer {
				if fv.IsNil() {
					fv.Set(reflect.New(fv.Type().Elem()))
				}
				fv = fv.Elem()
			}
			fv = fv.Field(x)
		}
		if f.info.keeps {
			fv.SetZero() // a name written twice: the last one
		}
		if err := d.value(fv, f.info, depth+1); err != nil {
			return at("."+goPath(v.Type(), f.index), err)
		}
		return nil
	})
}

// any reads a value of no known type as encoding/json does: float64, string,
// bool, []any and map[string]any.
func (d *decoder) any(depth int) (any, error) {
	if depth > maxDepth {
		return nil, errDepth
	}
	switch c := d.peek(); c {
	case '"':
		return d.string()
	case '{':
		m := map[string]any{}
		err := d.members(nil, nil, func(key string) error {
			x, err := d.any(depth + 1)
			m[key] = x
			return err
		})
		return m, err
	case '[':
		d.i++
		l := []any{}
		if d.take(']') {
			return l, nil
		}
		for {
			x, err := d.any(depth + 1)
			if err != nil {
				return nil, err
			}
			l = append(l, x)
			if d.take(']') {
				return l, nil
			}
			if !d.take(',') {
				return nil, d.syntax("a comma or ]")
			}
		}
	default:
		switch {
		case c == 'n' && d.literal("null"):
			return nil, nil
		case c == 't' && d.literal("true"):
			return true, nil
		case c == 'f' && d.literal("false"):
			return false, nil
		case c == '-' || '0' <= c && c <= '9':
			return d.float(reflect.TypeFor[float64]())
		}
		return nil, d.syntax("a value")
	}
}

// number returns the text of the number that comes next, checked against the
// grammar of JSON.
func (d *decoder) number(t reflect.Type) (string, error) {
	c := d.peek()
	if c != '-' && (c < '0' || c > '9') {
		return "", d.mismatch(t)
	}
	start := d.i
	digits := func() bool {
		n := d.i
		for d.i < len(d.b) && '0' <= d.b[d.i] && d.b[d.i] <= '9' {
			d.i++
		}
		return d.i > n
	}
	if c == '-' {
		d.i++
	}
	if d.i < len(d.b) && d.b[d.i] == '0' {
		d.i++
	} else if !digits() {
		return "", d.syntax("a digit")
	}
	if d.i < len(d.b) && d.b[d.i] == '.' {
		if d.i++; !digits() {
			return "", d.syntax("a digit")
		}
	}
	if d.i < len(d.b) && d.b[d.i]|0x20 == 'e' {
		d.i++
		if d.i < len(d.b) && (d.b[d.i] == '+' || d.b[d.i] == '-') {
			d.i++
		}
		if !digits() {
			return "", d.syntax("a digit")
		}
	}
	return string(d.b[start:d.i]), nil
}

func (d *decoder) float(t reflect.Type) (float64, error) {
	if d.peek() == '"' {
		start := d.i
		s, err := d.string()
		switch {
		case err != nil:
			return 0, err
		case s == "NaN":
			return math.NaN(), nil
		case s == "Infinity":
			return math.Inf(1), nil
		case s == "-Infinity":
			return math.Inf(-1), nil
		}
		d.i = start
	}
	s, err := d.number(t)
	if err != nil {
		return 0, err
	}
	f, err := strconv.ParseFloat(s, t.Bits())
	if err != nil {
		return 0, fmt.Errorf("the number %s does not fit in a %s", s, t)
	}
	return f, nil
}

// string reads the string that comes next; the caller saw its quote.
func (d *decoder) string() (string, error) {
	d.i++
	start := d.i
	for d.i < len(d.b) {
		c := d.b[d.i]
		if c == '"' {
			s := string(d.b[start:d.i])
			d.i++
			if !utf8.ValidString(s) {
				s = string([]rune(s)) // each invalid byte is U+FFFD
			}
			return s, nil
		}
		if c == '\\' {
			break
		}
		if c < ' ' {
			return "", d.syntax("the rest of a string")
		}
		d.i++
	}
	// With escapes, or cut short.
	out := append([]byte(nil), d.b[start:d.i]...)
	for d.i < len(d.b) {
		c := d.b[d.i]
		switch {
		case c == '"':
			d.i++
			if !utf8.Valid(out) {
				out = []byte(string([]rune(string(out))))
			}
			return string(out), nil
		case c < ' ':
			return "", d.syntax("the rest of a string")
		case c != '\\':
			out = append(out, c)
			d.i++
			continue
		}
		d.i++
		if d.i >= len(d.b) {
			break
		}
		switch c := d.b[d.i]; c {
		case '"', '\\', '/':
			out = append(out, c)
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			r, ok := d.hex(d.i + 1)
			if !ok {
				return "", d.syntax("four hexadecimal digits")
			}
			d.i += 4
			if utf16.IsSurrogate(r) {
				// The other half, or U+FFFD for a lone one.
				pair := rune(utf8.RuneError)
				if d.i+2 < len(d.b) && d.b[d.i+1] == '\\' && d.b[d.i+2] == 'u' {
					if lo, ok := d.hex(d.i + 3); ok {
						if p := utf16.DecodeRune(r, lo); p != utf8.RuneError {
							pair = p
							d.i += 6
						}
					}
				}
				r = pair
			}
			out = utf8.AppendRune(out, r)
		default:
			return "", d.syntax("an escape")
		}
		d.i++
	}
	return "", errors.New("the JSON ends early")
}

func (d *decoder) hex(i int) (rune, bool) {
	if i+4 > len(d.b) {
		return 0, false
	}
	var r rune
	for _, c := range d.b[i : i+4] {
		r <<= 4
		switch {
		case '0' <= c && c <= '9':
			r |= rune(c - '0')
		case 'a' <= c|0x20 && c|0x20 <= 'f':
			r |= rune(c|0x20-'a') + 10
		default:
			return 0, false
		}
	}
	return r, true
}

// raw returns the text of the value that comes next, checked.
func (d *decoder) raw(depth int) ([]byte, error) {
	d.space()
	start := d.i
	if err := d.skip(depth, nil); err != nil {
		return nil, err
	}
	return d.b[start:d.i], nil
}

// skip passes over the value that comes next, checking it, and appends it to
// out without spaces, unless out is nil.
func (d *decoder) skip(depth int, out *[]byte) error {
	if depth > maxDepth {
		return errDepth
	}
	put := func(b ...byte) {
		if out != nil {
			*out = append(*out, b...)
		}
	}
	c := d.peek()
	start := d.i
	switch c {
	case '{', '[':
		end := c + 2 // '}' and ']'
		d.i++
		put(c)
		if d.take(end) {
			put(end)
			return nil
		}
		for {
			if c == '{' {
				if d.peek() != '"' {
					return d.syntax("a name")
				}
				key := d.i
				if _, err := d.string(); err != nil {
					return err
				}
				put(d.b[key:d.i]...)
				if !d.take(':') {
					return d.syntax("a colon")
				}
				put(':')
			}
			if err := d.skip(depth+1, out); err != nil {
				return err
			}
			if d.take(end) {
				put(end)
				return nil
			}
			if !d.take(',') {
				return d.syntax("a comma")
			}
			put(',')
		}
	case '"':
		if _, err := d.string(); err != nil {
			return err
		}
	default:
		switch {
		case c == 'n' && d.literal("null"), c == 't' && d.literal("true"), c == 'f' && d.literal("false"):
		case c == '-' || '0' <= c && c <= '9':
			if _, err := d.number(reflect.TypeFor[float64]()); err != nil {
				return err
			}
		default:
			return d.syntax("a value")
		}
	}
	put(d.b[start:d.i]...)
	return nil
}
