package gpu

// sortFunc sorts s by less, like slices.SortFunc, in a tenth of its code: a
// program for a browser (webgpu_js.go) downloads 11 KB for each type that one
// sorts. It is a shell sort, as fast for the lists of this package, which are
// short or nearly sorted. Elements that are equal keep no order, and nothing
// here depends on it.
func sortFunc[T any](s []T, less func(a, b *T) bool) {
	gap := 1
	for gap < len(s)/3 {
		gap = 3*gap + 1
	}
	for ; gap > 0; gap /= 3 {
		for i := gap; i < len(s); i++ {
			if !less(&s[i], &s[i-gap]) {
				continue
			}
			v, j := s[i], i
			for ; j >= gap && less(&v, &s[j-gap]); j -= gap {
				s[j] = s[j-gap]
			}
			s[j] = v
		}
	}
}
