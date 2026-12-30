package pipeline

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func line(text string, x, y, w, h float64) Line {
	return Line{Text: text, Quad: Quad{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}}
}

func TestLayoutParagraphsAndBoundaries(t *testing.T) {
	cases := []struct {
		name  string
		lines []Line
		want  string
	}{
		{"korean", []Line{line("안녕하세요 새로운 문장을", 0, 0, 200, 16), line("계속 작성합니다.", 0, 20, 150, 16)}, "안녕하세요 새로운 문장을 계속 작성합니다."},
		{"english", []Line{line("This is the first part of", 0, 0, 200, 16), line("an English paragraph.", 0, 20, 180, 16)}, "This is the first part of an English paragraph."},
		{"cjk", []Line{line("这是连续中文段落的", 0, 0, 200, 16), line("第二行内容。", 0, 20, 100, 16)}, "这是连续中文段落的第二行内容。"},
		{"mixed", []Line{line("我们可以在这里使用 Windows", 0, 0, 200, 16), line("进行截图翻译。", 0, 20, 150, 16)}, "我们可以在这里使用 Windows进行截图翻译。"},
		{"ui-labels", []Line{line("Save", 0, 0, 40, 16), line("Cancel", 0, 20, 40, 16)}, "Save\nCancel"},
		// Expanded boxes on the same baseline used to turn "On Windows" into two paragraphs.
		{"overlapping-fragments", []Line{line("Windows, set GOFLAGS", 26, 2, 608, 19), line("On", 3, 4, 33, 17)}, "On Windows, set GOFLAGS"},
		// A few pixels of detector overlap used to split narrow punctuation from its word.
		{"overlapping-punctuation", []Line{line("Warning", 0, 0, 90, 36), line("!", 87, 0, 5, 36)}, "Warning!"},
		{"contained-punctuation", []Line{line("Warning", 0, 0, 90, 36), line("!", 87, 0, 3, 36)}, "Warning\n\n!"},
		// A shorter middle fragment used to shrink the gap allowed before the next word.
		{"mixed-fragment-heights", []Line{line("Set", 0, 0, 40, 24), line("GOFLAGS", 45, 8, 60, 16), line("for Windows", 135, 0, 120, 24)}, "Set GOFLAGS for Windows"},
		// Overlapping observations can both include the same run of words.
		{"shared words", []Line{line("Read the selected text", 0, 4, 220, 24), line("the selected text aloud.", 50, 1, 240, 28)}, "Read the selected text aloud."},
		{"intentional repetition", []Line{line("On and on", 0, 0, 100, 24), line("and on it goes", 106, 0, 140, 24)}, "On and on and on it goes"},
		{"conflicting overlap", []Line{line("Read the note", 0, 0, 130, 24), line("the word aloud", 50, 0, 140, 24)}, "Read the note\n\nthe word aloud"},
		{"nested-box", []Line{line("Header", 0, 0, 80, 20), line("Label", 55, 0, 25, 20)}, "Header\n\nLabel"},
		{"blank", []Line{line("First paragraph.", 0, 0, 200, 16), line("Another paragraph.", 0, 52, 200, 16)}, "First paragraph.\n\nAnother paragraph."},
		{"list", []Line{line("- First item", 0, 0, 100, 16), line("2. Second item", 0, 20, 100, 16)}, "- First item\n2. Second item"},
		{"decimal continuation", []Line{line("The updated release is version", 0, 0, 256, 20), line("2.5 for both platforms.", 1, 26, 192, 20)}, "The updated release is version 2.5 for both platforms."},
		{"flush numbered list", []Line{line("1. 朗读时可以随时切换", 0, 0, 188, 18), line("当前使用的声音。", 0, 24, 146, 18)}, "1. 朗读时可以随时切换当前使用的声音。"},
		{"multiple flush wraps", []Line{
			line("- The current glossary is", 0, 0, 231, 18), line("available offline in the", 1, 24, 225, 18),
			line("search panel.", 0, 48, 120, 18), line("Next section", 0, 72, 112, 18),
		}, "- The current glossary is available offline in the search panel.\n\nNext section"},
		{"short list label", []Line{line("- Pin the result", 0, 0, 141, 18), line("Another note.", 0, 24, 120, 18)}, "- Pin the result\n\nAnother note."},
		{"complete list sentence", []Line{line("- Copy the original text.", 0, 0, 228, 18), line("See the settings.", 0, 24, 160, 18)}, "- Copy the original text.\n\nSee the settings."},
		{"short last item", []Line{line("- Choose the default destination folder", 0, 0, 356, 18), line("- Clear recent queries", 0, 24, 203, 18), line("More information", 0, 48, 153, 18)}, "- Choose the default destination folder\n- Clear recent queries\n\nMore information"},
		{"code", []Line{line("func main() {", 0, 0, 200, 16), line("  return value", 0, 20, 190, 16), line("}", 0, 40, 10, 16)}, "func main() {\n  return value\n}"},
		{"bare return", []Line{line("func stop() {", 0, 0, 140, 16), line("return", 16, 20, 54, 16), line("}", 0, 40, 10, 16)}, "func stop() {\nreturn\n}"},
		{"short link label", []Line{line("1. [Guide]", 0, 0, 93, 16), line("(https://docs.test/start)", 0, 21, 228, 16)}, "1. [Guide](https://docs.test/start)"},
		{"table", []Line{line("Name | Value", 0, 0, 200, 16), line("Count | 100", 0, 20, 200, 16)}, "Name | Value\nCount | 100"},
		{"hyphen", []Line{line("A long English hyphen-", 0, 0, 200, 16), line("ated word stays intact", 0, 20, 190, 16)}, "A long English hyphen-\nated word stays intact"},
		{"identifiers", []Line{line("https://a.test/path-1", 0, 0, 200, 16), line("C:\\Dir\\file_v2.txt", 0, 20, 200, 16)}, "https://a.test/path-1\n\nC:\\Dir\\file_v2.txt"},
		{"heading and one line", []Line{line("Changes in this release", 0, 0, 320, 32), line("Open the panel for details.", 0, 36, 230, 16)}, "Changes in this release\n\nOpen the panel for details."},
		{"heading", []Line{line("Title", 0, 0, 210, 32), line("This is a paragraph with", 0, 40, 200, 16), line("a second line of text.", 0, 60, 190, 16)}, "Title\n\nThis is a paragraph with a second line of text."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Layout(tc.lines, LayoutOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if doc.Text != tc.want {
				t.Fatalf("got %q want %q", doc.Text, tc.want)
			}
		})
	}
}

