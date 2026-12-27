//go:build ios && cgobindings

package text

import "github.com/kuronosu/tela/internal/darwin"

func init() {
	useSystemGlyphs(func(file string, index int) systemGlyphs {
		if f, err := darwin.OpenGlyphs(file, index); err == nil {
			return f
		}
		return nil
	})
}
