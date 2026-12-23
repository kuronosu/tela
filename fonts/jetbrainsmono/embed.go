//go:build !js

package jetbrainsmono

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/fonts/jetbrainsmono"
)

var font = tela.FontData(asset.Family, asset.Upright, asset.Italic)
