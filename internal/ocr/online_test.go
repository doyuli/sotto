package ocr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/ocr/pipeline"
)

type ocrTransport func(*http.Request) (*http.Response, error)

func (f ocrTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fakeOnline(t *testing.T, send ocrTransport) {
	t.Helper()
	prev := onlineHTTP
	client := *onlineHTTP
	client.Transport = send
	onlineHTTP = &client
	t.Cleanup(func() { onlineHTTP = prev })
}
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}
func visionService() config.OCRService {
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model, s.BaseURL = "Vision", "vl", "https://example.com/v1/"
	return s
}

func TestOversizedCloudCrop(t *testing.T) {
	// A noisy crop can exceed the provider limit well before encoding finishes.
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	random := rand.NewChaCha8([32]byte{})
	_, _ = random.Read(img.Pix)
	shot := NewOnlineScreenshot(config.NewOCRService(config.OCRBaidu), func(context.Context) (Credentials, error) {
		t.Fatal("oversized crop reached credential lookup")
		return Credentials{}, nil
	})
	if _, err := shot.Recognize(t.Context(), img); !errors.Is(err, pipeline.ErrLimit) {
		t.Fatalf("expected size feedback, got %v", err)
	}
}

func TestVisionChatCrop(t *testing.T) {
	// Preparing, canceling and confirming a uniform crop must not read a key or send pixels.
	reads, requests := 0, 0
	s := visionService()
	shot := NewOnlineScreenshot(s, func(context.Context) (Credentials, error) { reads++; return Credentials{Secret: "test"}, nil })
	img := image.NewRGBA(image.Rect(23, 14, 35, 27))
	shot.Prepare()
	if _, err := shot.Recognize(t.Context(), img); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	img.Set(23, 14, color.White)
	if _, err := shot.Recognize(ctx, img); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if reads != 0 {
		t.Fatal("premature keyring read")
	}
	fakeOnline(t, func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.String() != "https://example.com/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("invalid endpoint or key")
		}
		var req struct {
			Model    string
			Messages []struct {
				Content []struct {
					Text  string
					Image struct{ URL string } `json:"image_url"`
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "vl" || len(req.Messages) != 1 || len(req.Messages[0].Content) != 2 {
			t.Fatal("bad vision request")
		}
		parts := req.Messages[0].Content
		data, ok := strings.CutPrefix(parts[1].Image.URL, "data:image/png;base64,")
		if !ok || parts[0].Text != defaultPrompt {
			t.Fatal("missing OCR prompt or PNG")
		}
		cfg, _, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil || cfg.Width != 12 || cfg.Height != 13 {
			t.Fatal("sent pixels outside crop")
		}
		return response(200, `{"choices":[{"message":{"content":"  x = 1\n\n    y"}}]}`), nil
	})
	got, err := shot.Recognize(t.Context(), img)
	if err != nil || got.Text != "  x = 1\n\n    y" || !got.PreserveLayout || reads != 1 || requests != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestVisionPromptOverride(t *testing.T) {
	// A saved override replaces the complete built-in instruction.
	s := visionService()
	s.Prompt.Recognize = "保留表格格式"
	fakeOnline(t, func(r *http.Request) (*http.Response, error) {
		var req struct {
			Messages []struct{ Content []struct{ Text string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 1 || len(req.Messages[0].Content) != 2 || req.Messages[0].Content[0].Text != s.Prompt.Recognize {
			t.Fatal("custom OCR prompt was changed")
		}
		return response(200, `{"choices":[{"message":{"content":"ok"}}]}`), nil
	})
	if _, err := visionChat(t.Context(), s, "test", "image"); err != nil {
		t.Fatal(err)
	}
}

func TestOCRServiceProbe(t *testing.T) {
	// A probe checks for text, without requiring an exact transcription or a second request.
	for _, tc := range []struct {
		name    string
		service config.OCRService
		body    string
		success bool
	}{
		{"vision", visionService(), `{"choices":[{"message":{"content":"Sotto"}}]}`, true},
		{"blank vision", visionService(), `{"choices":[{"message":{"content":" \n "}}]}`, false},
		{"cloud", config.NewOCRService(config.OCRTencent), `{"Response":{"TextDetections":[{"DetectedText":"Translate"}]}}`, true},
		{"blank cloud", config.NewOCRService(config.OCRTencent), `{"Response":{"TextDetections":[{"DetectedText":" "}]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			fakeOnline(t, func(r *http.Request) (*http.Response, error) {
				calls++
				body, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(body), base64.StdEncoding.EncodeToString(samplePNG)) {
					t.Fatal("probe did not send the bundled image")
				}
				return response(200, tc.body), nil
			})
			err := TestService(t.Context(), tc.service, Credentials{Access: "account", Secret: "secret"})
			if calls != 1 || (err == nil) != tc.success {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func recognizeCloudCrop(t *testing.T, provider string) (Text, error) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 24))
	img.Set(0, 0, color.White)
	shot := NewOnlineScreenshot(config.NewOCRService(provider), func(context.Context) (Credentials, error) {
		return Credentials{Access: "account", Secret: "secret"}, nil
	})
	return shot.Recognize(t.Context(), img)
}

func TestCloudOCR(t *testing.T) {
	for _, provider := range []string{config.OCRBaidu, config.OCRTencent, config.OCRVolcengine} {
		t.Run(provider, func(t *testing.T) {
			calls := 0
			fakeOnline(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" {
					t.Fatal("expected POST")
				}
				switch provider {
				case config.OCRBaidu:
					if err := r.ParseForm(); err != nil {
						t.Fatal(err)
					}
					if r.Host != "aip.baidubce.com" {
						t.Fatal("invalid Baidu host")
					}
					if calls == 1 {
						if r.URL.Path != "/oauth/2.0/token" || r.PostForm.Get("client_secret") != "secret" || r.URL.RawQuery != "" {
							t.Fatal("OAuth credentials should be in the body")
						}
						return response(200, `{"access_token":"a+b"}`), nil
					}
					if r.URL.Path != "/rest/2.0/ocr/v1/general" || r.URL.Query().Get("access_token") != "a+b" || r.PostForm.Get("image") == "" {
						t.Fatal("bad Baidu request")
					}
					return response(200, `{"words_result":[{"words":"Sotto","location":{"left":2,"top":3,"width":50,"height":14},"probability":{"average":0.98}}]}`), nil
				case config.OCRTencent:
					var body map[string]string
					if r.Host != "ocr.tencentcloudapi.com" || r.Header.Get("X-TC-Action") != "GeneralBasicOCR" || !strings.Contains(r.Header.Get("Authorization"), "/ocr/tc3_request") || json.NewDecoder(r.Body).Decode(&body) != nil || body["ImageBase64"] == "" {
						t.Fatal("bad Tencent request")
					}
					return response(200, `{"Response":{"TextDetections":[{"DetectedText":"Sotto","Polygon":[{"X":2,"Y":3},{"X":52,"Y":3},{"X":52,"Y":17},{"X":2,"Y":17}],"Confidence":98}]}}`), nil
				default:
					if r.Host != "visual.volcengineapi.com" || r.URL.Query().Get("Action") != "OCRNormal" || !strings.Contains(r.Header.Get("Authorization"), "/cv/request") || r.FormValue("image_base64") == "" {
						t.Fatal("bad Volcengine request")
					}
					return response(200, `{"code":10000,"data":{"line_texts":["Sotto"],"line_probs":[0.98],"line_rects":[{"x":2,"y":3,"width":50,"height":14}]}}`), nil
				}
			})
			got, err := recognizeCloudCrop(t, provider)
			if err != nil || got.Text != "Sotto" || got.PreserveLayout || len(got.Blocks) != 1 || len(got.Lines) != 1 {
				t.Fatalf("layout: %+v err=%v", got, err)
			}
			l := got.Lines[0]
			if !l.HasScore || l.Score != 0.98 || l.Quad[2].X != 52 || l.Quad[2].Y != 17 {
				t.Fatalf("bad geometry or score: %+v", l)
			}
		})
	}
}
func TestOnlineMissingGeometry(t *testing.T) {
	// A partial response must keep the unboxed line in reading order.
	fakeOnline(t, func(*http.Request) (*http.Response, error) {
		return response(200, `{"code":10000,"data":{"line_texts":["first"," second"],"polygons":[[[2,3],[52,4],[52,18],[2,17]]]}}`), nil
	})
	got, err := recognizeCloudCrop(t, config.OCRVolcengine)
	if err != nil || got.Text != "first\n second" || !got.PreserveLayout || got.Lines[0].Quad[1].Y != 4 || got.Lines[0].HasScore {
		t.Fatalf("%+v %v", got, err)
	}
}
func TestOnlineErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{{307, errResponse}, {401, errAuth}, {429, errRate}, {200, errResponse}, {0, errNetwork}} {
		calls := 0
		fakeOnline(t, func(r *http.Request) (*http.Response, error) {
			calls++
			if tc.status == 0 {
				return nil, errors.New("sensitive token")
			}
			resp := response(tc.status, "sensitive image")
			resp.Header.Set("Location", "https://unexpected.example/")
			return resp, nil
		})
		_, err := visionChat(t.Context(), visionService(), "secret", "data")
		if !errors.Is(err, tc.want) || calls != 1 || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("status %d: %v calls %d", tc.status, err, calls)
		}
		if _, retry := FailureFeedback(err); retry {
			t.Fatal("unexpected crop retry")
		}
	}
}
