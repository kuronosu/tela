// Package worklet holds the JavaScript half of the browser's audio driver
// (webaudio, ADR-421), apart from it so that what builds a site has the script
// without the driver, and a program for a browser the driver without the
// script: an AudioWorklet takes its code from an address only.
package worklet

import _ "embed"

// Global is the variable of the page with the address of Script, from the
// page's base. A page without it plays without a worklet.
const Global = "telaWorklet"

// Script is the script. It is written for webdist's tightJS.
//
//go:embed worklet.js
var Script []byte
