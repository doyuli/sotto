package caiyun

import "testing"

func TestDirection(t *testing.T) {
	// Auto detection must remain available for every supported target.
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"zh-HANS", "ja", true},
		{"ja", "zh-HANS", true},
		{"fr", "zh-HANS", true},
		{"th", "zh-HANS", false},
		{"zh-HANS", "fr", false},
		{"en", "ja", false},
		{"ja", "en", false},
		{"zh-HANS", "zh-HANS", false},
		{"auto", "fr", false},
		{"auto", "en", true},
		{"auto", "ja", true},
		{"auto", "ko", true},
		{"auto", "zh-HANS", true},
	} {
		if got := (Provider{}).Definition().CanTranslate(tc.from, tc.to); got != tc.want {
			t.Errorf("%s -> %s: got %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}