func TestLayoutColumnsHeadingAndFragments(t *testing.T) {
	lines := []Line{line("right column starts here", 320, 40, 200, 16), line("left column continues", 0, 60, 180, 16), line("left column starts here", 0, 40, 200, 16), line("right column continues", 320, 60, 180, 16), line("A heading across both columns", 0, 0, 520, 24)}
	copy := append([]Line(nil), lines...)
	doc, err := Layout(lines, LayoutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "A heading across both columns\n\nleft column starts here left column continues\n\nright column starts here right column continues"
	if doc.Text != want {
		t.Fatalf("column order %q", doc.Text)
	}
	if !reflect.DeepEqual(lines, copy) {
		t.Fatal("mutated original lines")
	}
	var order []int
	for _, block := range doc.Blocks {
		for _, row := range block.Rows {
			order = append(order, row...)
		}
	}
	if !reflect.DeepEqual(order, []int{4, 2, 1, 0, 3}) {
		t.Fatal(order)
	}
	fragments := []Line{line("world", 55, 1, 40, 16), line("Hello", 0, 0, 48, 16), line("。", 96, 0, 8, 16)}
	doc, err = Layout(fragments, LayoutOptions{})
	if err != nil || doc.Text != "Hello world。" {
		t.Fatalf("fragments %q %v", doc.Text, err)
	}
	if !reflect.DeepEqual(doc.Blocks[0].Rows[0], []int{1, 0, 2}) {
		t.Fatal(doc.Blocks)
	}
}

func TestLayoutPreserveAndInvalid(t *testing.T) {
	lines := []Line{line("First long line of text", 0, 0, 200, 16), line("Second long line of text", 0, 20, 200, 16)}
	doc, err := Layout(lines, LayoutOptions{PreserveLines: true})
	if err != nil || doc.Text != "First long line of text\nSecond long line of text" {
		t.Fatalf("preserve %q %v", doc.Text, err)
	}
	if _, err := Layout([]Line{{Text: "bad", Quad: Quad{}}}, LayoutOptions{}); err == nil {
		t.Fatal("invalid quad")
	}
	lines[0].Text = "embedded\nline"
	if _, err := Layout(lines, LayoutOptions{}); err == nil {
		t.Fatal("embedded newline accepted")
	}
}

func TestAssessKnownAndUnknownScores(t *testing.T) {
	unknown := line("System OCR text", 0, 0, 200, 20)
	if got := Assess(Result{Lines: []Line{unknown}}); len(got.Risks) != 0 {
		t.Fatalf("invented WinRT score: %+v", got)
	}
	small := line("A\ufffd", 0, 0, 100, 10)
	small.HasScore = true
	small.Score = .4
	small.Tokens = []Token{{Text: "A", Score: .3, Step: 0}}
	a := Assess(Result{Lines: []Line{small}, Diagnostics: Diagnostics{LowScoreRegions: 2}})
	reasons := map[string]bool{}
	for _, risk := range a.Risks {
		reasons[risk.Reason] = true
	}
	for _, want := range []string{"small-text", "low-line-confidence", "low-token-confidence", "suspicious-character", "discarded-low-score-regions"} {
		if !reasons[want] {
			t.Fatalf("missing %s in %+v", want, a)
		}
	}
}

// Detector padding and screenshot scale should not turn wraps into blank lines.
func TestLayoutReadingOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []Line
		want  string
	}{
		{"tight selection", []Line{
			line("按下快捷键后可以直接", 11, 8, 200, 21), line("输入待查询的词组。", 10, 27, 180, 21),
		}, "按下快捷键后可以直接输入待查询的词组。"},
		// A moderately larger title used to join the body and distort its right margin.
		{"medium heading", []Line{
			line("Getting started with Sotto", 0, 0, 345, 28),
			line("Install the app and open it.", 0, 34, 300, 20),
			line("Then select some text.", 0, 59, 255, 20),
		}, "Getting started with Sotto\n\nInstall the app and open it. Then select some text."},
		// A heading's last word used to override its size and position.
		{"heading ending in a preposition", []Line{
			line("How to sign in", 0, 0, 200, 28),
			line("Open the app and select", 0, 34, 220, 20),
			line("your account.", 0, 53, 125, 19),
		}, "How to sign in\n\nOpen the app and select your account."},
		// Uneven detector padding used to turn a line of prose into a heading.
		{"tall middle row", []Line{
			line("You can change the default language", 0, 0, 310, 20),
			line("without closing the document", 0, 24, 280, 28),
			line("or losing your place.", 0, 56, 200, 20),
		}, "You can change the default language without closing the document or losing your place."},
		{"tall first row", []Line{
			line("You can change the default language", 7, 9, 610, 51),
			line("without closing the document.", 16, 66, 481, 36),
		}, "You can change the default language without closing the document."},
		{"tall link label", []Line{
			line("导入词库前请先核对文件格式，详见[导入指南]", 12, 7, 548, 43),
			line("(https://docs.test/import)。", 15, 51, 362, 30),
		}, "导入词库前请先核对文件格式，详见[导入指南](https://docs.test/import)。"},
		{"tall instruction", []Line{
			line("请在设置中打开", 0, 0, 150, 28), line("自动更新功能", 0, 33, 140, 20),
		}, "请在设置中打开\n自动更新功能"},
		{"tall row before proper noun", []Line{
			line("This works on", 0, 0, 150, 28), line("Windows and macOS.", 0, 33, 140, 20),
		}, "This works on Windows and macOS."},
		// Two unpunctuated rows alone can be indistinguishable from controls.
		{"short instruction", []Line{
			line("请在设置中打开", 0, 0, 150, 20), line("自动更新功能", 0, 25, 140, 20),
		}, "请在设置中打开\n自动更新功能"},
		{"short sequence", []Line{
			line("请先打开设置", 0, 0, 150, 20), line("然后选择语言", 0, 25, 140, 20),
		}, "请先打开设置\n然后选择语言"},
		// A previous wrap establishes a paragraph and confirms its right margin.
		{"short sequence within prose", []Line{
			line("要更改界面语言，", 0, 0, 152, 20), line("先打开设置面板", 0, 25, 150, 20),
			line("再选择语言", 0, 50, 100, 20),
		}, "要更改界面语言，先打开设置面板再选择语言"},
		{"short row with room left", []Line{
			line("要更改界面语言，", 0, 0, 170, 20), line("先打开设置面板", 0, 25, 140, 20),
			line("再选择语言", 0, 50, 100, 20),
		}, "要更改界面语言，先打开设置面板\n再选择语言"},
		{"wrapped platform names", []Line{
			line("This works on", 0, 0, 150, 20), line("Windows and macOS.", 0, 25, 140, 20),
		}, "This works on Windows and macOS."},
		{"wide platform names", []Line{
			line("This works on", 0, 0, 125, 20), line("Windows and macOS.", 0, 25, 190, 20),
		}, "This works on Windows and macOS."},
		{"wrapped language", []Line{
			line("The default is", 0, 0, 150, 20), line("English.", 0, 25, 140, 20),
		}, "The default is English."},
		// A punctuated prompt used to get attached to the preceding control.
		{"action and question", []Line{
			line("Copy the translation", 0, 0, 210, 20), line("Need help?", 0, 25, 120, 20),
		}, "Copy the translation\nNeed help?"},
		{"action and hint", []Line{
			line("Copy the translation", 0, 0, 210, 20), line("Sign in first.", 0, 25, 140, 20),
		}, "Copy the translation\nSign in first."},
		{"indented instructions", []Line{
			line("清理历史前，请先检查", 44, 8, 210, 21), line("保留期限。", 2, 37, 105, 21),
			line("删除本地记录以后，", 44, 66, 189, 21), line("需要重新查询。", 2, 95, 147, 21),
		}, "清理历史前，请先检查保留期限。\n\n删除本地记录以后，需要重新查询。"},
		{"short prompt", []Line{
			line("同步词库", 14, 8, 96, 24), line("需要登录。", 14, 38, 120, 24),
		}, "同步词库需要登录。"},
		{"adjacent controls", []Line{
			line("自动复制原文", 15, 7, 144, 24), line("启动后检查更新", 15, 38, 168, 24),
		}, "自动复制原文\n启动后检查更新"},
		// Cropping the same menu to two rows used to merge the controls.
		{"cropped settings menu", []Line{
			line("开机时自动启动", 0, 0, 140, 20), line("保存翻译历史", 0, 25, 120, 20),
		}, "开机时自动启动\n保存翻译历史"},
		{"equal width controls", []Line{
			line("保存翻译历史", 0, 25, 120, 20), line("选择目标语言", 0, 50, 120, 20),
		}, "保存翻译历史\n选择目标语言"},
		{"parallel prompts", []Line{
			line("请输入用户名", 0, 0, 120, 20), line("请输入密码", 0, 25, 100, 20),
		}, "请输入用户名\n请输入密码"},
		{"compact settings menu", []Line{
			line("开机时自动启动", 0, 0, 140, 20), line("保存翻译历史", 0, 25, 120, 20),
			line("选择目标语言", 0, 50, 120, 20),
		}, "开机时自动启动\n保存翻译历史\n选择目标语言"},
		// Control labels and wrapped sentences can have the same left margin.
		{"settings menu", []Line{
			line("复制译文到剪贴板", 20, 18, 284, 36), line("开机时自动启动", 20, 70, 250, 36),
			line("保存翻译历史", 20, 122, 214, 36), line("选择目标语言", 20, 174, 214, 36),
		}, "复制译文到剪贴板\n开机时自动启动\n保存翻译历史\n选择目标语言"},
		{"actions with a tall first box", []Line{
			line("Copy the translation", 7, 9, 344, 51), line("Translate again", 17, 69, 242, 39), line("Clear history", 17, 123, 203, 36),
		}, "Copy the translation\nTranslate again\nClear history"},
		{"ragged column", []Line{
			line("You can change the default language", 7, 9, 610, 51), line("without closing the document", 16, 60, 481, 51),
			line("or losing your place.", 14, 123, 329, 36),
		}, "You can change the default language without closing the document or losing your place."},
		{"word too long for margin", []Line{
			line("Adjust the panel", 6, 7, 145, 18), line("transparency after pinning.", 7, 30, 241, 18),
		}, "Adjust the panel transparency after pinning."},
		{"room for next word", []Line{
			line("Adjust the panel", 6, 7, 145, 18), line("to fit the selected area.", 7, 30, 241, 18),
		}, "Adjust the panel\nto fit the selected area."},
		{"room after sentence", []Line{
			line("Your notes are saved.", 5, 9, 183, 17), line("Select a term for pronunciation.", 5, 31, 296, 17),
		}, "Your notes are saved.\n\nSelect a term for pronunciation."},
		{"loose line spacing", []Line{
			line("Some entries stay available", 9, 8, 239, 18), line("after the app closes.", 9, 41, 210, 18),
		}, "Some entries stay available after the app closes."},
		{"different paragraph widths", []Line{
			line("The keyboard shortcut applies in all applications.", 5, 6, 449, 25),
			line("You can pin the result above other items", 5, 52, 350, 25),
			line("and dismiss the panel when you are finished.", 5, 83, 420, 25),
		}, "The keyboard shortcut applies in all applications.\n\nYou can pin the result above other items and dismiss the panel when you are finished."},
		{"paragraph gap", []Line{
			line("Look up the selection", 11, 6, 193, 19), line("in the local glossary.", 11, 30, 193, 19),
			line("Clear recent queries.", 11, 64, 193, 19),
		}, "Look up the selection in the local glossary.\n\nClear recent queries."},
		{"aligned prose", []Line{
			line("Press the shortcut", 6, 44, 174, 18), line("to start typing", 6, 67, 155, 18), line("in a panel.", 6, 90, 110, 18),
			line("Select a sentence", 273, 44, 173, 18), line("to read the result", 273, 67, 171, 18), line("near the mouse.", 273, 90, 135, 18),
		}, "Press the shortcut to start typing in a panel.\n\nSelect a sentence to read the result near the mouse."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, scale := range []float64{1, 1.5, 2} {
				input := slices.Clone(tc.lines)
				for i := range input {
					for j, p := range input[i].Quad {
						input[i].Quad[j] = Point{X: p.X * scale, Y: p.Y * scale}
					}
				}
				slices.Reverse(input)
				doc, err := Layout(input, LayoutOptions{})
				if err != nil || doc.Text != tc.want {
					t.Fatalf("scale %g: got %q, want %q, err %v", scale, doc.Text, tc.want, err)
				}
			}
		})
	}
}

