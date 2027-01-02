package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"reflect"
	"strings"
	"testing"

	"sotto/internal/ocr/pipeline"
)

func TestAttemptDiagnosticsSurviveFallbackAndFailure(t *testing.T) {
	for _, systemFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("systemFails=%t", systemFails), func(t *testing.T) {
			failure := errors.New("inference failed")
			local := func(context.Context, image.Image, string) (Text, error) {
				return Text{Engine: "ppocr-v6-small", timings: EngineTimings{InitializationUS: 100}}, errLocalUnavailable
			}
			system := func(context.Context, image.Image, string) (Text, error) {
				text := Text{Engine: "winrt", timings: EngineTimings{SystemRequestUS: 200}}
				if systemFails {
					return text, failure
				}
				text.Lines = []pipeline.Line{testLine("recovered", 0, 0, 100, 24, -1)}
				return text, nil
			}
			got, err := recognizeEngines(context.Background(), nil, "", local, system)
			if systemFails != (err != nil) || len(got.Attempts) != 2 {
				t.Fatalf("%+v %v", got, err)
			}
			a, b := got.Attempts[0], got.Attempts[1]
			if a.Engine != "ppocr-v6-small" || a.Timings.InitializationUS != 100 || b.Engine != "winrt" || b.Timings.SystemRequestUS != 200 {
				t.Fatalf("lost attempt costs: %+v", got.Attempts)
			}
			if a.Error == "" || (b.Error != "") != systemFails {
				t.Fatalf("lost errors: %+v", got.Attempts)
			}
			if systemFails && (got.Text != "" || len(got.Lines) != 0) {
				t.Fatal("error published partial text")
			}
		})
	}
}

func TestLocalFailureIsLoggedBeforeFallback(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(previous) })
	failure := fmt.Errorf("%w: invalid asset size: ppocr_keys.txt", errLocalUnavailable)
	local := func(context.Context, image.Image, string) (Text, error) { return Text{}, failure }
	system := func(context.Context, image.Image, string) (Text, error) {
		if !strings.Contains(output.String(), failure.Error()) {
			t.Fatal("local failure was not logged before fallback")
		}
		return Text{Engine: "winrt", Lines: []pipeline.Line{testLine("system text", 0, 0, 100, 24, -1)}}, nil
	}
	got, err := recognizeEngines(context.Background(), nil, "", local, system)
	if err != nil || got.Selection != "local-unavailable" || got.RetryCount != 1 {
		t.Fatalf("result %+v error %v", got, err)
	}
}

func TestLowConfidenceTokensRemainDiagnostic(t *testing.T) {
	for _, token := range []string{" ", "\t", "\u3000", "x"} {
		t.Run(fmt.Sprintf("%q", token), func(t *testing.T) {
			line := testLine("Hello Sotto", 0, 0, 200, 24, .95)
			line.Tokens = []pipeline.Token{{Text: "Hello", Score: .99}, {Text: token, Score: .54}, {Text: "Sotto", Score: .99}}
			local := func(context.Context, image.Image, string) (Text, error) {
				return Text{Engine: "local", Lines: []pipeline.Line{line}}, nil
			}
			calls := 0
			system := func(context.Context, image.Image, string) (Text, error) {
				calls++
				return Text{}, nil
			}
			got, err := recognizeEngines(context.Background(), nil, "", local, system)
			if err != nil || calls != 0 || got.RetryCount != 0 || got.Engine != "local" || got.Text != line.Text {
				t.Fatalf("result %+v error %v calls=%d", got, err, calls)
			}
			if token == "x" && (len(got.Risks) != 1 || got.Risks[0].Reason != "low-token-confidence" || !reflect.DeepEqual(got.Risks[0].Tokens, []int{1})) {
				t.Fatalf("lost original token index: %+v", got.Risks)
			}
			if token != "x" && len(got.Risks) != 0 {
				t.Fatalf("whitespace risk: %+v", got.Risks)
			}
		})
	}
}

func TestRecognitionErrorsDoNotReplacePartialTextWithSystemOCR(t *testing.T) {
	// Resource, inference and layout failures used to silently switch the whole image to WinRT.
	for _, cause := range []error{pipeline.ErrLimit, errors.New("inference failed"), nil} {
		local := func(context.Context, image.Image, string) (Text, error) {
			return Text{Lines: []pipeline.Line{{Text: "invalid geometry"}}, Diagnostics: pipeline.Diagnostics{Components: 2}}, cause
		}
		got, err := recognizeEngines(t.Context(), nil, "", local, func(context.Context, image.Image, string) (Text, error) {
			t.Fatal("unexpected system OCR")
			return Text{}, nil
		})
		if err == nil || (cause != nil && !errors.Is(err, cause)) || len(got.Lines) != 0 || got.Text != "" || len(got.Attempts) != 1 || got.Attempts[0].Diagnostics.Components != 2 {
			t.Fatalf("result %+v error %v", got, err)
		}
	}
}

