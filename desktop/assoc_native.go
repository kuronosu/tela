//go:build !js

package desktop

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

func nativeAssociations() platform.Associations { return assoc.Native() }
