//go:build !js

package notoarabic

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/fonts/notosansarabic"
)

var font = tela.FontData(asset.Family, asset.Data)