func testLine(text string, x, y, w, h, score float64) pipeline.Line {
	return pipeline.Line{Text: text, Quad: pipeline.Quad{{X: x, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h}}, Score: score, HasScore: score >= 0}
}

func TestEngineRoutingAndBudget(t *testing.T) {
	good := Text{Engine: "local", Lines: []pipeline.Line{testLine("Hello Sotto", 0, 0, 200, 24, .95)}}
	weak := Text{Engine: "local", Lines: []pipeline.Line{testLine("Hello Sotto", 0, 0, 200, 24, .5)}}
	system := Text{Engine: "winrt", Lines: []pipeline.Line{testLine("Hello Sotto", 0, 0, 200, 24, -1)}}
	failure := errors.New("language pack not available")
	tests := []struct {
		name, lang              string
		first                   Text
		localErr, systemErr     error
		wantEngine              string
		localCalls, systemCalls int
		wantErr                 error
	}{
		{"good local", "", good, nil, nil, "local", 1, 0, nil},
		{"explicit english", "en-US", good, nil, nil, "local", 1, 0, nil},
		{"explicit chinese", "ZH-hans", good, nil, nil, "local", 1, 0, nil},
		{"explicit japanese", "ja", good, nil, nil, "local", 1, 0, nil},
		{"explicit french", "fr-FR", good, nil, nil, "local", 1, 0, nil},
		{"explicit vietnamese", "vi-VN", good, nil, nil, "local", 1, 0, nil},
		{"explicit serbian latin", "sr-Latn-RS", good, nil, nil, "local", 1, 0, nil},
		{"explicit korean", "ko-KR", good, nil, nil, "winrt", 0, 1, nil},
		{"explicit russian", "ru", good, nil, nil, "winrt", 0, 1, nil},
		{"explicit arabic", "ar", good, nil, nil, "winrt", 0, 1, nil},
		{"explicit thai", "th", good, nil, nil, "winrt", 0, 1, nil},
		{"explicit cyrillic variant", "az-Cyrl", good, nil, nil, "winrt", 0, 1, nil},
		{"regional arabic azeri", "az-IR", good, nil, nil, "winrt", 0, 1, nil},
		{"regional cyrillic azeri", "az-RU", good, nil, nil, "winrt", 0, 1, nil},
		{"regional arabic uzbek", "uz-AF", good, nil, nil, "winrt", 0, 1, nil},
		{"regional cyrillic uzbek", "uz-CN", good, nil, nil, "winrt", 0, 1, nil},
		{"regional arabic kurdish", "ku-IQ", good, nil, nil, "winrt", 0, 1, nil},
		{"regional arabic malay", "ms-CC", good, nil, nil, "winrt", 0, 1, nil},
		{"extlang arabic malay", "ms-zsm-Arab-MY", good, nil, nil, "winrt", 0, 1, nil},
		{"extlang regional malay", "ms-zsm-CC", good, nil, nil, "winrt", 0, 1, nil},
		{"extlang missing system", "ms-zsm-Arab-MY", good, nil, failure, "", 0, 1, failure},
		{"extlang system canceled", "ms-zsm-CC", good, nil, context.Canceled, "", 0, 1, context.Canceled},
		{"numeric region", "es-419", good, nil, nil, "local", 1, 0, nil},
		{"explicit latin overrides region", "az-Latn-IR", good, nil, nil, "local", 1, 0, nil},
		{"regional missing system", "az-IR", good, nil, failure, "", 0, 1, failure},
		{"regional system canceled", "uz-AF", good, nil, context.Canceled, "", 0, 1, context.Canceled},
		{"unsupported missing system", "ko", good, nil, failure, "", 0, 1, failure},
		{"unsupported system canceled", "ko", good, nil, context.Canceled, "", 0, 1, context.Canceled},
		{"japanese low confidence", "ja", weak, nil, nil, "local", 1, 0, nil},
		{"japanese missing models", "ja", Text{}, errLocalUnavailable, nil, "winrt", 1, 1, nil},
		{"japanese empty local", "ja", Text{Engine: "local"}, nil, nil, "local", 1, 0, nil},
		{"japanese skips missing system", "ja", weak, nil, failure, "local", 1, 0, nil},
		{"japanese local canceled", "ja", Text{}, context.Canceled, nil, "", 1, 0, context.Canceled},
		{"low confidence", "", weak, nil, nil, "local", 1, 0, nil},
		{"missing models", "", Text{}, errLocalUnavailable, nil, "winrt", 1, 1, nil},
		{"partial engine failure", "", good, pipeline.ErrLimit, nil, "", 1, 0, pipeline.ErrLimit},
		{"empty local", "", Text{Engine: "local"}, nil, failure, "local", 1, 0, nil},
		{"whitespace local", "", Text{Engine: "local", Lines: []pipeline.Line{testLine(" \t\u3000", 0, 0, 100, 20, .95)}}, nil, nil, "local", 1, 0, nil},
		{"cleaned empty local", "", Text{Engine: "local", Lines: []pipeline.Line{testLine("\ufffd", 0, 0, 100, 20, .95)}}, nil, failure, "local", 1, 0, nil},
		{"skips missing system", "", weak, nil, failure, "local", 1, 0, nil},
		{"skips canceled system", "", weak, nil, context.Canceled, "local", 1, 0, nil},
		{"both failed", "", Text{}, errLocalUnavailable, failure, "", 1, 1, failure},
		{"local canceled", "", Text{}, context.Canceled, nil, "", 1, 0, context.Canceled},
		{"local deadline", "", Text{}, context.DeadlineExceeded, nil, "", 1, 0, context.DeadlineExceeded},
		{"system canceled", "", Text{}, errLocalUnavailable, context.Canceled, "", 1, 1, context.Canceled},
		{"system deadline", "", Text{}, errLocalUnavailable, context.DeadlineExceeded, "", 1, 1, context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lc, sc := 0, 0
			local := func(_ context.Context, _ image.Image, lang string) (Text, error) {
				if lang != tt.lang || sc != 0 {
					t.Fatalf("local must run first with language %q, got %q after %d system calls", tt.lang, lang, sc)
				}
				lc++
				return tt.first, tt.localErr
			}
			sys := func(_ context.Context, _ image.Image, lang string) (Text, error) {
				if lang != tt.lang || lc != tt.localCalls {
					t.Fatalf("system must retain language %q after %d local calls, got %q after %d calls", tt.lang, tt.localCalls, lang, lc)
				}
				sc++
				return system, tt.systemErr
			}
			got, err := recognizeEngines(context.Background(), nil, tt.lang, local, sys)
			if !errors.Is(err, tt.wantErr) || got.Engine != tt.wantEngine || lc != tt.localCalls || sc != tt.systemCalls {
				t.Fatalf("result %+v error %v calls %d/%d", got, err, lc, sc)
			}
			if got.RetryCount > 1 {
				t.Fatal("retry budget exceeded")
			}
			if errors.Is(err, failure) {
				if message, retry := FailureFeedback(err); !strings.Contains(message, "语言包") || retry {
					t.Fatalf("language-pack feedback: message=%q retry=%t", message, retry)
				}
			}
		})
	}
}