func TestLayoutCroppedHeading(t *testing.T) {
	// Cropping out the last body row used to merge a title with the first
	// sentence. With less evidence keep a line break instead of a blank line.
	for _, tc := range []struct {
		title, body, tail     string
		titleWidth, bodyWidth float64
	}{
		{"账户与隐私设置", "你可以随时修改。", "也可以稍后再试。", 196, 160},
		{"Getting started with Sotto", "Install the app and open it.", "Then select some text.", 345, 300},
	} {
		for _, scale := range []float64{1, 1.5, 2} {
			for _, delta := range []float64{-1, 0, 1} {
				lines := []Line{
					line(tc.title, 0, 0, (tc.titleWidth+delta)*scale, (28+delta)*scale),
					line(tc.body, 0, 33*scale, (tc.bodyWidth-delta)*scale, 20*scale),
					line(tc.tail, 0, 58*scale, (tc.bodyWidth-20)*scale, 20*scale),
				}
				for i, sep := range []string{"\n", "\n\n"} {
					count := i + 2
					doc, err := Layout(lines[:count], LayoutOptions{})
					if err != nil || !strings.HasPrefix(doc.Text, tc.title+sep+tc.body) {
						t.Errorf("%q, %d lines, scale %g, delta %g: got %q, err %v", tc.title, count, scale, delta, doc.Text, err)
					}
				}
			}
		}
	}
}

