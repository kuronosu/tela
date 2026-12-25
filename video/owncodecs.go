//go:build telacodecs

package video

// A program built with tela build -codecs has Tela's decoders, though its app
// imports none (ADR-422).
import _ "github.com/kuronosu/tela/video/codecs"