func TestGeometryRisksRemainDiagnostic(t *testing.T) {
	small := testLine("Hello Sotto", 0, 0, 200, 12, .99)
	steep := testLine("Hello Sotto", 0, 0, 200, 24, .99)
	steep.Quad[1].Y += 20
	steep.Quad[2].Y += 20
	for _, tc := range []struct {
		name  string
		line  pipeline.Line
		stats pipeline.Diagnostics
	}{
		{"small-text", small, pipeline.Diagnostics{}},
		{"steep-line", steep, pipeline.Diagnostics{}},
		{"degenerate-regions", testLine("Hello Sotto", 0, 0, 200, 24, .99), pipeline.Diagnostics{DegenerateBoxes: 1}},
		{"discarded-low-score-regions", testLine("Hello Sotto", 0, 0, 200, 24, .99), pipeline.Diagnostics{LowScoreRegions: 2}},
	} {
		for _, weak := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/weak=%t", tc.name, weak), func(t *testing.T) {
				line := tc.line
				if weak {
					line.Score = .5
				}
				local := func(context.Context, image.Image, string) (Text, error) {
					return Text{Engine: "local", Lines: []pipeline.Line{line}, Diagnostics: tc.stats}, nil
				}
				calls := 0
				system := func(context.Context, image.Image, string) (Text, error) {
					calls++
					return Text{}, errors.New("system unavailable")
				}
				got, err := recognizeEngines(context.Background(), nil, "", local, system)
				if err != nil || calls != 0 || got.RetryCount != 0 || got.Engine != "local" || got.Text != line.Text {
					t.Fatalf("result %+v err=%v system calls=%d", got, err, calls)
				}
				found := false
				for _, risk := range got.Risks {
					found = found || risk.Reason == tc.name
				}
				if !found {
					t.Fatalf("diagnostic risk %s lost: %+v", tc.name, got.Risks)
				}
			})
		}
	}
}

