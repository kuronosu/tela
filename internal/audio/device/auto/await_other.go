//go:build !linux

package auto

func await(func()) (stop func()) { return nil }
