package app

import (
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/imgtrans"
	"sotto/internal/keys"
	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

func TestImageTranslation(t *testing.T) {
	// Image translation must stay independent of minimal mode, keep one
	// account for the entire image and never persist its alignment prompt.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/first/chat/completions" || !strings.Contains(string(body), "Japanese") || !strings.Contains(string(body), imageInstructions) || !strings.Contains(string(body), "[2] Open") {
			t.Errorf("unexpected image request %s %s", r.URL.Path, body)
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"[1] 閉じる\n[2] 開く"}}]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Translation.SetMinimal(true)
	cfg.Translation.TargetLanguage = "ja"
	cfg.Services = nil
	ring := &serviceTestKeyring{values: map[string]string{}}
	for _, name := range []string{"first", "other"} {
		item := config.NewOpenAICompatibleService("openai-" + name)
		item.Enabled = true
		item.BaseURL = server.URL + "/" + name
		cfg.Services = append(cfg.Services, item)
		ring.values[keys.OpenAIKeyFor(item.ID)] = name
	}
	a := &application{cfg: cfg, keys: ring}
	task := a.beginEntry("imageTranslate")
	if task.minimal || !a.entry.capturing() {
		t.Fatal("did not acquire a dedicated capture")
	}
	// Both a saved default and a preview-specific override must reach the provider.
	for _, tc := range []struct{ saved, override string }{{"ja", ""}, {"fr", "ja"}} {
		a.cfg.Translation.TargetLanguage = tc.saved
		var result []imgtrans.Region
		err := a.runImageTranslation(t.Context(), []imgtrans.Region{{Text: "Close"}, {Text: "Open"}}, "en", tc.override, func(next []imgtrans.Region) { result = next })
		if err != nil || a.settings().Translation.TargetLanguage != tc.saved || imgtrans.JoinedTranslation(result) != "閉じる\n開く" || strings.Contains(a.settings().TranslationInstructionsFor("openai-first"), imageInstructions) {
			t.Fatal(tc, err, result)
		}
	}
}

// Text-only OCR may come from a screenshot toolbar action or a direct
// shortcut. Both must share the overlay lifecycle even in full mode.
func TestImageTranslationFallbackJob(t *testing.T) {
	for _, action := range []string{"imageTranslate", "screenshot"} {
		a := &application{cfg: config.Default()}
		task := a.beginEntry(action)
		ctx, ok := a.beginOverlayJob(task)
		if !ok || ctx.Err() != nil {
			t.Fatalf("%s did not open a fallback job", action)
		}
		a.finishMinimalJob(task.id)
		if ctx.Err() == nil {
			t.Fatal("finished job still running")
		}
		a.entry.cancel()
		if _, ok := a.beginOverlayJob(task); ok {
			t.Fatal("stale capture reopened the overlay")
		}
	}
}

// Coordinate-bearing OCR can carry a better formatted transcript than its
// individual regions. Original copy and the bubble must preserve that text.
func TestImageRecognitionPreservesSource(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 220, 110))
	result := ocr.Text{Text: "Title\n\n    indented paragraph", PreserveLayout: true,
		Lines: []pipeline.Line{
			{Text: "Title", Quad: pipeline.Quad{{X: 12, Y: 8}, {X: 90, Y: 8}, {X: 90, Y: 32}, {X: 12, Y: 32}}},
			{Text: "indented paragraph", Quad: pipeline.Quad{{X: 24, Y: 54}, {X: 208, Y: 54}, {X: 208, Y: 78}, {X: 24, Y: 78}}},
		}}
	rec, err := imageRecognition(img, result, config.Default())
	if err != nil || rec.Text != result.Text || len(rec.Regions) != 2 {
		t.Fatal(err, rec)
	}
}
