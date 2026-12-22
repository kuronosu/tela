// This module exists only to keep the test data out of the module zip that
// go get downloads (ADR-348). It holds no Go package; the tests read the files
// by path.
module github.com/kuronosu/tela/internal/platform/internal/xkb/testdata

go 1.27