func TestLayoutShortRowBoundaries(t *testing.T) {
	// Changing a verb used to change the break, or even turn the first row
	// into a heading. Small box variations should not decide ambiguous pairs.
	for _, tc := range []struct{ first, second, sep string }{
		{"请在设置中打开", "自动更新功能", "\n"},
		{"在设置中打开", "自动更新功能", "\n"},
		{"点击此处查看", "完整使用说明", "\n"},
		{"开机时自动启动", "保存翻译历史", "\n"},
		{"开启消息提醒", "需要帮助？", "\n"},
		{"请在设置中打开", "自动更新功能。", ""},
		{"在设置中打开", "自动更新功能。", ""},
		{"点击此处查看", "完整使用说明。", ""},
		{"This works on", "Windows and macOS.", " "},
		{"This app supports", "Windows and macOS.", " "},
		{"Keep alerts on", "Need help?", "\n"},
		{"Keep alerts on", "Sign in first.", "\n"},
		{"設定画面から", "言語を選択。", ""},
		{"自動更新", "言語設定", "\n"},
		{"설정 화면에서", "언어를 선택하세요.", " "},
		{"자동 업데이트", "언어 설정", "\n"},
	} {
		for _, h := range []float64{20, 28} {
			for _, delta := range []float64{-2, 0, 2} {
				lines := []Line{
					line(tc.first, 4, 0, 150, h),
					line(tc.second, 4+delta, h+5+delta, 140+delta, 20),
				}
				doc, err := Layout(lines, LayoutOptions{})
				if err != nil || doc.Text != tc.first+tc.sep+tc.second {
					t.Errorf("%q / %q (height %g, delta %g): got %q, err %v", tc.first, tc.second, h, delta, doc.Text, err)
				}
			}
		}
	}
}

