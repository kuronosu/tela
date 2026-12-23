package webshell

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFill(t *testing.T) {
	b, err := Plain.Fill(Screen{Lang: "es", Dir: "rtl", Head: "<title>x</title>", Root: ` class="r"`, Body: "<p>hi</p>", DarkRoot: ` class="d"`, DarkBody: "<p>dark</p>",
		Data: []byte(`["</script><script>alert(1)</script><!--"]`)})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`<html lang="es" dir="rtl">`, `<title>x</title>`, `<body class="r"><p>hi</p>`, `<template id="tela-dark"><div id="tela-ahead" class="d"><p>dark</p></div></template>`} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "tela:") || strings.Contains(s, "data-tela") || strings.Contains(s, "<script>alert") || strings.Count(s, "</script>") != 2 {
		t.Errorf("the page is\n%s", s)
	}
	if b, _ := Plain.Fill(Screen{}); strings.Contains(string(b), "lang") || strings.Contains(string(b), "script") {
		t.Errorf("an empty page is\n%s", b)
	}
	for _, lang := range []string{`en"onload="x`, "a b", "<"} {
		if _, err := Plain.Fill(Screen{Lang: lang}); err == nil {
			t.Errorf("the language %q is taken", lang)
		}
	}
	if _, err := Parse("<html><body></body></html>"); err == nil {
		t.Error("a page without marks is a template")
	}
	// The marks in what a user wrote are text.
	if b, _ := Plain.Fill(Screen{Head: MarkBody, Body: MarkEnd + MarkHead}); strings.Count(string(b), "tela:") != 3 {
		t.Errorf("marks in the content were replaced:\n%s", b)
	}
}

func TestEscape(t *testing.T) {
	for _, s := range []string{"", "plain", "</script>", "<!--<script>", "a\u2028b\u2029c", "\u2027\u202a", "\xe2\x80", "é\U0001F600<", "\\u003c"} {
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(map[string]string{s: s}); err != nil {
			t.Fatal(err)
		}
		// These it escapes anyway.
		in := []byte(strings.NewReplacer(`\u2028`, "\u2028", `\u2029`, "\u2029").Replace(buf.String()))
		var before, after map[string]string
		out := Escape([]byte("x"), in)[1:]
		if strings.ContainsAny(string(out), "<\u2028\u2029") {
			t.Errorf("%q gives %q", in, out)
		}
		if json.Unmarshal(in, &before) != nil || json.Unmarshal(out, &after) != nil {
			t.Fatalf("%q or %q is no JSON", in, out)
		}
		for k, v := range before {
			if after[k] != v {
				t.Errorf("%q became %q", in, out)
			}
		}
	}
}

func TestMatches(t *testing.T) {
	routes := []string{"/", "/notes/:id", "/notes/:id/edit", "/files/*", "/About"}
	for path, want := range map[string]bool{
		"": true, "/": true, "notes/3": true, "/notes/3/": true, "/notes": false, "/notes/3/edit": true, "/notes/3/x": false,
		"/files": true, "/files/a/b": true, "/about": true, "/abouts": false, "/x": false,
	} {
		if got := Matches(routes, path); got != want {
			t.Errorf("%q: %v", path, got)
		}
	}
	if Matches(nil, "/") {
		t.Error("no routes match")
	}
}
