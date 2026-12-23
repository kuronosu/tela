//go:build !js

package main

// boardLink returns the link of a board, "" when it has none.
func boardLink(id string) string {
	if server == "" {
		return ""
	}
	return server + "/b/" + id
}

// holdPage is for a browser.
func holdPage(func(delta float64, at pt)) (stop func()) { return nil }
