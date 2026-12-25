package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/kuronosu/tela/update"
)

// tela update manifest rewrites a manifest that a later version of Tela, or
// the publisher, may have given fields this one does not know. They are kept:
// clients ignore what they do not know, and one that does know would miss it.

// keepUnknown returns written, the manifest as Encode wrote it, with the fields
// of before, the manifest it was made from, that update.Manifest does not have.
// They come after the known ones of the same object, in their order.
//
// What was replaced loses them, since they were about the old content: the
// file of an artifact, which its hash tells, and the end of support when
// newEndOfSupport.
func keepUnknown(written, before []byte, newEndOfSupport bool) ([]byte, error) {
	patches := mergeArray(mergeObject(reflect.TypeFor[update.Patch](), nil), func(p update.Patch) string {
		return p.Kind + " " + p.From + " " + strings.ToLower(p.SHA256)
	})
	artifacts := mergeArray(mergeObject(reflect.TypeFor[update.Artifact](), map[string]mergeFunc{"patches": patches}), func(a update.Artifact) string {
		return a.OS + "/" + a.Arch + "/" + a.Format + " " + strings.ToLower(a.SHA256)
	})
	releases := mergeArray(mergeObject(reflect.TypeFor[update.Release](), map[string]mergeFunc{"artifacts": artifacts}), func(r update.Release) string {
		return r.Version
	})
	fields := map[string]mergeFunc{"channels": mergeObject(nil, map[string]mergeFunc{"": releases})}
	if !newEndOfSupport {
		fields["endOfSupport"] = mergeObject(reflect.TypeFor[update.EndOfSupport](), nil)
	}
	out, err := mergeObject(reflect.TypeFor[update.Manifest](), fields)(written, before)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out, "", "  "); err != nil {
		return nil, err
	}
	return append(bytes.TrimRight(buf.Bytes(), "\n"), '\n'), nil
}

// mergeFunc returns the JSON value written with what only before has.
type mergeFunc func(written, before json.RawMessage) (json.RawMessage, error)

// member is a member of a JSON object.
type member struct {
	key   string
	value json.RawMessage
}

// mergeObject merges objects: the members of before that are no field of the
// struct as are added, and those both have go through sub, by key ("" is any).
// Without as nothing is added.
func mergeObject(as reflect.Type, sub map[string]mergeFunc) mergeFunc {
	return func(written, before json.RawMessage) (json.RawMessage, error) {
		ws, err := members(written)
		if err != nil {
			return nil, err
		}
		bs, err := members(before)
		if err != nil {
			return nil, err
		}
		for i := range ws {
			f := sub[ws[i].key]
			if f == nil {
				f = sub[""]
			}
			if f == nil {
				continue
			}
			for _, b := range bs {
				if b.key != ws[i].key && (as == nil || !strings.EqualFold(b.key, ws[i].key)) {
					continue
				}
				if ws[i].value, err = f(ws[i].value, b.value); err != nil {
					return nil, err
				}
				break
			}
		}
		if as != nil {
			for _, b := range bs {
				if !hasField(as, b.key) {
					ws = append(ws, b)
				}
			}
		}
		return object(ws)
	}
}

// mergeArray merges arrays of objects, each with the one of before that has
// the same key.
func mergeArray[T any](one mergeFunc, key func(T) string) mergeFunc {
	return func(written, before json.RawMessage) (json.RawMessage, error) {
		var ws, bs []json.RawMessage
		if err := json.Unmarshal(written, &ws); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(before, &bs); err != nil {
			return nil, err
		}
		if len(ws) == 0 {
			return written, nil
		}
		keyOf := func(raw json.RawMessage) (string, error) {
			var v T
			err := json.Unmarshal(raw, &v)
			return key(v), err
		}
		by := map[string][]json.RawMessage{}
		for _, b := range bs {
			k, err := keyOf(b)
			if err != nil {
				return nil, err
			}
			by[k] = append(by[k], b)
		}
		for i, w := range ws {
			k, err := keyOf(w)
			if err != nil {
				return nil, err
			}
			if same := by[k]; len(same) > 0 {
				by[k] = same[1:]
				if ws[i], err = one(w, same[0]); err != nil {
					return nil, err
				}
			}
		}
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, w := range ws {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(w)
		}
		buf.WriteByte(']')
		return buf.Bytes(), nil
	}
}

// hasField reports whether a member named key is a field of the struct as, as
// encoding/json matches them: in any case.
func hasField(as reflect.Type, key string) bool {
	for i := range as.NumField() {
		name, _, _ := strings.Cut(as.Field(i).Tag.Get("json"), ",")
		if strings.EqualFold(name, key) {
			return true
		}
	}
	return false
}

// members returns the members of a JSON object in their order, none for null.
func members(raw json.RawMessage) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	t, err := dec.Token()
	if err != nil || t == nil {
		return nil, err
	}
	if t != json.Delim('{') {
		return nil, fmt.Errorf("a %v where an object goes", t)
	}
	var ms []member
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		m := member{key: k.(string)}
		if err := dec.Decode(&m.value); err != nil {
			return nil, err
		}
		ms = append(ms, m)
	}
	return ms, nil
}

// object returns the JSON object of ms.
func object(ms []member) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	buf.WriteByte('{')
	for i, m := range ms {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := enc.Encode(m.key); err != nil {
			return nil, err
		}
		buf.WriteByte(':')
		buf.Write(m.value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
