package translate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/service"
)

func TestOversizedInputNeverStartsTranslation(t *testing.T) {
	// Per-chunk limits used to allow an arbitrarily large multi-service job.
	cfg := config.Default()
	cfg.Services = config.ServiceSettings{{ID: "google", Provider: "google", Enabled: true}, {ID: "index-translate", Provider: "index-translate", Enabled: true}}
	one, two := &recordingTranslator{name: "google"}, &recordingTranslator{name: "index-translate"}
	got := 0
	RunWith(context.Background(), []service.Translator{one, two}, cfg, nil, Request{TargetLang: "zh-HANS", Text: strings.Repeat("字", MaxInputRunes+1)}, func(r Result) {
		got++
		if r.Streaming || r.Text != "" || r.Err != UserMessage(ErrInputLimit) {
			t.Error(r)
		}
	})
	if got != 2 || len(one.texts)+len(two.texts) != 0 {
		t.Fatal("oversized job started requests")
	}
	if err := ValidateInput(strings.Repeat("😀", MaxInputRunes)); err != nil {
		t.Fatal("budget counts UTF-8 bytes instead of characters")
	}
}

type limitStream struct{ calls int }

func (*limitStream) Definition() config.ServiceDefinition {
	return config.TranslationDefinition("google")
}
func (*limitStream) Translate(context.Context, service.Request, service.Connection) (Result, error) {
	panic("stream expected")
}
func (s *limitStream) Stream(ctx context.Context, _ service.Request, _ service.Connection, emit func(Result)) (Result, error) {
	s.calls++
	if s.calls == 1 {
		return Result{Text: strings.Repeat("a", maxResultBytes-5)}, nil
	}
	emit(Result{Text: "ok"})
	emit(Result{Text: "oversized"})
	if ctx.Err() == nil {
		return Result{}, errors.New("over-budget stream was not canceled")
	}
	return Result{}, ctx.Err()
}

func TestCumulativeResultLimitCancelsAndKeepsSafeText(t *testing.T) {
	// Each chunk can fit the provider limit while their combined output does not.
	engine := &limitStream{}
	cfg := config.Default()
	cfg.Services = config.ServiceSettings{{ID: "google", Provider: "google", Enabled: true}}
	var res Result
	RunWith(context.Background(), []service.Translator{engine}, cfg, nil, Request{TargetLang: "zh-HANS", Text: strings.Repeat("x", maxChunkRunes*2+1)}, func(r Result) {
		if len(r.Text) > maxResultBytes {
			t.Error("published over-budget output")
		}
		res = r
	})
	if res.Err != UserMessage(ErrResultLimit) || res.Streaming || engine.calls != 2 || !strings.HasSuffix(res.Text, "\nok") || len(res.Text) > maxResultBytes {
		t.Fatalf("calls=%d bytes=%d err=%s", engine.calls, len(res.Text), res.Err)
	}
}

func BenchmarkSplitLongText(b *testing.B) {
	text := strings.Repeat("A paragraph of documentation.\n", 500)
	b.ReportAllocs()
	for b.Loop() {
		parts := splitLongText(text)
		if len(parts) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestSplitLongText(t *testing.T) {
	text := strings.Repeat("这是第一句。", 500) // 3000 runes
	parts := splitLongText(text)
	if len(parts) < 2 {
		t.Fatalf("split into %d parts, want more than one", len(parts))
	}
	if got := strings.Join(parts, ""); got != text {
		t.Error("split lost or reordered text")
	}
	for _, p := range parts {
		if n := len([]rune(p)); n > maxChunkRunes {
			t.Errorf("part has %d runes, over the %d limit", n, maxChunkRunes)
		}
	}
	if got := splitLongText("hello"); len(got) != 1 || got[0] != "hello" {
		t.Errorf("short text = %q, want it whole", got)
	}
}

func TestPreparePartsUTF8ByteLimit(t *testing.T) {
	// A chunk of supplementary characters can fit the rune budget but exceed 6000 bytes.
	const byteLimit = 6000
	for _, tc := range []struct {
		name, text, first string
	}{
		{"exact limit", strings.Repeat("𠮷", 1500), strings.Repeat("𠮷", 1500)},
		{"crossing limit", strings.Repeat("𠮷", 1499) + "字😀", strings.Repeat("𠮷", 1499) + "字"},
		{"prefer punctuation", strings.Repeat("😀", 1490) + "。" + strings.Repeat("𠮷", 12), strings.Repeat("😀", 1490) + "。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, err := prepareParts(tc.text)
			if err != nil || len(parts) == 0 || parts[0] != tc.first || strings.Join(parts, "") != tc.text {
				t.Fatalf("incorrect split into %d parts: %v", len(parts), err)
			}
			for _, part := range parts {
				if len(part) == 0 || len(part) > byteLimit {
					t.Errorf("chunk has %d bytes", len(part))
				}
			}
		})
	}
}
