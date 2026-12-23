//go:build !js

package inter

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/fonts/inter"
)

var font = tela.FontData(asset.Family, asset.Upright, asset.Italic)
