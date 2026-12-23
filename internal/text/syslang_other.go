//go:build !windows && !js

package text

// platformLanguage has no operating-system source outside Windows and the browser: the
// language comes from the environment (syslang.go).
func platformLanguage() string { return "" }
