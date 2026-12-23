//go:build !js

package sourceserif

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
)

var font = tela.FontData(asset.Family, asset.Upright, asset.Italic)
