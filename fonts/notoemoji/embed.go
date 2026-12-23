//go:build !js

package notoemoji

import (
	"github.com/kuronosu/tela"
	asset "github.com/kuronosu/tela/internal/assets/fonts/notocoloremoji"
)

var font = tela.FontData(asset.Family, asset.Data)
