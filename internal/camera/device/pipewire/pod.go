//go:build linux

// The encoding is that of PipeWire's spa/pod, Copyright © 2018 Wim Taymans, under
// the MIT license. See THIRD_PARTY.md.

package pipewire

import (
	"encoding/binary"
	"errors"
)

// The types of a POD, a value in the messages of PipeWire: enum of spa/utils/type.h.
const (
	typeNone      = 1
	typeBool      = 2
	typeID        = 3
	typeInt       = 4
	typeLong      = 5
	typeString    = 8
	typeRectangle = 10
	typeFraction  = 11
	typeStruct    = 14
	typeObject    = 15
	typeFd        = 18
	typeChoice    = 19

	commandNode = 0x30002

	objectFormat  = 0x40003
	objectBuffers = 0x40004
	objectMeta    = 0x40005
	objectIO      = 0x40006
)

// The kinds of a choice: its values are the default one, and then these.
const (
	choiceNone  = 0 // no others
	choiceRange = 1 // the least and the most
	choiceStep  = 2 // the least, the most, and the step
	choiceEnum  = 3 // the values that there are
	choiceFlags = 4 // no others: the first has a bit for each
)

// none is the ID of nothing.
const none = 0xffffffff

var order = binary.NativeEndian

// builder writes PODs one after another. Each has its size and its type, 4 bytes each,
// and its value, and starts at a multiple of 8 bytes.
type builder struct{ b []byte }

func (w *builder) u32(v ...uint32) {
	for _, v := range v {
		w.b = order.AppendUint32(w.b, v)
	}
}

func (w *builder) align() {
	for len(w.b)%8 != 0 {
		w.b = append(w.b, 0)
	}
}

func (w *builder) small(kind uint32, v uint32) { w.u32(4, kind, v, 0) }

func (w *builder) none()       { w.u32(0, typeNone) }
func (w *builder) id(v uint32) { w.small(typeID, v) }
func (w *builder) yes()        { w.small(typeBool, 1) }

func (w *builder) int(v ...uint32) {
	for _, v := range v {
		w.small(typeInt, v)
	}
}

func (w *builder) long(v uint64) {
	w.u32(8, typeLong)
	w.b = order.AppendUint64(w.b, v)
}

func (w *builder) pair(kind uint32, a, b uint32) { w.u32(8, kind, a, b) }

func (w *builder) string(s string) {
	w.u32(uint32(len(s)+1), typeString)
	w.b = append(append(w.b, s...), 0)
	w.align()
}

// open starts a POD that has others, which close ends.
func (w *builder) open(kind uint32, head ...uint32) (mark int) {
	w.u32(0, kind)
	mark = len(w.b)
	w.u32(head...)
	return mark
}

func (w *builder) close(mark int) {
	order.PutUint32(w.b[mark-8:], uint32(len(w.b)-mark))
	w.align()
}

// prop starts a property of an object, whose value is the next POD.
func (w *builder) prop(key uint32) { w.u32(key, 0) }

// choice writes a choice among values of a type, each of the same number of words.
func (w *builder) choice(choice, kind uint32, values ...[]uint32) {
	mark := w.open(typeChoice, choice, 0, uint32(4*len(values[0])), kind)
	for _, v := range values {
		w.u32(v...)
	}
	w.close(mark)
}

// dict writes the number of the pairs and each key and value, without a struct.
func (w *builder) dict(pairs [][2]string) {
	w.int(uint32(len(pairs)))
	for _, p := range pairs {
		w.string(p[0])
		w.string(p[1])
	}
}

// maxDict is how many pairs a dictionary may have: MAX_DICT of PipeWire.
const maxDict = 1024

var errPOD = errors.New("a value of PipeWire's that is cut or is not of its type")

// pod is a POD that was read. Its body is part of the message.
type pod struct {
	kind uint32
	body []byte
}

// reader reads PODs one after another. After one that cannot be read, err is set and
// everything reads as zero.
type reader struct {
	b   []byte
	err error
}

func (r *reader) fail() { r.b, r.err = nil, errPOD }

// words takes n words that are not in a POD.
func (r *reader) words(n int) []uint32 {
	v := make([]uint32, n)
	if len(r.b) < 4*n {
		r.fail()
		return v
	}
	for i := range v {
		v[i] = order.Uint32(r.b[4*i:])
	}
	r.b = r.b[4*n:]
	return v
}

