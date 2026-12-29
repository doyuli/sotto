package imgtrans

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestStreamAlignment(t *testing.T) {
	// Duplicate labels must update together. A partial last line or missing
	// number must not shift the rest of a screenshot by one position.
	rows := []Region{{Text: "Save"}, {Text: "2026"}, {Text: "Save"}, {Text: "Cancel"}, {Text: "Apply"}}
	var calls int
	var first []Region
	out, err := Translate(t.Context(), rows, true, func(s string, emit func(string)) (string, error) {
		calls++
		switch s {
		case "[1] Save\n[2] Cancel\n[3] Apply":
			emit("[1] 保存\n[3] 应")
			return "[3] 应用\n[1] 保存", nil
		case "Cancel":
			return "取消", nil
		}
		return "", fmt.Errorf("unexpected batch %q", s)
	}, func(rs []Region) {
		if first == nil {
			first = rs
		}
	})
	if err != nil || calls != 2 || len(first) != 5 || first[2].Translation != "保存" || first[4].Translation != "" || JoinedTranslation(out) != "保存\n2026\n保存\n取消\n应用" {
		t.Fatal(err, calls, first, out)
	}
}

func TestBatchBudget(t *testing.T) {
	// Providers that fold newlines used to turn one request into 19.
	rows := make([]Region, 18)
	for i := range rows {
		rows[i].Text = fmt.Sprintf("label %d", i)
	}
	calls := 0
	_, err := Translate(t.Context(), rows, false, func(string, func(string)) (string, error) { calls++; return "合并结果", nil }, func([]Region) {})
	if calls != 1 || err == nil {
		t.Fatal(calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls = 0
	_, err = Translate(ctx, rows[:2], false, func(string, func(string)) (string, error) { calls++; cancel(); return "合并结果", nil }, func([]Region) {})
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatal(calls, err)
	}
}

func TestShortLabelFitsAvailableSpace(t *testing.T) {
	// A short CJK label may expand several times over. Never erase an
	// adjacent control or export a clipped word when it cannot fit.
	img := image.NewRGBA(image.Rect(0, 0, 320, 54))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	r := Region{Box: image.Rect(20, 10, 60, 39), Text: "通知", Translation: "Notifications", LineCount: 1, LineHeight: 29, Bg: color.RGBA{255, 255, 255, 255}, Fg: color.RGBA{A: 255}}
	l := Prepare(img, []Region{r}, nil)
	if len(l.Unplaced) != 0 {
		t.Fatal("label did not use free space")
	}
	draw.Draw(img, image.Rect(66, 10, 70, 39), image.Black, image.Point{}, draw.Src)
	l = Prepare(img, []Region{r}, nil)
	hit, ok := l.UnplacedAt(image.Pt(24, 21))
	if len(l.Unplaced) != 1 || !ok || hit.Translation != r.Translation || l.Render(img).RGBAAt(67, 21).R != 0 {
		t.Fatal("blocked label not preserved")
	}
}

func TestUnnumberedFinalTranslation(t *testing.T) {
	// A complete unnumbered response can be used without additional requests.
	calls := 0
	out, err := Translate(t.Context(), []Region{{Text: "Open"}, {Text: "Save"}, {Text: "Close"}}, true, func(string, func(string)) (string, error) {
		calls++
		return "打开\n保存\n关闭", nil
	}, func([]Region) {})
	if err != nil || calls != 1 || JoinedTranslation(out) != "打开\n保存\n关闭" {
		t.Fatal(err, calls, out)
	}
}

// A service can preserve markers but flatten the whole batch onto one
// line. Never print another label's marker and translation in the first box.
func TestMergedNumberedRows(t *testing.T) {
	rows := []Region{{Text: "Save"}, {Text: "Close"}}
	run := func(text string, _ func(string)) (string, error) {
		switch text {
		case "Save":
			return "保存", nil
		case "Close":
			return "关闭", nil
		default:
			return "[1] 保存 [2] 关闭", nil
		}
	}
	result, err := Translate(t.Context(), rows, true, run, func(snapshot []Region) {
		if snapshot[0].Translation != "" && snapshot[0].Translation != "保存" {
			t.Errorf("merged preview: %q", snapshot[0].Translation)
		}
	})
	if err != nil || JoinedTranslation(result) != "保存\n关闭" {
		t.Fatal(result, err)
	}
}

// A retry can finish after the user has closed the preview or changed languages.
func TestCancelDuringMissingRowRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := Translate(ctx, []Region{{Text: "Save"}, {Text: "Close"}}, true, func(text string, _ func(string)) (string, error) {
		if text == "Close" {
			cancel()
			return "关闭", nil
		}
		return "[1] 保存", nil
	}, func([]Region) {
		if ctx.Err() != nil {
			t.Error("published canceled retry")
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// A numbered reference in an otherwise complete result belongs to the
// translated label and should not trigger an extra service request.
func TestNumberedReferences(t *testing.T) {
	calls := 0
	result, err := Translate(t.Context(), []Region{{Text: "Value [2]"}, {Text: "Close"}}, true, func(string, func(string)) (string, error) {
		calls++
		return "[1] 值 [2]\n[2] 关闭", nil
	}, func([]Region) {})
	if err != nil || calls != 1 || JoinedTranslation(result) != "值 [2]\n关闭" {
		t.Fatal(result, calls, err)
	}
}

// Unnumbered translation services can keep an empty line at either edge.
// Trimming the document before alignment used to discard every valid row.
func TestBatchBlankEdge(t *testing.T) {
	rows := []Region{{Text: "Save"}, {Text: "Open"}, {Text: "Close"}}
	for _, response := range []string{"\r\n打开\r\n关闭", "保存\n打开\n"} {
		calls := 0
		out, err := Translate(t.Context(), rows, false, func(text string, _ func(string)) (string, error) {
			calls++
			switch text {
			case "Save":
				return "保存", nil
			case "Close":
				return "关闭", nil
			default:
				return response, nil
			}
		}, func([]Region) {})
		if err != nil || calls != 2 || JoinedTranslation(out) != "保存\n打开\n关闭" {
			t.Fatal(response, calls, out, err)
		}
	}
}

// An unexpected line break in a numbered response must not silently
// truncate a translated label or change the label that follows it.
func TestBatchWrappedLabel(t *testing.T) {
	rows := []Region{{Text: "Save this image"}, {Text: "Close"}}
	out, err := Translate(t.Context(), rows, true, func(text string, _ func(string)) (string, error) {
		if text == "Save this image" {
			return "保存这张图片", nil
		}
		return "[1] 保存\n这张图片\n[2] 关闭", nil
	}, func([]Region) {})
	if err != nil || JoinedTranslation(out) != "保存这张图片\n关闭" {
		t.Fatal(out, err)
	}
}

// A continuation can invalidate a preview at the same time another row
// completes. Counting lines alone left the stale, truncated label on screen.
func TestStreamReplacesInvalidatedLabel(t *testing.T) {
	rows := []Region{{Text: "Save this image"}, {Text: "Close"}}
	var preview []Region
	result, err := Translate(t.Context(), rows, true, func(text string, emit func(string)) (string, error) {
		if text == "Save this image" {
			return "保存这张图片", nil
		}
		emit("[1] 保存\n")
		if len(preview) != 2 || preview[0].Translation != "保存" {
			t.Fatal("missing initial label", preview)
		}
		emit("[1] 保存\n这张图片\n[2] 关闭\n")
		if preview[0].Translation != "" || preview[1].Translation != "关闭" {
			t.Error("stale translation", preview)
		}
		return "[1] 保存\n这张图片\n[2] 关闭", nil
	}, func(next []Region) { preview = next })
	if err != nil || JoinedTranslation(result) != "保存这张图片\n关闭" {
		t.Fatal(result, err)
	}
}
