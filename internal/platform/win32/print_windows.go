//go:build windows

package win32

import "github.com/kuronosu/tela/internal/platform"

// Print is not implemented yet.
func (d desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	return platform.UnsupportedDesktop{}.Print(job, done)
}
