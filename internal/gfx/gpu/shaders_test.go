package gpu

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestShaderTwins holds each GLSL source and its WGSL port together: the
// same constants with the same values, and the same functions in the same
// order. That their statements agree is TestCompare's to tell, on a device
// of each.
func TestShaderTwins(t *testing.T) {
	comment := regexp.MustCompile(`//.*`)
	read := func(name string) string {
		b, err := os.ReadFile("shaders/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return comment.ReplaceAllString(string(b), "")
	}
	// WGSL's types are inferred, and it wants parentheses in 1 << 2 | 1.
	drop := strings.NewReplacer(" ", "", "\n", "", "\t", "", "(", "", ")", "")
	value := func(s string) string {
		return regexp.MustCompile(`\b(\d+)u\b`).ReplaceAllString(drop.Replace(s), "$1")
	}
	for _, name := range []string{"quad.vert", "quad.frag", "plain.frag", "filter.frag"} {
		glsl, wgsl := read(name), read(name+".wgsl")
		port := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^const (\w+)(?::\s*[\w<>]+)?\s*=\s*([^;]*);`).FindAllStringSubmatch(wgsl, -1) {
			port[m[1]] = value(m[2])
		}
		consts := regexp.MustCompile(`(?m)^const \w+ (\w+)\s*=\s*([^;]*);`).FindAllStringSubmatch(glsl, -1)
		for _, m := range consts {
			if got, ok := port[m[1]]; !ok || got != value(m[2]) {
				t.Errorf("%s: %s is %s, %q in the port", name, m[1], value(m[2]), got)
			}
		}
		var funcs, ports []string
		for _, m := range regexp.MustCompile(`(?m)^\w+ (\w+)\([^;{]*\)\s*\{`).FindAllStringSubmatch(glsl, -1) {
			funcs = append(funcs, m[1])
		}
		for _, m := range regexp.MustCompile(`(?m)^fn (\w+)\(`).FindAllStringSubmatch(wgsl, -1) {
			ports = append(ports, m[1])
		}
		if !slices.Equal(funcs, ports) {
			t.Errorf("%s: the functions are\n%v\nand in the port\n%v", name, funcs, ports)
		}
	}
}
