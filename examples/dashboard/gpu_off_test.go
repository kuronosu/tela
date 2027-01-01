//go:build telacpu || !(amd64 || arm64) || !(linux || windows)

package main

// gpuStat is empty without the GPU backend (gpu_test.go).
type gpuStat struct{}
