package cocoa

import "strconv"

// badgeLabel returns the text of a badge with n, "" for none. The Dock shows it
// as it is, so a large number is shortened here, as browsers do.
func badgeLabel(n int) string {
	switch {
	case n <= 0:
		return ""
	case n > 99:
		return "99+"
	}
	return strconv.Itoa(n)
}
