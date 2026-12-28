package settings

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/dictionary/mdict"
)

func TestMDictSettingsScrollsToLastBook(t *testing.T) {
	// A compact detail card still needs to scroll when the list exceeds the window.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	var books []mdict.Book
	for i := range 16 {
		title := fmt.Sprintf("第 %d 本英汉双解词典 · 补充例句与习语扩展版", i+1)
		books = append(books, mdict.Book{ID: fmt.Sprint(i), Title: title})
	}
	last := books[len(books)-1]
	removed := ""
	v := NewView(TabServices, cfg, Actions{
		MDictBooks:  func() []mdict.Book { return books },
		ImportMDict: func(context.Context, string) error { return nil },
		RemoveMDict: func(id string) error {
			removed = id
			return nil
		},
	})
	t.Cleanup(v.Dispose)
	const width, height = 820, 560
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	drainSettingsTasks(v)
	tt.Frame()
	tt.Scroll(ui.Point{X: width - 48, Y: height / 2}, 0, 1000)
	settingsClick(t, tt, "移除"+last.Title)
	drainSettingsTasks(v)
	if removed != last.ID {
		t.Fatalf("removed book %q, want %q", removed, last.ID)
	}
}

func TestMDictSettingsImportsAndRemovesABook(t *testing.T) {
	// The existing dictionary drawer owns import status and updates its list
	// after the background action settles.
	cfg := config.Default()
	cfg.Services = cfg.Services.Reorder("dictionary")
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	started, release := make(chan struct{}), make(chan struct{})
	removed := make(chan string, 1)
	const source = "/tmp/原始词典.mdx"
	var books []mdict.Book // Accessed only on the settings queue.
	v := NewView(TabServices, cfg, Actions{
		MDictBooks: func() []mdict.Book { return books },
		ImportMDict: func(ctx context.Context, id string) error {
			close(started)
			select {
			case <-release:
				books = []mdict.Book{{ID: "japanese", Title: "日汉双解学习词典", Path: source}}
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		RemoveMDict: func(id string) error {
			removed <- id
			books = nil
			return nil
		},
	})
	t.Cleanup(v.Dispose)
	tt := ui.NewTester(v.Render, 780, 680)
	settingsClick(t, tt, "词典")
	settingsClick(t, tt, "导入 MDX 词典")
	<-started
	tt.Frame()
	if !tt.HasText("正在处理词典…") {
		t.Fatal("import status missing while the worker is busy")
	}
	close(release)
	drainSettingsTasks(v)
	tt.Frame()
	if !tt.HasText("已导入 1 本") {
		t.Fatal("dictionary count did not update after import")
	}
	name, ok := tt.Find("日汉双解学习词典")
	if !ok {
		t.Fatal("imported dictionary name is missing")
	}
	tt.MoveTo(ui.Point{X: name.X + 3, Y: name.Y + name.H/2})
	tt.Advance(time.Second)
	if !tt.HasText(source) {
		t.Fatalf("hover did not show the original path: %v", tt.Texts())
	}
	settingsClick(t, tt, "移除日汉双解学习词典")
	drainSettingsTasks(v)
	tt.Frame()
	if got := <-removed; got != "japanese" || tt.HasText("日汉双解学习词典") {
		t.Fatalf("removed %q, view = %v", got, tt.Texts())
	}
	if tt.HasText("已导入 1 本") {
		t.Fatal("dictionary count remained after removing the last book")
	}
}

func TestMDictSettingsRelocatesUnavailableBook(t *testing.T) {
	// Losing a file outside Sotto used to leave a healthy-looking settings row.
	cfg := config.Default()
	cfg.Services = cfg.Services.Reorder("dictionary")
	cfg.Services = cfg.Services.WithEnabled(cfg.Services.IDs()...)
	book := mdict.Book{ID: "book", Title: "英汉词典", Path: "/original/book.mdx"}
	var selected []string
	v := NewView(TabServices, cfg, Actions{
		MDictBooks: func() []mdict.Book { return []mdict.Book{book} },
		ImportMDict: func(ctx context.Context, id string) error {
			selected = append(selected, id)
			if len(selected) == 2 { // The first file picker was canceled.
				book.Path, book.Unavailable = "/moved/book.mdx", false
			}
			return nil
		},
	})
	t.Cleanup(v.Dispose)
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 780, 680)
	settingsClick(t, tt, "词典")
	drainSettingsTasks(v)
	book.Unavailable = true
	v.RefreshMDictBooks()
	drainSettingsTasks(v)
	tt.Frame()
	if !tt.HasText("路径不可用 · /original/book.mdx") {
		t.Fatal(tt.Texts())
	}
	for range 2 {
		settingsClick(t, tt, "重新定位英汉词典")
		drainSettingsTasks(v)
		tt.Frame()
	}
	if len(selected) != 2 || selected[0] != book.ID || selected[1] != book.ID || tt.HasText("路径不可用 · /original/book.mdx") {
		t.Fatalf("relocation = %v, view = %v", selected, tt.Texts())
	}
	if _, ok := tt.Find("重新定位英汉词典"); ok {
		t.Fatal("relocated file still shown as missing")
	}
}