func (r *reader) pod() pod {
	if len(r.b) < 8 {
		r.fail()
		return pod{}
	}
	size, kind := order.Uint32(r.b), order.Uint32(r.b[4:])
	rest := r.b[8:]
	if uint64(size) > uint64(len(rest)) {
		r.fail()
		return pod{}
	}
	p := pod{kind, rest[:size:size]}
	r.b = rest[min((int(size)+7)&^7, len(rest)):]
	return p
}

// value takes a POD of a type and with a body of at least n bytes.
func (r *reader) value(kind uint32, n int) []byte {
	p := r.pod()
	if r.err == nil && (p.kind != kind || len(p.body) < n) {
		r.fail()
	}
	if r.err != nil {
		return make([]byte, n)
	}
	return p.body
}

func (r *reader) int() uint32 { return order.Uint32(r.value(typeInt, 4)) }
func (r *reader) id() uint32  { return order.Uint32(r.value(typeID, 4)) }
func (r *reader) long() uint64 {
	return order.Uint64(r.value(typeLong, 8))
}

// fd is the index of a descriptor in its message, or -1.
func (r *reader) fd() int64 { return int64(order.Uint64(r.value(typeFd, 8))) }

// string is "" for none too.
func (r *reader) string() string {
	p := r.pod()
	if p.kind == typeNone {
		return ""
	}
	if n := len(p.body); p.kind != typeString || n == 0 || p.body[n-1] != 0 {
		r.fail()
		return ""
	}
	return string(p.body[:len(p.body)-1])
}

// inside reads what a struct has.
func (r *reader) inside() reader {
	b := r.value(typeStruct, 0)
	return reader{b, r.err}
}

// dict reads a struct with a dictionary.
func (r *reader) dict() map[string]string {
	in := r.inside()
	n := in.int()
	if n > maxDict {
		in.fail()
	}
	m := map[string]string{}
	for i := uint32(0); i < n && in.err == nil; i++ {
		k := in.string()
		m[k] = in.string()
	}
	if in.err != nil {
		r.fail()
	}
	return m
}

// object is a POD with properties.
type object struct {
	kind, id uint32
	props    map[uint32]pod
}

// object reads one. It has no kind if there is none.
func (r *reader) object() (o object) {
	p := r.pod()
	if r.err != nil || p.kind == typeNone {
		return object{}
	}
	in := reader{b: p.body}
	head := in.words(2)
	if p.kind != typeObject || in.err != nil {
		r.fail()
		return object{}
	}
	o = object{head[0], head[1], map[uint32]pod{}}
	for len(in.b) > 0 {
		key := in.words(2)[0]
		v := in.pod()
		if in.err != nil {
			r.fail()
			return object{}
		}
		o.props[key] = v
	}
	return o
}

// values are those that a property may have, the default one first, each of n words. A
// range is not listed: its choice says it. There are none if the property is missing or
// of another type.
func (o object) values(key, kind uint32, n int) (choice uint32, list [][]uint32) {
	p := o.props[key]
	if p.kind != typeChoice {
		if p.kind != kind || len(p.body) < 4*n {
			return choiceNone, nil
		}
		in := reader{b: p.body}
		return choiceNone, [][]uint32{in.words(n)}
	}
	in := reader{b: p.body}
	head := in.words(4) // the choice, its flags, and the size and the type of each value
	size := int(min(head[2], uint32(len(p.body))))
	if in.err != nil || head[3] != kind || size < 4*n {
		return choiceNone, nil
	}
	for b := in.b; len(b) >= size; b = b[size:] {
		in := reader{b: b}
		list = append(list, in.words(n))
	}
	return head[0], list
}

// one is the value of a property, or its default one.
func (o object) one(key, kind uint32, n int) ([]uint32, bool) {
	_, list := o.values(key, kind, n)
	if len(list) == 0 {
		return make([]uint32, n), false
	}
	return list[0], true
}

// listed returns the values of a choice that says each of them.
func listed(choice uint32, list [][]uint32) [][]uint32 {
	if choice == choiceEnum && len(list) > 1 {
		return list[1:] // the first is the default one, again
	}
	return list[:min(1, len(list))]
}
