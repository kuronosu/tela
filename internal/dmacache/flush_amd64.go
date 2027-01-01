//go:build linux

package dmacache

// canFlush: the processor has CLFLUSHOPT, as every one with an affected GPU.
// CLFLUSH, which they all have, takes 21 ms for a frame of 1920x1080 on a
// Core Ultra 5 125H, where CLFLUSHOPT takes 0.35.
var canFlush = hasCLFLUSHOPT()

// hasCLFLUSHOPT asks CPUID: leaf 7, bit 23 of EBX.
func hasCLFLUSHOPT() bool

// flush is Flush for a mem that is not empty.
//
//go:noescape
func flush(mem []byte)