func TestLayoutMissingBulletSpace(t *testing.T) {
	// OCR sometimes dropped just one marker space, adding a blank line
	// between two items. Keep the recognized text intact in either order.
	for _, tc := range []struct {
		first, second string
		x, y          float64
		list          bool
	}{
		{"-完整气泡模式：显示原文。", "- 简约翻译模式：只显示译文。", 2, 36, true},
		{"- 完整气泡模式", "-简约翻译模式", 0, 36, true},
		{"-完整气泡模式", "-简约翻译模式", 0, 36, true},
		{"-コピー", "-번역", 0, 36, true},
		{"-负数", "- 下一项", 24, 36, false},
		{"-负数", "- 下一项", 0, 43, false},
		{"-负数", "* 下一项", 0, 36, false},
		{"-123", "- 下一项", 0, 36, false},
		{"-1.5°C", "- 下一项", 0, 36, false},
		{"--verbose", "- 下一项", 0, 36, false},
		{"-error", "- 下一项", 0, 36, false},
	} {
		lines := []Line{line(tc.second, tc.x, tc.y, 280, 22), line(tc.first, 0, 0, 240, 22)}
		doc, err := Layout(lines, LayoutOptions{})
		sep := "\n\n"
		if tc.list {
			sep = "\n"
		}
		if err != nil || doc.Text != tc.first+sep+tc.second || len(doc.Blocks) != 2 ||
			(doc.Blocks[0].Kind == "list") != tc.list || doc.Blocks[1].Kind != "list" {
			t.Errorf("%q at (%g, %g): got %+v, err %v", tc.first, tc.x, tc.y, doc, err)
		}
	}
}

