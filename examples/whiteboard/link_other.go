//go:build !js

package main

// boardLink returns the link of a board, "" when it has none.
func boardLink(id string) string {
	if server == "" {
		return ""
	}
	return server + "/b/" + id
}
