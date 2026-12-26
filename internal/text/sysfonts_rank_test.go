package text

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/go-text/typesetting/language"
)

// defReq is the fallback request of a regular-weight query in the
// collection's default language.
func defReq(s *systemFonts) fbRequest { return fbRequest{weight: 400, prefs: s.prefs} }

// win11CJK reproduces the CJK fonts of a Windows 11 machine where the user
// installed a static Thin weight of Noto Sans JP (its family name is "Noto
// Sans JP Thin"): the narrowest family that has kana and the common kanji,
// so it drew the kana and Japanese kanji of a paragraph at weight 100 while
// Microsoft YaHei drew its Simplified Chinese characters (the owner's VM;
// TestSystemFontsLive failed there).
func win11CJK() []sysEntry {
	kana := runeRange(0x3041, 0x3096) + runeRange(0x30A1, 0x30FA) + "ー、。「」"
	latin := runeRange(0x20, 0x7E)
	// Common ideographs every CJK family has, so that each covers part of
	// the sample scriptFamilies probes.
	jis := runeRange(0x7000, 0x7AFF) + "日本語文章漢字単語間空白入行折返種類禁則処理考必要句読点閉括弧頭来基本的決世界"
	simplified := "中文简体们说这是一个句子"
	hangul := runeRange(0xAC00, 0xAC40)
	var es []sysEntry
	add := func(name string, runes string, weights ...float32) {
		for _, w := range weights {
			es = append(es, entry(name, StyleNormal, w, runes))
		}
	}
	add("notosansjpthin", latin+kana+jis, 100)
	add("yugothic", latin+kana+jis+"体是一个子", 300, 400, 500, 700)
	add("msgothic", latin+kana+jis, 400)
	add("microsoftyahei", latin+kana+jis+simplified+"体国", 300, 400, 700)
	add("simsun", latin+kana+jis+simplified+"体国", 400)
	add("microsoftjhenghei", latin+jis+"體國", 300, 400, 700)
	add("malgungothic", latin+hangul+"日本", 300, 400, 700)
	add("segoeui", latin, 300, 400, 600, 700)
	return es
}

// testCandidates returns the candidates of a query with no registered
// font, over the system fonts s.
func testCandidates(s *systemFonts, q Query) *candidates {
	c := NewCollection()
	return &candidates{c: c, q: q, sys: s, seen: map[string]bool{}, scripts: map[language.Script][]*famSlot{}}
}

func TestSystemFallbackWeight(t *testing.T) {
	s := synthetic("", win11CJK()...)
	for _, c := range []struct {
		cluster string
		weight  float32
		want    string
	}{
		// A family installed only in Thin loses to one with a Regular, for
		// kana and kanji alike.
		{"の", 400, "msgothic"},
		{"日", 400, "msgothic"},
		// For bold text a family with a Bold wins.
		{"の", 700, "yugothic"},
		{"日", 700, "yugothic"},
		// Thin text takes the Thin family.
		{"の", 100, "notosansjpthin"},
		// Simplified-only characters: a Chinese family with the weight.
		{"们", 400, "microsoftyahei"},
	} {
		got := s.fallbackFamilies([]rune(c.cluster), language.LookupScript([]rune(c.cluster)[0]), fbRequest{weight: c.weight, prefs: s.prefs})
		if len(got) == 0 || got[0] != c.want {
			t.Errorf("%q at %g: %v, want %s first", c.cluster, c.weight, got, c.want)
		}
	}
}