func TestNonemptyRiskyLocalTextSkipsFallback(t *testing.T) {
	tests := []struct {
		name  string
		lines []pipeline.Line
		want  string
	}{
		{"low-line-confidence", []pipeline.Line{testLine("uncertain text", 0, 0, 180, 20, .4)}, "uncertain text"},
		{"suspicious-character", []pipeline.Line{testLine("Hello\ufffd Sotto", 0, 0, 180, 20, .95)}, "Hello Sotto"},
		{"empty-line", []pipeline.Line{testLine("Hello Sotto", 0, 0, 180, 20, .95), testLine("", 0, 30, 180, 20, 0)}, "Hello Sotto"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := func(context.Context, image.Image, string) (Text, error) {
				return Text{Engine: "local", Lines: tt.lines}, nil
			}
			system := func(context.Context, image.Image, string) (Text, error) {
				t.Fatal("nonempty local text scheduled fallback")
				return Text{}, nil
			}
			got, err := recognizeEngines(context.Background(), nil, "", local, system)
			if err != nil || got.Text != tt.want || got.Engine != "local" || got.RetryCount != 0 || got.Selection != "" {
				t.Fatalf("result %+v error %v", got, err)
			}
			if len(got.Attempts) != 1 || !reflect.DeepEqual(got.Lines, tt.lines) {
				t.Fatalf("lost raw lines or attempts: %+v", got)
			}
			found := false
			for _, risk := range got.Risks {
				found = found || risk.Reason == tt.name
			}
			if !found || !strings.Contains(strings.Join(got.Attempts[0].Risks, ","), tt.name) {
				t.Fatalf("lost diagnostic risk %s: %+v", tt.name, got)
			}
		})
	}
}

func TestFallbackEmptyResultsAndErrors(t *testing.T) {
	systemFailure := errors.New("system worker failed")
	for _, tt := range []struct {
		name      string
		systemErr error
	}{
		{"local unavailable system empty", nil},
		{"both failed", systemFailure},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local := func(context.Context, image.Image, string) (Text, error) {
				return Text{}, errLocalUnavailable
			}
			system := func(context.Context, image.Image, string) (Text, error) {
				return Text{Engine: "winrt", Lines: []pipeline.Line{testLine("\ufffd", 0, 0, 100, 20, -1)}}, tt.systemErr
			}
			got, err := recognizeEngines(context.Background(), nil, "", local, system)
			if !errors.Is(err, errLocalUnavailable) || got.Text != "" || len(got.Attempts) != 2 {
				t.Fatalf("result %+v error %v", got, err)
			}
			if tt.systemErr != nil && !errors.Is(err, tt.systemErr) {
				t.Fatalf("lost system error: %v", err)
			}
			if len(got.Lines) != 0 {
				t.Fatalf("error published partial lines: %+v", got)
			}
		})
	}
}

func TestFinishRebuildsTextWithoutDestroyingRawLines(t *testing.T) {
	lines := []pipeline.Line{testLine("right column", 300, 0, 150, 20, -1), testLine("左 栏 。", 0, 0, 100, 20, -1)}
	before := append([]pipeline.Line(nil), lines...)
	got, err := finish(Text{Text: "stale engine string", Lines: lines})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "左栏。\n\nright column" || len(got.Blocks) != 2 {
		t.Fatalf("layout %+v", got)
	}
	if !reflect.DeepEqual(lines, before) || got.Lines[1].Text != "左 栏 。" {
		t.Fatal("raw OCR text changed")
	}
}

