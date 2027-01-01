//go:build linux && !amd64

package dmacache

const canFlush = false

func flush([]byte) {}
