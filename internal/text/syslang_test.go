package text

import (
	"slices"
	"testing"
)

func TestMacLanguages(t *testing.T) {
	tests := []struct {
		name   string
		env    map[string]string
		system []string
		want   []string
	}{
		{"opened from the Finder", nil,
			[]string{"es-419", "zh-Hans-CN", "en-US"}, []string{"es-419", "zh-Hans-CN", "en-US"}},
		{"locale identifier", nil, []string{"es_US@rg=cozzzz"}, []string{"es-US"}},
		{"identifier with a script", nil, []string{"zh-Hans_CN"}, []string{"zh-Hans-CN"}},
		{"the system says nothing", map[string]string{"LANG": "es_ES.UTF-8"}, nil, nil},
		{"empty entries", nil, []string{"", "C", "fr"}, []string{"fr"}},
		{"macOS over LANG", map[string]string{"LANG": "en_US.UTF-8"}, []string{"es-CO"}, []string{"es-CO"}},
		{"LC_CTYPE is not a language", map[string]string{"LC_CTYPE": "UTF-8"}, []string{"es-CO"}, []string{"es-CO"}},
		{"LC_ALL over macOS", map[string]string{"LC_ALL": "fr_FR.UTF-8"}, []string{"es-CO"}, nil},
		{"LC_MESSAGES over macOS", map[string]string{"LC_MESSAGES": "fr_FR.UTF-8"}, []string{"es-CO"}, nil},
		{"LC_ALL=C over macOS", map[string]string{"LC_ALL": "C"}, []string{"es-CO"}, nil},
	}
	for _, tc := range tests {
		got := macLanguages(func(k string) string { return tc.env[k] }, func() []string { return tc.system })
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