func TestLayoutListContinuation(t *testing.T) {
	// A hanging indent belongs to the same instruction until the next marker.
	lines := []Line{
		line("1. Choose a language", 8, 12, 186, 21), line("for the source text", 32, 39, 166, 21),
		line("in the menu.", 32, 66, 112, 21), line("2. Pin the result", 8, 93, 155, 21),
		line("The panel stays visible.", 8, 120, 206, 21),
	}
	doc, err := Layout(lines, LayoutOptions{})
	if err != nil || doc.Text != "1. Choose a language for the source text in the menu.\n2. Pin the result\n\nThe panel stays visible." ||
		len(doc.Blocks) != 3 || !reflect.DeepEqual(doc.Blocks[0].Rows, [][]int{{0}, {1}, {2}}) {
		t.Fatalf("list %+v, err %v", doc, err)
	}
}

func TestLayoutNumberedListWithWrappedLink(t *testing.T) {
	// OCR can mix full-width and ASCII markers in one list. The label and
	// its URL used to become separate paragraphs when the first box was tall.
	for _, tc := range []struct{ first, second, label string }{
		{"1．", "2.", "［导入指南］"},
		{"1.", "2．", "[导入指南]"},
		{"１）", "２、", "【导入指南】"},
	} {
		first := tc.first + "导入词库前请先核对文件格式，详见" + tc.label
		url := "(https://docs.test/import)。"
		second := tc.second + "选择需要使用的词库。"
		lines := []Line{
			line(first, 12, 7, 548, 43),
			line(url, 15, 51, 362, 30),
			line(second, 12, 84, 270, 30),
		}
		doc, err := Layout(lines, LayoutOptions{})
		if err != nil || doc.Text != first+url+"\n"+second || len(doc.Blocks) != 2 ||
			doc.Blocks[0].Kind != "list" || doc.Blocks[1].Kind != "list" {
			t.Errorf("got %+v, err %v", doc, err)
		}
	}
}

