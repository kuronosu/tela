//go:build !telagpu && !js

package main

import "github.com/kuronosu/tela/internal/core"

func renderer(*core.Host) string { return "CPU" }
