package uikit

import "github.com/kuronosu/tela/internal/platform"

// traits is how the keyboard of a field is (UITextInputTraits).
type traits struct {
	keyboard int // UIKeyboardType
	enter    int // UIReturnKeyType
	capitals int // UITextAutocapitalizationType
	// plain: a text of no language, which the keyboard must not correct, nor
	// change its quotes and dashes.
	plain  bool
	secret bool
	// content is the name of a UITextContentType, for what the system may
	// offer to fill in, or "".
	content string
}

func traitsOf(st platform.TextInputState) traits {
	const enter, search, done = 0, 6, 9
	const none, sentences = 0, 2
	t := traits{enter: done, capitals: none, plain: true}
	switch st.Purpose {
	case platform.TextPurposeNormal:
		t.capitals, t.plain = sentences, false
	case platform.TextPurposeSearch:
		t.enter, t.plain = search, false
	case platform.TextPurposePassword:
		t.secret, t.content = true, "UITextContentTypePassword"
	case platform.TextPurposeURL:
		t.keyboard, t.content = 3, "UITextContentTypeURL"
	case platform.TextPurposePhone:
		t.keyboard, t.content = 5, "UITextContentTypeTelephoneNumber"
	case platform.TextPurposeEmail:
		t.keyboard, t.content = 7, "UITextContentTypeEmailAddress"
	case platform.TextPurposeNumber:
		t.keyboard = 8 // with a decimal separator
	}
	if st.Multiline {
		t.enter = enter
	}
	return t
}
