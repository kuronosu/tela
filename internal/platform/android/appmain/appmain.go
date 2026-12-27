//go:build android

// Package appmain calls the app's main, which the runtime does not do in a
// library. It is apart from the backend because a package with cgo bindings
// cannot have an assembly file, which a function without a body needs.
package appmain

import _ "unsafe" // go:linkname

// Main is the main function of the program.
//
//go:linkname Main main.main
func Main()
