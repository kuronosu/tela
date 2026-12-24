package cocoa

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestShareError(t *testing.T) {
	if err := shareError(cocoaErrorDomain, nsUserCancelledError, "canceled"); err != nil {
		t.Errorf("NSUserCancelledError = %v, want nil", err)
	}
	for _, domain := range []string{cocoaErrorDomain, posixErrorDomain} {
		if err := shareError(domain, 1, "it failed"); err == nil {
			t.Errorf("%s 1 = nil, want an error", domain)
		}
	}
	if err := shareError(posixErrorDomain, nsUserCancelledError, "it failed"); err == nil {
		t.Error("the code of another domain = nil, want an error")
	}
}

func TestShareTexts(t *testing.T) {
	for _, c := range []struct {
		s    platform.Share
		want []string
	}{
		{platform.Share{Title: "a"}, []string{"a"}},
		{platform.Share{Title: "a", Text: "b"}, []string{"b"}},
		{platform.Share{Title: "a", URL: "https://telaui.dev"}, nil},
		{platform.Share{Title: "a", Files: []string{"/f"}}, nil},
		{platform.Share{Text: "b", URL: "https://telaui.dev", Files: []string{"/f"}}, []string{"b"}},
	} {
		if got := shareTexts(c.s); !slices.Equal(got, c.want) {
			t.Errorf("shareTexts(%+v) = %q, want %q", c.s, got, c.want)
		}
	}
}
