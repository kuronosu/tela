package fmath

// For WebAssembly the compiler (Go 1.27) makes a call to the runtime of each
// min and max of floats, though it has instructions for them. The builtins
// remain for what comparisons do not tell: zeros of two signs, and NaN.

func Min(a, b float64) float64 {
	if a < b {
		return a
	}
	if b < a || a == b && a != 0 {
		return b
	}
	return min(a, b)
}

func Max(a, b float64) float64 {
	if a > b {
		return a
	}
	if b > a || a == b && a != 0 {
		return b
	}
	return max(a, b)
}

func Min32(a, b float32) float32 {
	if a < b {
		return a
	}
	if b < a || a == b && a != 0 {
		return b
	}
	return min(a, b)
}

func Max32(a, b float32) float32 {
	if a > b {
		return a
	}
	if b > a || a == b && a != 0 {
		return b
	}
	return max(a, b)
}