func TestSystemParagraphPick(t *testing.T) {
	s := synthetic("", win11CJK()...)
	pick := func(text string, weight float32, lang string) string {
		rs := []rune(text)
		scripts := make([]language.Script, len(rs))
		resolveScripts(rs, scripts)
		cs := testCandidates(s, Query{Weight: weight, Lang: lang})
		scope := &paraScope{runes: rs, scripts: scripts, cands: func(int) *candidates { return cs }}
		return scope.pick(cs, language.Han, cs.sysRequest())
	}
	for _, c := range []struct {
		text   string
		weight float32
		lang   string
		want   string
	}{
		// This paragraph has more kana than characters
		// that Yu Gothic lacks. With as many it is Microsoft YaHei, which has
		// every one, kana included (never Noto Sans JP Thin for the Japanese).
		{"日本語の文章、こんにちは世界。 中文简体字们说这是一个句子。 Mixed with Latin text.", 400, "", "yugothic"},
		// (The paragraph of TestSystemFontsLive.)
		{"日本語の文章。 中文简体字们说这是一个句子。 Mixed with Latin text.", 400, "", "microsoftyahei"},
		// In Japanese text the Chinese characters alone are another font's;
		// in Chinese text, all is Chinese, kana included.
		{"日本語の文章、こんにちは世界。 中文简体字们说这是一个句子。 Mixed with Latin text.", 400, "ja", "yugothic"},
		{"日本語の文章、こんにちは世界。 中文简体字们说这是一个句子。 Mixed with Latin text.", 700, "ja-JP", "yugothic"},
		{"日本語の文章、こんにちは世界。", 400, "zh-CN", "microsoftyahei"},
		// In another language kana say Japanese, unless as many characters
		// are only Chinese.
		{"これは简体の本です", 400, "en", "yugothic"},
		{"これは简体の本です", 400, "zh-CN", "microsoftyahei"},
		{"鲜の每日说这简体", 400, "es", "microsoftyahei"},
		// Text that is hardly in the characters of the language.
		{"们说这简日", 400, "ja", "microsoftyahei"},
		// Japanese alone: the first Japanese family with a Regular.
		{"日本語の文章、こんにちは世界。", 400, "", "msgothic"},
		{"日本語の文章、こんにちは世界。", 700, "", "yugothic"},
		// Chinese characters that MS Gothic lacks and Yu Gothic has: the
		// first Japanese family that covers them all.
		{"日本語の文章、こんにちは世界。体是一个子", 400, "", "yugothic"},
		// Latin only: nothing to pick for the CJK group.
		{"Latin text", 400, "ja", ""},
	} {
		if got := pick(c.text, c.weight, c.lang); got != c.want {
			t.Errorf("%q in %q at %g: picked %q, want %q", c.text, c.lang, c.weight, got, c.want)
		}
	}
}

// Kana take the family of the language's region (as in Chromium on Linux), also
// when a font of hentaigana, most of the script's characters, is installed.
func TestSystemParagraphPickKana(t *testing.T) {
	kana := runeRange(0x3041, 0x3096) + runeRange(0x30A1, 0x30FA)
	s := synthetic("",
		entry("notosanscjkjp", StyleNormal, 400, kana),
		entry("notosanscjkkr", StyleNormal, 400, kana),
		entry("notosanscjksc", StyleNormal, 400, kana),
		entry("notoserifhentaigana", StyleNormal, 400, runeRange(0x1B001, 0x1B11E)+runeRange(0x3041, 0x3046)),
	)
	for region, want := range map[string]string{"": "notosanscjkjp", "jp": "notosanscjkjp", "kr": "notosanscjkkr", "sc": "notosanscjksc"} {
		for _, text := range []string{"かな", "カナ", "かなカナ"} {
			if got := s.pickFamily([]rune(text), language.Han, fbRequest{weight: 400, prefs: regionsFrom(region), region: region}, Query{}); got != want {
				t.Errorf("%s in region %q: %s, want %s", text, region, got, want)
			}
		}
	}
}

// Hangul is Korean in any language: a family of all scripts that has a rare
// syllable draws only that one.
func TestSystemParagraphPickHangul(t *testing.T) {
	s := synthetic("",
		entry("malgungothic", StyleNormal, 400, runeRange(0xAC00, 0xC000)),
		entry("arialunicodems", StyleNormal, 400, runeRange(0xAC00, 0xD7A3)+"日本語"),
	)
	for _, region := range []string{"", "jp", "kr"} {
		if got := s.pickFamily([]rune("가나다힣"), language.Hangul, fbRequest{weight: 400, prefs: regionsFrom(region), region: region}, Query{}); got != "malgungothic" {
			t.Errorf("in region %q: %s, want Malgun Gothic", region, got)
		}
	}
}

// A family of the language's region that has only another weight does not go
// before one of another region that has every character.
func TestSystemParagraphPickWeight(t *testing.T) {
	var es []sysEntry
	for _, e := range win11CJK() {
		if e.family == "notosansjpthin" || e.family == "microsoftyahei" {
			es = append(es, e)
		}
	}
	s := synthetic("", es...)
	for w, want := range map[float32]string{400: "microsoftyahei", 100: "notosansjpthin"} {
		need := []rune("日本語の体国")
		if got := s.pickFamily(need, language.Han, fbRequest{weight: w, prefs: s.prefs, region: "jp"}, Query{Weight: w}); got != want {
			t.Errorf("at %g: %s, want %s", w, got, want)
		}
	}
}

