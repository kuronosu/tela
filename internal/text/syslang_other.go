//go:build ios || (!windows && !js && !darwin)

package text

// platformLanguage has no operating-system source outside Windows, macOS and
// the browser: the language comes from the environment (syslang.go).
func platformLanguage() string { return "" }
