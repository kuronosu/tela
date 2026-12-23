//go:build !wasm

package fmath

// Min, Max, Min32 and Max32 are the builtins min and max of two numbers, for
// the code that calls them thousands of times a frame: where the compiler has
// no instructions for them they are inlined comparisons (minmax_wasm.go).

func Min(a, b float64) float64   { return min(a, b) }
func Max(a, b float64) float64   { return max(a, b) }
func Min32(a, b float32) float32 { return min(a, b) }
func Max32(a, b float32) float32 { return max(a, b) }
