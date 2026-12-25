package service

import "testing"

func TestLanguageCodesResolve(t *testing.T) {
	// A missing explicit mapping must never turn into an omitted source field.
	codes := LanguageCodes{
		Source: map[string]string{"auto": "", "en": "EN", "zh-HANS": "ZH", "ja": "JA"},
		Target: map[string]string{"en": "EN-US", "zh-HANS": "ZH-HANS"},
	}
	for _, tc := range []struct {
		source, target, from, to string
		ok                       bool
	}{
		{"zh-HANS", "en", "ZH", "EN-US", true},
		{"en", "zh-HANS", "EN", "ZH-HANS", true},
		{"auto", "en", "", "EN-US", true},
		{"", "en", "", "EN-US", true},
		{"fr", "en", "", "", false},
		{"en", "ja", "", "", false},
	} {
		from, to, ok := codes.Resolve(tc.source, tc.target)
		if from != tc.from || to != tc.to || ok != tc.ok {
			t.Errorf("%s -> %s: got (%q, %q, %t), want (%q, %q, %t)", tc.source, tc.target, from, to, ok, tc.from, tc.to, tc.ok)
		}
	}
}

func TestLanguageCodesSharedMap(t *testing.T) {
	// Reusing source codes must not make auto a valid target.
	d := ServiceDefinition{Languages: &LanguageCodes{Source: map[string]string{"auto": "auto", "en": "en", "ja": "jp"}}}
	if from, to, ok := d.Languages.Resolve("", "ja"); !ok || from != "auto" || to != "jp" {
		t.Fatalf("unexpected automatic direction: %q -> %q, ok=%v", from, to, ok)
	}
	if d.CanTranslate("en", "auto") || d.CanTranslate("en", "") {
		t.Fatal("unresolved target accepted")
	}
	d.Languages = &LanguageCodes{Source: map[string]string{"en": "en"}}
	if d.CanTranslate("auto", "en") || d.CanTranslate("", "en") {
		t.Fatal("implicit detection without a source mapping")
	}
}
