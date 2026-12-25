// Package webpad reads the gamepads of a browser (ADR-407), over the Gamepad
// API, through syscall/js alone. Outside a browser it holds only what its tests
// need.
//
// A browser shows no pad to a page until the user presses a button of one with
// the page in view, and none at all to a page whose permissions policy refuses
// "gamepad" or, in Firefox, that is not on https or localhost. Only the pads
// that it knows ("standard" mapping) are told: the buttons of the others have
// no place.
package webpad

import "strings"

// userName is the name for the user in the id of a Gamepad, which each browser
// writes in its way:
//
//	Chromium  Xbox 360 Controller (STANDARD GAMEPAD Vendor: 045e Product: 028e)
//	Firefox   045e-028e-Microsoft X-Box 360 pad
//	Safari    Xbox Wireless Controller Extended Gamepad
func userName(id string) string {
	name := id
	if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") &&
		(strings.Contains(name[i:], "STANDARD GAMEPAD") || strings.Contains(name[i:], "Vendor: ")) {
		name = name[:i]
	}
	if p := strings.SplitN(name, "-", 3); len(p) == 3 && isHex(p[0]) && isHex(p[1]) {
		name = p[2]
	}
	name = strings.TrimSpace(strings.TrimSuffix(name, " Extended Gamepad"))
	if name == "" {
		return id
	}
	return name
}

// isHex reports whether s is a vendor's or a product's number.
func isHex(s string) bool {
	return s != "" && len(s) <= 4 && strings.Trim(strings.ToLower(s), "0123456789abcdef") == ""
}
