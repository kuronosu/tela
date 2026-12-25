package platformtest

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// BenchmarkAccessNotchApply applies a wheel notch over a list of 8,600 nodes
// to the tree that every bridge has. Each bridge has a BenchmarkAccessNotch of
// the rest.
func BenchmarkAccessNotchApply(b *testing.B) {
	l := NewAccessList(1428)
	first := l.First()
	tree, _, err := (*platform.AccessTree)(nil).Apply(&first)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	nodes := 0
	for b.Loop() {
		b.StopTimer()
		u := l.Notch()
		nodes = len(u.Nodes)
		b.StartTimer()
		tree, _, _ = tree.Apply(&u)
	}
	b.ReportMetric(float64(nodes), "nodes/op")
}
