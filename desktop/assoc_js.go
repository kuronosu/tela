package desktop

import "github.com/kuronosu/tela/internal/platform"

// nativeAssociations: a page registers nothing with the system, and package
// assoc would bring a MIME table and SHA-1 to every program.
func nativeAssociations() platform.Associations { return platform.UnsupportedAssociations{} }