// In a narrow editor a full stop may land at the right edge of a wrapped
// list item. The next sentence still belongs to the same translation block.
func TestLayoutFlushListSentence(t *testing.T) {
	lines := []Line{
		line("- Hold Space to view the", 0, 0, 232, 18),
		line("original selected image.", 0, 24, 230, 18),
		line("Copy follows your choice.", 0, 48, 236, 18),
		line("- Save the translation.", 0, 72, 215, 18),
	}
	doc, err := Layout(lines, LayoutOptions{})
	want := "- Hold Space to view the original selected image. Copy follows your choice.\n- Save the translation."
	if err != nil || doc.Text != want || len(doc.Blocks) != 2 || len(doc.Blocks[0].Rows) != 3 {
		t.Fatalf("got %+v, err %v", doc, err)
	}
	for _, next := range []Line{
		line("Next section", 0, 48, 116, 18),
		line("Copy follows your choice.", 0, 54, 236, 18),
	} {
		lines[2] = next
		doc, err := Layout(lines[:3], LayoutOptions{})
		if err != nil || len(doc.Blocks) != 2 || doc.Blocks[1].Text != next.Text {
			t.Fatalf("absorbed a separate paragraph: %+v, err %v", doc, err)
		}
	}
}

func TestLayoutFlushListContinuation(t *testing.T) {
	// A soft wrap in a plain-text editor can start under the marker itself.
	// The last word may be capitalized and occupy just a fraction of the row.
	lines := []Line{
		line("- **History**: reopen a saved entry from the recent", 28, 12, 612, 28),
		line("queries menu or", 31, 46, 192, 30), line("use the shortcut.", 223, 49, 202, 24),
		line("- **Speech**: choose a voice", 28, 83, 360, 24), line("for reading aloud in", 387, 83, 286, 27),
		line("Japanese.", 31, 119, 115, 22),
		line("The voice can be changed later.", 28, 151, 407, 26),
	}
	doc, err := Layout(lines, LayoutOptions{})
	want := "- **History**: reopen a saved entry from the recent queries menu or use the shortcut.\n" +
		"- **Speech**: choose a voice for reading aloud in Japanese.\n\nThe voice can be changed later."
	if err != nil || doc.Text != want || len(doc.Blocks) != 3 {
		t.Fatalf("got %q (%d blocks), want %q, err %v", doc.Text, len(doc.Blocks), want, err)
	}
	for i, rows := range [][][]int{{{0}, {1, 2}}, {{3, 4}, {5}}} {
		if b := doc.Blocks[i]; b.Kind != "list" || !reflect.DeepEqual(b.Rows, rows) {
			t.Fatalf("item %d: %+v", i, b)
		}
	}
}

func TestLayoutUnevenWordBoxes(t *testing.T) {
	// Short words can have much tighter boxes than the rest of the line.
	// Sorting those boxes into a row of their own moved words past the sentence.
	lines := []Line{
		line("- **Voice**:", 28, 80, 166, 27),
		line("choose", 204, 89, 80, 15),
		line("a default voice for reading text in", 294, 80, 510, 33),
		line("Japanese.", 31, 120, 116, 21),
	}
	for range 2 {
		doc, err := Layout(lines, LayoutOptions{})
		if err != nil || doc.Text != "- **Voice**: choose a default voice for reading text in Japanese." ||
			len(doc.Blocks) != 1 || doc.Blocks[0].Kind != "list" {
			t.Errorf("got %q (%d blocks), err %v", doc.Text, len(doc.Blocks), err)
		}
		slices.Reverse(lines)
	}
}

func TestLayoutNarrowReadingColumns(t *testing.T) {
	// Aligned prose used to become six independent cells in a narrow viewport.
	for _, tc := range []struct {
		left, right []string
		space       string
	}{
		{[]string{"The audio is available", "while the reader keeps", "the note in the panel"},
			[]string{"The recent entries stay", "on this device until", "you clear the history"}, " "},
		{[]string{"正在朗读的段落会在", "窗口关闭之后继续播放", "直到用户主动停止朗读"},
			[]string{"最近查询的词条保存在", "当前设备的历史记录中", "方便随时查看原文"}, ""},
	} {
		for _, width := range []float64{210, 252, 253, 320} {
			var lines []Line
			for i := range tc.left {
				y := float64(5 + i*27)
				lines = append(lines, line(tc.right[i], 410, y, width, 18), line(tc.left[i], 10, y, width, 18))
			}
			doc, err := Layout(lines, LayoutOptions{})
			want := strings.Join(tc.left, tc.space) + "\n\n" + strings.Join(tc.right, tc.space)
			if err != nil || len(doc.Blocks) != 2 || doc.Text != want {
				t.Errorf("width %g: got %q (%d blocks), want %q, err %v", width, doc.Text, len(doc.Blocks), want, err)
			}
		}
	}
}

