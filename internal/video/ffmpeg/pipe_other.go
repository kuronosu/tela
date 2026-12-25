//go:build !linux

package ffmpeg

import "io"

func widen(io.Reader) {}

func unread(io.Writer) int { return 0 }
