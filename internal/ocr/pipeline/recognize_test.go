package pipeline

import (
	"context"
	"errors"
	"image"
	"reflect"
	"strings"
	"testing"
	"time"
)

type runnerFunc func(context.Context, Tensor) (Tensor, error)

func (f runnerFunc) Run(ctx context.Context, in Tensor, consume func(Tensor) error) error {
	out, err := f(ctx, in)
	if err != nil {
		return err
	}
	return consume(out)
}

type closingRunner struct {
	runnerFunc
	closes int
	err    error
}

func (r *closingRunner) Close() error { r.closes++; return r.err }

func TestRecognizerCloseConsumesBothRunners(t *testing.T) {
	failure := errors.New("detector close failed")
	other := errors.New("recognizer close failed")
	for _, errs := range [][2]error{{nil, nil}, {failure, nil}, {nil, other}, {failure, other}} {
		det, rec := &closingRunner{err: errs[0]}, &closingRunner{err: errs[1]}
		r, err := New(det, rec, testDictionary(), smallConfig())
		if err != nil {
			t.Fatal(err)
		}
		err = r.Close()
		for _, want := range errs {
			if want != nil && !errors.Is(err, want) {
				t.Fatalf("lost close error %v: %v", want, err)
			}
		}
		if errs == ([2]error{}) && err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil || det.closes != 1 || rec.closes != 1 {
			t.Fatalf("repeated close: %v, calls %d/%d", err, det.closes, rec.closes)
		}
		if r.det != nil || r.rec != nil || r.labels != nil {
			t.Fatal("closed recognizer retained runners or dictionary")
		}
		if _, err := r.Recognize(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "closed") {
			t.Fatalf("closed recognizer remained usable: %v", err)
		}
	}
}

func TestRecognizerCloseAllowsRunnersWithoutCloser(t *testing.T) {
	runner := runnerFunc(func(context.Context, Tensor) (Tensor, error) { return Tensor{}, nil })
	r, err := New(runner, runner, testDictionary(), smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecognizeWithInjectedRunners(t *testing.T) {
	detCalls, recCalls := 0, 0
	det := runnerFunc(func(_ context.Context, in Tensor) (Tensor, error) {
		detCalls++
		time.Sleep(time.Millisecond)
		if !reflect.DeepEqual(in.Shape, []int64{1, 3, 64, 64}) {
			t.Fatal(in.Shape)
		}
		return probabilityMap(64, 64, func(x, y int) float32 {
			if x >= 8 && x <= 40 && y >= 20 && y <= 30 {
				return .9
			}
			return 0
		}), nil
	})
	rec := runnerFunc(func(_ context.Context, in Tensor) (Tensor, error) {
		recCalls++
		time.Sleep(time.Millisecond)
		if !reflect.DeepEqual(in.Shape, []int64{1, 3, 48, 320}) {
			t.Fatal(in.Shape)
		}
		return ctcTensor(Classes, []int{1, 0, 2}, []float32{.4, 1, .9}), nil
	})
	r, err := New(det, rec, testDictionary(), smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.Recognize(context.Background(), image.NewNRGBA(image.Rect(100, 200, 164, 264)))
	if err != nil {
		t.Fatal(err)
	}
	if detCalls != 1 || recCalls != 1 || len(result.Lines) != 1 || result.Lines[0].Text != "A中" {
		t.Fatalf("calls %d %d result %+v", detCalls, recCalls, result)
	}
	if result.Diagnostics.RecognitionCalls != 1 || result.Timings.DetectionInferenceUS < 1000 || result.Timings.RecognitionInferenceUS < 1000 {
		t.Fatalf("missing inference timings: %+v %+v", result.Diagnostics, result.Timings)
	}
	line := result.Lines[0]
	if !line.HasScore || len(line.Tokens) != 2 || line.Score >= .8 || line.Quad[0].X >= 64 {
		t.Fatalf("lost score/coordinates %+v", line)
	}
	if len(Assess(result).Risks) == 0 {
		t.Fatal("low confidence not retained")
	}
	doc, err := Layout(result.Lines, LayoutOptions{})
	if err != nil || doc.Text != "A中" {
		t.Fatalf("layout %+v %v", doc, err)
	}
}

func TestCancellationAndFailureNeverPublishPartialText(t *testing.T) {
	called := 0
	ctx, cancel := context.WithCancel(context.Background())
	det := runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) { called++; cancel(); return Tensor{}, nil })
	rec := runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) {
		t.Fatal("recognizer called after cancellation")
		return Tensor{}, nil
	})
	r, _ := New(det, rec, testDictionary(), smallConfig())
	result, err := r.Recognize(ctx, image.NewNRGBA(image.Rect(0, 0, 32, 32)))
	if !errors.Is(err, context.Canceled) || len(result.Lines) != 0 || called != 1 {
		t.Fatalf("late result %+v %v calls %d", result, err, called)
	}
	_, err = r.Recognize(ctx, nil)
	if !errors.Is(err, context.Canceled) || called != 1 {
		t.Fatal("canceled request ran inference")
	}
	failure := errors.New("native failure")
	det = runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) { return Tensor{}, failure })
	r, _ = New(det, rec, testDictionary(), smallConfig())
	if _, err := r.Recognize(context.Background(), image.NewNRGBA(image.Rect(0, 0, 32, 32))); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	// Two detections, but a failure on the second recognizer call must not
	// publish the first line as a successful, silently truncated result.
	det = runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) {
		return probabilityMap(64, 64, func(x, y int) float32 {
			if x >= 10 && x <= 40 && ((y >= 8 && y <= 16) || (y >= 40 && y <= 48)) {
				return 1
			}
			return 0
		}), nil
	})
	called = 0
	rec = runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) {
		called++
		if called == 2 {
			return Tensor{}, failure
		}
		return ctcTensor(Classes, []int{1}, []float32{1}), nil
	})
	r, _ = New(det, rec, testDictionary(), smallConfig())
	result, err = r.Recognize(context.Background(), image.NewNRGBA(image.Rect(0, 0, 64, 64)))
	if !errors.Is(err, failure) || len(result.Lines) != 0 || called != 2 {
		t.Fatalf("partial publish %+v %v %d", result, err, called)
	}
}