func TestSystemRegionOf(t *testing.T) {
	for _, c := range []struct{ family, want string }{
		{"Noto Sans CJK JP", "jp"},
		{"Noto Sans JP Thin", "jp"},
		{"Noto Sans SC", "sc"},
		{"Source Han Serif KR Heavy", "kr"},
		{"PingFang HK", "hk"},
		{"Microsoft YaHei UI", "sc"},
		{"Microsoft JhengHei UI Light", "tc"},
		{"Yu Gothic UI Semibold", "jp"},
		{"Malgun Gothic", "kr"},
		{"MS PGothic", "jp"},
		{"Hiragino Sans GB", "sc"},
		{"Noto Sans Misc", ""},
		{"Noto Sans", ""},
		{"Segoe UI", ""},
		{"Fira Code Disc", ""},
	} {
		if got := regionOf(normalizeFamily(c.family)); got != c.want {
			t.Errorf("%s: region %q, want %q", c.family, got, c.want)
		}
	}
}

func TestSystemScriptRegion(t *testing.T) {
	// Kana are Japanese and Hangul Korean whatever the language; Han
	// follows the language.
	all := runeRange(0x3041, 0x3096) + runeRange(0xAC00, 0xAC40) + runeRange(0x4E00, 0x4FFF)
	for _, lang := range []string{"", "zh-Hans", "ja", "ko"} {
		s := synthetic(lang,
			entry("notosanscjkjp", StyleNormal, 400, all),
			entry("notosanscjkkr", StyleNormal, 400, all),
			entry("notosanscjksc", StyleNormal, 400, all),
		)
		for cluster, want := range map[string]string{"가": "notosanscjkkr", "の": "notosanscjkjp"} {
			if got := s.fallbackFamilies([]rune(cluster), language.LookupScript([]rune(cluster)[0]), defReq(s)); got[0] != want {
				t.Errorf("lang %q: %q in %v, want %s first", lang, cluster, got, want)
			}
		}
	}
}

func TestSystemRegionSupportsHan(t *testing.T) {
	// A Japanese family supports Han although it covers far less of it
	// than a Chinese family, so that it ranks among Han's families.
	han := runeRange(0x4E00, 0x9FFF)
	s := synthetic("ja",
		entry("microsoftyahei", StyleNormal, 400, han),
		entry("yugothic", StyleNormal, 400, han[:len([]rune(han))/8]),
		entry("somebigfont", StyleNormal, 400, han[:len([]rune(han))/8]),
	)
	got := s.scriptFamilies(language.Han, defReq(s))
	if !equalStrings(got, []string{"yugothic", "microsoftyahei"}) {
		t.Errorf("Han families in Japanese: %v", got)
	}
}

// A variable font whose default weight is Thin has the other weights of its
// axis: it ranks and matches with them.
func TestSystemVariableWeight(t *testing.T) {
	thin := func(data []byte) []byte {
		data = bytes.Clone(data)
		n := int(binary.BigEndian.Uint16(data[4:]))
		for i := range n {
			if rec := data[12+16*i:]; string(rec[:4]) == "OS/2" {
				binary.BigEndian.PutUint16(data[binary.BigEndian.Uint32(rec[8:])+4:], 100)
				return data
			}
		}
		t.Fatal("no OS/2 table")
		return nil
	}
	dir := fontDir(t, map[string][]byte{"arabic.ttf": thin(fontNotoSansArabic.data())})
	c := withSystemDir(t, interOnly(t), dir)
	s := c.sys
	s.ensureIndex()
	if len(s.entries) != 1 || s.entries[0].weight != 100 {
		t.Fatalf("index %+v, want one font at weight 100", s.entries)
	}
	name := s.entries[0].family
	// A static family of the same design tier with more characters loses to
	// it at every weight of the axis.
	static := entry("somesansarabic", StyleNormal, 400, "x")
	static.runes = s.entries[0].runes
	static.nRunes = s.entries[0].nRunes + 1
	s.byFamily[static.family] = []int{len(s.entries)}
	s.entries = append(s.entries, static)
	for _, w := range []float32{100, 400, 700} {
		got := s.fallbackFamilies([]rune("ب"), language.Arabic, fbRequest{weight: w, prefs: s.prefs})
		if len(got) != 2 || got[0] != name {
			t.Errorf("at %g: %v, want %s first", w, got, name)
		}
	}
	// Beside a static Bold of its family, a Medium is the variable font's.
	bold := static
	bold.family, bold.weight = name, 700
	s.entries = append(s.entries, bold)
	s.byFamily[name] = []int{2, 0}
	for w, want := range map[float32]int{500: 1, 700: 0, 100: 1} {
		if got := s.matchEntry(s.byFamily[name], Query{Weight: w}); got != want {
			t.Errorf("at %g: entry %d of the family, want %d", w, got, want)
		}
	}
}
