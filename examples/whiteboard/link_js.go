package main

import (
	"strings"
	"syscall/js"
)

// boardLink returns the link of a board, "" when it has none.
func boardLink(id string) string {
	root, _, _ := strings.Cut(js.Global().Get("location").Get("href").String(), "/b/")
	return root + "/b/" + id
}
