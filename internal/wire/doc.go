// Package wire encodes the values that package web sends between a client and
// a server, as JSON (ADR-351).
//
// It is not encoding/json because of what that costs a program for the browser:
// 258 KB compressed, 6% of the smallest Tela app, where this is 60 KB, a third of
// it for reading a time.Time.
// The text is the JSON that encoding/json writes for the same value, with the
// same struct tags (name, "-", omitempty, omitzero), embedding rules, base64 for
// []byte, and MarshalJSON, MarshalText and their inverses; the tests compare the
// two. It differs where a value would not come back:
//
//   - NaN and the infinities are the strings "NaN", "Infinity" and "-Infinity";
//   - the option "string" of a tag is ignored: both ends read the plain value;
//   - a method on a pointer (MarshalJSON, MarshalText) is called for a value
//     that is not addressable too;
//   - field names match exactly, not regardless of case;
//   - '<' is written as \u003c, so that the text can go in a script element, and
//     '>' and '&' are left alone.
//
// [Check] says whether a type can cross at all, before there is a value, and
// [Lost] what a value holds that does not. It imports nothing from Tela.
package wire
