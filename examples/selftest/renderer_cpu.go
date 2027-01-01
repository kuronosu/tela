//go:build !js && (telacpu || !(amd64 || arm64) || !(linux || windows || ios))

package main

import "github.com/kuronosu/tela/internal/core"

func renderer(*core.Host) string { return "CPU" }
