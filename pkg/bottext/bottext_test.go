package bottext

import (
	"strings"
	"testing"
)

func TestNormalizeAndSupport(t *testing.T) {
	cases := map[string]string{
		"":        "zh",
		"zh-CN":   "zh",
		"en-US":   "en",
		"pt-br":   "pt-BR",
		"bn_IN":   "bn-IN",
		"cs-CZ":   "cs",
		"unknown": "zh",
	}
	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q", input, got, want)
		}
	}
	if IsSupported("klingon") {
		t.Fatal("IsSupported should reject unknown language")
	}
	if !IsSupported("") || !IsSupported("zh") || !IsSupported("pt-BR") {
		t.Fatal("IsSupported rejected a supported language")
	}
}

func TestCatalogsHaveSameKeys(t *testing.T) {
	base := catalogs["zh"]
	if len(base) == 0 {
		t.Fatal("zh catalog is empty")
	}
	for _, language := range SupportedLanguages {
		catalog := catalogs[language]
		if len(catalog) != len(base) {
			t.Fatalf("%s has %d keys, want %d", language, len(catalog), len(base))
		}
		for key := range base {
			if strings.TrimSpace(catalog[key]) == "" {
				t.Fatalf("%s missing key %q", language, key)
			}
		}
	}
}

func TestFormattingFallback(t *testing.T) {
	if got := T("nope", "unknown.option", "x", "/y"); !strings.Contains(got, "x") || !strings.Contains(got, "/y") {
		t.Fatalf("fallback formatting = %q", got)
	}
	if got := T("en", "missing.key"); got != "missing.key" {
		t.Fatalf("missing key = %q", got)
	}
	if got := CommandDescription("zh", "session", "fallback"); got == "" || got == "fallback" {
		t.Fatalf("localized command description = %q", got)
	}
}