func TestRecognizeWideLineWithoutDiscardingOtherText(t *testing.T) {
	// One long line in a real documentation crop was enough to discard even the short lines.
	for _, tc := range []struct {
		name                 string
		lastX, budget, calls int
		want                 string
	}{
		{"within width budget", 690, 2, 2, "中"},
		{"split long line", 990, 3, 3, "中字"},
		{"exhausted call budget", 990, 2, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const width, height = 1024, 256
			det := runnerFunc(func(context.Context, Tensor) (Tensor, error) {
				return probabilityMap(width, height, func(x, y int) float32 {
					if x >= 20 && (x <= 90 && y >= 30 && y <= 48 || x <= tc.lastX && y >= 100 && y <= 104) {
						return 1
					}
					return 0
				}), nil
			})
			calls := 0
			config := smallConfig()
			config.MaxCandidates = tc.budget
			rec := runnerFunc(func(_ context.Context, input Tensor) (Tensor, error) {
				calls++
				if input.Shape[3] > int64(config.MaxRecWidth) {
					t.Fatalf("oversized recognition tensor: %v", input.Shape)
				}
				return ctcTensor(Classes, []int{0, calls, 0}, []float32{1, 1, 1}), nil
			})
			r, err := New(det, rec, testDictionary(), config)
			if err != nil {
				t.Fatal(err)
			}
			result, err := r.Recognize(t.Context(), image.NewRGBA(image.Rect(0, 0, width, height)))
			if calls != tc.calls || result.Diagnostics.RecognitionCalls != calls {
				t.Fatalf("calls=%d, diagnostics=%+v, err=%v", calls, result.Diagnostics, err)
			}
			if tc.want == "" {
				if !errors.Is(err, ErrLimit) || len(result.Lines) != 0 {
					t.Fatalf("over-budget line returned partial text: lines=%v, err=%v", result.Lines, err)
				}
				return
			}
			if err != nil || len(result.Lines) != 2 || result.Lines[0].Text != "A" || result.Lines[1].Text != tc.want {
				t.Fatalf("expected both lines, got %v, err=%v", result.Lines, err)
			}
			if q := result.Lines[1].Quad; q[0].X > 20 || q[1].X < float64(tc.lastX) {
				t.Fatalf("lost full line geometry: %v", q)
			}
		})
	}
}

