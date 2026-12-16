package pdf

import (
	"hash/fnv"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// documentDigest hashes the document of every scene of the shared suite
// and of the card, one page each, with text (FontA's cubic outlines
// become quadratics) and raster fallbacks.
func documentDigest(t *testing.T) uint64 {
	var pages []Page
	for _, s := range append(gfxtest.Scenes(), cardScene) {
		pages = append(pages, scenePage(s))
	}
	h := fnv.New64a()
	h.Write(writeDoc(t, Options{Title: "Scenes", RasterDPI: 96}, pages...))
	return h.Sum64()
}

// wantDocumentDigest is documentDigest recorded on amd64 (GOAMD64=v1).
// Every architecture must reproduce it (ADR-027, ADR-041); check with
//
//	GOARCH=arm64 go test -exec qemu-aarch64-static -run Deterministic ./internal/gfx/pdf
//
// A change of the Writer's output changes it: record the new value after
// looking at the documents (the viewer test).
const wantDocumentDigest uint64 = 0xc10d8335d873ceaf

func TestDocumentDeterministic(t *testing.T) {
	if got := documentDigest(t); got != wantDocumentDigest {
		t.Errorf("documentDigest = %#x, want %#x (the same on every architecture)", got, wantDocumentDigest)
	}
}