func TestLayoutLowercaseGrid(t *testing.T) {
	// Lowercase labels can look like continuations but still share a baseline.
	var lines []Line
	for i, pair := range [][2]string{
		{"copy the source", "copy the result"},
		{"read the source", "read the result"},
		{"save the source", "save the result"},
	} {
		y := float64(5 + i*27)
		lines = append(lines, line(pair[0], 10, y, 141, 18), line(pair[1], 174, y, 141, 18))
	}
	doc, err := Layout(lines, LayoutOptions{})
	if err != nil || len(doc.Blocks) != len(lines) {
		t.Fatalf("grid %+v, err %v", doc, err)
	}
	for i, b := range doc.Blocks {
		if b.Text != lines[i].Text {
			t.Fatalf("cell %d: got %q, want %q", i, b.Text, lines[i].Text)
		}
	}
}

func TestLayoutShortcutGrid(t *testing.T) {
	// Controls in a grid can be separated by less than a normal word gap.
	// Their icons and word fragments must stay attached to the right control.
	labels := [][2]string{{"Copy source text", "Copy the result"}, {"Speak this phrase", "Pause the audio"}, {"Search for terms", "Clear the search"}, {"Pin this result", "Close this panel"}}
	for _, pitch := range []float64{194, 255} {
		var lines []Line
		var want []string
		for i, pair := range labels {
			y := float64(9 + i*36)
			lines = append(lines, line("●", 7, y, 16, 22), line(pair[0], 46, y, 129, 22))
			first, rest, _ := strings.Cut(pair[1], " ")
			lines = append(lines, line(first, pitch+7, y, 55, 22), line(rest, pitch+69, y, 100, 22))
			want = append(want, "● "+pair[0], pair[1])
		}
		doc, err := Layout(lines, LayoutOptions{})
		if err != nil || len(doc.Blocks) != len(want) {
			t.Fatalf("pitch %g: %+v, err %v", pitch, doc, err)
		}
		var got []string
		for _, block := range doc.Blocks {
			got = append(got, block.Text)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("pitch %g: got %q, want %q", pitch, got, want)
		}
	}
}

// A soft wrap inside a compound used to turn the tail of a list item
// into a separate paragraph, translated and sized independently.
func TestLayoutWrappedCompound(t *testing.T) {
	for _, tc := range []struct{ left, right, word string }{
		{"drag-to-", "reposition,", "drag-to-reposition,"},
		{"side-", "by-side", "side-by-side"},
		{"end-to‐", "end", "end-to‐end"},
	} {
		lines := []Line{
			line("• Display translated text", 0, 0, 243, 20),
			line("with support for "+tc.left, 18, 28, 231, 20),
			line(tc.right+" while reading.", 18, 56, 210, 20),
			line("• Save the image.", 0, 84, 160, 20),
		}
		doc, err := Layout(lines, LayoutOptions{})
		want := "• Display translated text with support for " + tc.word + " while reading.\n• Save the image."
		if err != nil || doc.Text != want || len(doc.Blocks) != 2 || len(doc.Blocks[0].Rows) != 3 {
			t.Errorf("%s: got %+v, err %v", tc.word, doc, err)
		}
	}
}

func TestLayoutLiteralHyphens(t *testing.T) {
	// Never let a possible dictionary hit rewrite a command, path or code sample.
	options := LayoutOptions{KnownWord: func(word string) bool {
		t.Fatalf("unexpected lookup %q", word)
		return false
	}}
	for _, first := range []string{"https://notes.test/navi-", "~/Library/navi-", "const navi-", "item_navi-", "sotto --navi-", "sotto --go-to-", "See /path/go-to-", "Use drag--to-"} {
		lines := []Line{line(first, 6, 3, 193, 21), line("gation", 6, 32, 69, 21)}
		doc, err := Layout(lines, options)
		if err != nil || len(doc.Blocks) != 2 || doc.Blocks[0].Text != first || doc.Blocks[1].Text != "gation" {
			t.Fatalf("literal %q, err %v", doc.Text, err)
		}
	}
	options.PreserveLines = true
	doc, err := Layout([]Line{line("navi-", 7, 9, 54, 21), line("gation", 7, 36, 73, 21)}, options)
	if err != nil || doc.Text != "navi-\ngation" {
		t.Fatalf("verbatim %q, err %v", doc.Text, err)
	}
}