func TestSystemCoordinatesAndNoInventedConfidence(t *testing.T) {
	lines, err := systemLines([]systemLine{{Text: "test", Box: [4]float64{10, 20, 100, 40}}}, image.Rect(50, 80, 1050, 581), image.Rect(0, 0, 500, 250))
	if err != nil {
		t.Fatal(err)
	}
	want := pipeline.Quad{{X: 20, Y: 40.08}, {X: 220, Y: 40.08}, {X: 220, Y: 120.24}, {X: 20, Y: 120.24}}
	for i, p := range lines[0].Quad {
		if math.Abs(p.X-want[i].X) > 1e-8 || math.Abs(p.Y-want[i].Y) > 1e-8 {
			t.Fatalf("mapping %v", lines[0].Quad)
		}
	}
	if lines[0].HasScore {
		t.Fatal("system confidence invented")
	}
	for _, box := range [][4]float64{{-1, 0, 2, 2}, {0, 0, 0, 2}, {math.NaN(), 0, 1, 1}, {501, 0, 1, 1}} {
		if _, err := systemLines([]systemLine{{Box: box}}, image.Rect(0, 0, 500, 250), image.Rect(0, 0, 500, 250)); err == nil {
			t.Fatalf("accepted box %v", box)
		}
	}
}

func TestCancellationAfterInferenceDropsResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	local := func(context.Context, image.Image, string) (Text, error) {
		cancel()
		return Text{Lines: []pipeline.Line{testLine("stale", 0, 0, 100, 20, .99)}}, nil
	}
	sys := func(context.Context, image.Image, string) (Text, error) {
		t.Fatal("fallback after cancel")
		return Text{}, nil
	}
	got, err := recognizeEngines(ctx, nil, "", local, sys)
	if !errors.Is(err, context.Canceled) || got.Text != "" {
		t.Fatalf("late result %+v %v", got, err)
	}
}

func TestTensorBounds(t *testing.T) {
	for _, shape := range [][]int64{nil, {0, 1}, {-1, 2}, {1, 1, 1, 1, 1}, {math.MaxInt64, 2}, {1, 1, 1, 32<<20 + 1}} {
		if _, err := tensorElements(shape); err == nil {
			t.Fatalf("accepted shape %v", shape)
		}
	}
	if n, err := tensorElements([]int64{1, 3, 48, 320}); err != nil || n != 46080 {
		t.Fatalf("elements %d %v", n, err)
	}
}

func TestLimitFeedback(t *testing.T) {
	// A small crop could be blamed for a limit reached during recognition.
	_, workErr := tensorElements([]int64{1, 1, 1, 32<<20 + 1})
	_, textErr := finish(Text{Lines: make([]pipeline.Line, pipeline.MaxLayoutLines+1)})
	imageErr := validateImageSize(8192, 8192)
	generic, _ := FailureFeedback(errors.New("generic"))
	seen := map[string]bool{generic: true}
	for _, cause := range []error{imageErr, textErr, workErr} {
		if !errors.Is(cause, pipeline.ErrLimit) {
			t.Fatalf("lost resource limit: %v", cause)
		}
		message, retry := FailureFeedback(fmt.Errorf("recognition: %w", cause))
		if !retry || message == "" || seen[message] {
			t.Fatalf("ambiguous limit feedback for %v: %q, retry=%v", cause, message, retry)
		}
		seen[message] = true
	}
}

func TestRunEnginePreservesFormattedText(t *testing.T) {
	// Rebuilding a document from missing boxes used to erase text-only results.
	const text = "if ok {\n\treturn value\n}\n"
	got, err := runEngine(t.Context(), nil, "", func(context.Context, image.Image, string) (Text, error) {
		return Text{Text: text}, nil
	})
	if err != nil || got.Text != text {
		t.Fatalf("got %q, err=%v", got.Text, err)
	}
}

func TestFinishWrappedWords(t *testing.T) {
	// The built-in lookup must repair split words without damaging compounds or flags.
	for _, tc := range []struct{ first, second, want string }{
		{"Check the notifi-", "cation settings.", "Check the notification settings."},
		{"Check the notifi-", "cations.", "Check the notifications."},
		{"Several co-", "ops.", "Several co-ops."},
		{"Read the mes-", "sage again.", "Read the message again."},
		{"Click to im-", "port a glossary.", "Click to import a glossary."},
		{"Navi-", "gation", "Navigation"},
		{"Enable the on-", "screen hint.", "Enable the on-screen hint."},
		// A prefix missing from the dictionary used to turn compounds into unrelated words.
		{"Place the pre-", "position marker", "Place the pre-position marker"},
		{"co-", "op", "co-op"},
		{"Co-", "op membership.", "Co-op membership."},
		{"re-", "cover", "re-cover"},
		{"sotto --show-", "history", "sotto --show-\nhistory"},
	} {
		lines := []pipeline.Line{testLine(tc.first, 9, 7, 185, 21, .95), testLine(tc.second, 9, 34, 169, 21, .91)}
		got, err := finish(Text{Lines: lines})
		if err != nil || got.Text != tc.want || got.Lines[0].Text != tc.first || got.Lines[1].Text != tc.second {
			t.Errorf("%q + %q got %q, want %q, err %v", tc.first, tc.second, got.Text, tc.want, err)
		}
	}
}

