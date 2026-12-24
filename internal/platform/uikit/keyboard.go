package uikit

import "github.com/kuronosu/tela/internal/platform"

// keyboardType is the UIKeyboardType of a field.
func keyboardType(p platform.TextPurpose) int {
	switch p {
	case platform.TextPurposeURL:
		return 3
	case platform.TextPurposePhone:
		return 5
	case platform.TextPurposeEmail:
		return 7
	case platform.TextPurposeNumber:
		return 8 // with a decimal separator
	}
	return 0
}
