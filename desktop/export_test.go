package desktop

import (
	"io"

	"github.com/kuronosu/tela"
)

// SetWritePDF makes Print write its PDF with f until restore is called.
func SetWritePDF(f func(*tela.Document, io.Writer) error) (restore func()) {
	old := writePDF
	writePDF = f
	return func() { writePDF = old }
}