func TestEmptyDetectionAndConfig(t *testing.T) {
	det := runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) {
		return probabilityMap(32, 32, func(int, int) float32 { return 0 }), nil
	})
	rec := runnerFunc(func(_ context.Context, _ Tensor) (Tensor, error) {
		t.Fatal("empty map called rec")
		return Tensor{}, nil
	})
	r, err := New(det, rec, testDictionary(), smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.Recognize(context.Background(), image.NewNRGBA(image.Rect(0, 0, 32, 32)))
	if err != nil || len(result.Lines) != 0 || len(Assess(result).Risks) == 0 {
		t.Fatalf("empty result %+v %v", result, err)
	}
	if _, err := New(det, rec, testDictionary(), Config{}); err == nil {
		t.Fatal("zero config accepted")
	}
	if _, err := New(nil, rec, testDictionary(), smallConfig()); err == nil {
		t.Fatal("nil runner accepted")
	}
}

func TestRecognizeSingleWideStrip(t *testing.T) {
	// A thin line on a 2560-wide display could exceed the recognition limit
	// even though the original selection used very few pixels.
	const width, height = 2400, 16
	img := crop{make([]byte, width*height*3), width, height}
	for y := range height {
		for x := range width {
			img.data[(y*width+x)*3] = byte(x * 255 / (width - 1))
		}
	}
	labels := []string{"", "A", "中", "字"}
	calls := 0
	rec := runnerFunc(func(_ context.Context, in Tensor) (Tensor, error) {
		w := int(in.Shape[3])
		steps := w / 8
		ids, scores := make([]int, steps), make([]float32, steps)
		put := func(step, label int) { ids[step], scores[step] = label, 1 }
		switch calls {
		case 0:
			if in.Data[0] != -1 {
				t.Fatal("lost left edge")
			}
			put(0, 1)
			put(steps-19, 2)
			put(steps-1, 3)
		case 1:
			// The same character straddles the seam with a one-step shift.
			put(18, 2)
			put(21, 2)
			put(steps-22, 1)
		case 2:
			if in.Data[w-1] != 1 {
				t.Fatal("lost right edge")
			}
			// No shared token near the second seam. Ignore the edge artifact.
			put(0, 3)
			put(24, 2)
			put(steps-1, 1)
		default:
			t.Fatal("unexpected extra inference")
		}
		calls++
		return ctcTensor(len(labels), ids, scores), nil
	})
	r := Recognizer{rec: rec, labels: labels, config: DefaultConfig()}
	var result Result
	d, err := r.recognizeLine(t.Context(), img, &result)
	if err != nil || d.text != "A中中A中A" || d.score != 1 || len(d.tokens) != 6 || calls != 3 {
		t.Fatalf("merged line: %+v calls=%d error=%v", d, calls, err)
	}
	for i := 1; i < len(d.tokens); i++ {
		if d.tokens[i].Step <= d.tokens[i-1].Step {
			t.Fatalf("unordered tokens: %v", d.tokens)
		}
	}

	// A failed later part must never publish the prefix as a complete line.
	calls = 0
	failure := errors.New("second part failed")
	r.rec = runnerFunc(func(ctx context.Context, in Tensor) (Tensor, error) {
		if calls == 1 {
			return Tensor{}, failure
		}
		return rec(ctx, in)
	})
	d, err = r.recognizeLine(t.Context(), img, &Result{})
	if !errors.Is(err, failure) || d.text != "" || len(d.tokens) != 0 {
		t.Fatalf("partial recognition: %+v, err=%v", d, err)
	}
}