func TestEngineProvidedLayout(t *testing.T) {
	// Auxiliary boxes must not undo formatting or override a provider's reading order.
	const note = "## 术语  \n\n- 宽度\t12 px\n  - 例外\n"
	boxes := []pipeline.Line{testLine("宽 度", 188, 81, 47, 23, .96), testLine("术 语", 18, 15, 52, 25, .93)}
	blocks := []pipeline.Block{{Text: "术语", Rows: [][]int{{1}}}, {Text: "宽度\t12 px", Rows: [][]int{{0}}}}
	for _, tc := range []struct {
		name string
		in   Text
		want string
	}{
		{"formatted with boxes", Text{PreserveLayout: true, Text: note, Blocks: blocks, Lines: boxes}, note},
		{"paragraphs and boxes", Text{PreserveLayout: true, Blocks: blocks, Lines: boxes}, "术语\n\n宽度\t12 px"},
		{"paragraphs only", Text{Blocks: []pipeline.Block{{Text: "通知"}, {Text: "已保存\n保留 7 天"}}}, "通知\n\n已保存\n保留 7 天"},
		{"ordered without boxes", Text{PreserveLayout: true, Lines: []pipeline.Line{{Text: "页码"}, {}, {Text: "  03 / 16"}}}, "页码\n\n  03 / 16"},
		{"ordered with boxes", Text{PreserveLayout: true, Lines: boxes}, "宽 度\n术 语"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runEngine(t.Context(), nil, "", func(context.Context, image.Image, string) (Text, error) { return tc.in, nil })
			if err != nil || got.Text != tc.want || !reflect.DeepEqual(got.Blocks, tc.in.Blocks) || !reflect.DeepEqual(got.Lines, tc.in.Lines) || len(got.Risks) != 0 {
				t.Fatalf("result %+v, err %v", got, err)
			}
		})
	}
}

func TestProvidedLayoutLimits(t *testing.T) {
	// The formatted path skips geometry validation but must still bound the result.
	for _, in := range []Text{
		{Text: strings.Repeat("x", pipeline.MaxLayoutBytes+1)},
		{PreserveLayout: true, Lines: make([]pipeline.Line, pipeline.MaxLayoutLines+1)},
		{Blocks: []pipeline.Block{{Text: strings.Repeat("x", pipeline.MaxLayoutBytes)}, {Text: "tail"}}},
	} {
		if got, err := finish(in); !errors.Is(err, pipeline.ErrTextLimit) || got.Text != "" {
			t.Fatalf("oversized result: %d bytes, err %v", len(got.Text), err)
		}
	}
	if _, err := finish(Text{Text: "\xff"}); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestProvidedBlockSpacing(t *testing.T) {
	// Inserting blank lines between every block broke lists and code snippets.
	blocks := []pipeline.Block{
		{Kind: "paragraph", Text: "操作步骤"},
		{Kind: "list", Text: "1. 选择文字"},
		{Kind: "list", Text: "2. 复制译文"},
		{Kind: "lines", Text: "if ready {"},
		{Kind: "lines", Text: "\tcopyText()"},
		{Kind: "lines", Text: "}"},
	}
	const want = "操作步骤\n\n1. 选择文字\n2. 复制译文\n\nif ready {\n\tcopyText()\n}"
	got, err := finish(Text{Blocks: blocks})
	if err != nil || got.Text != want {
		t.Fatalf("got %q, want %q, err %v", got.Text, want, err)
	}
	// The byte budget includes the actual separator between the two blocks.
	blocks = []pipeline.Block{{Kind: "lines", Text: strings.Repeat("x", pipeline.MaxLayoutBytes-2)}, {Kind: "lines", Text: "y"}}
	if got, err = finish(Text{Blocks: blocks}); err != nil || len(got.Text) != pipeline.MaxLayoutBytes {
		t.Fatalf("length %d, err %v", len(got.Text), err)
	}
}
