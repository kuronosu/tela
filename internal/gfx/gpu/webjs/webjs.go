// Package webjs holds the JavaScript half of the browser's GPU device
// (gpu/webgpu_js.go, ADR-354), apart from it so that a server can name the
// script in a page's Content-Security-Policy without linking the renderer.
package webjs

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
)

//go:embed webgpu.js
var source string

// Name is the global that Script sets.
const Name = "telaGPU"

// Script returns the program that the app puts in a script element of its
// page, since a page's policy lets no string be run otherwise.
func Script() string { return "globalThis." + Name + " = " + source }

// Policy returns the source of a script-src directive that allows Script.
func Policy() string {
	sum := sha256.Sum256([]byte(Script()))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}
