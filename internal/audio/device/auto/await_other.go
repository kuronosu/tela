//go:build !linux || android

package auto

func await(func()) (stop func()) { return nil }
