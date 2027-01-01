//go:build js || (!telacpu && (amd64 || arm64) && (windows || ios))

package core

// Dmabufs and render nodes exist on Linux only.

// dmabufs: the device imports dmabufs.
const dmabufs = false

func keepDmabuf(Dmabuf) (kept Dmabuf, ok bool) { return Dmabuf{}, false }

func closeDmabuf(Dmabuf) {}

func renderNode(uint32, uint32) string { return "" }
