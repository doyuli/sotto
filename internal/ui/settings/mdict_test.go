package settings

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/translate"
)

func TestMDictSettingsImportsAndRemovesABook(t *testing.T) {
	// The existing dictionary drawer owns import status and updates its list
	// after the background action settles.
	cfg := config.Default()
	cfg.Services.Order = []string{"dictionary"}
	cfg.Services.Enabled = []string{"dictionary"}
	started, release := make(chan struct{}), make(chan struct{})
	removed := make(chan string, 1)
	const source = "/tmp/原始词典.mdx"
	v := NewView(TabServices, cfg, Actions{
		ChangeMDict: func(ctx context.Context, remove string) ([]translate.MDictBook, error) {
			if remove != "" {
				removed <- remove
				return nil, nil
			}
			close(started)
			select {
			case <-release:
				return []translate.MDictBook{{ID: "japanese", Title: "日汉双解学习词典", Path: source}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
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
	name, ok := tt.Find("日汉双解学习词典")
	if !ok {
		t.Fatal("imported dictionary name is missing")
	}
	tt.Move(name.X+3, name.Y+name.H/2)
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
}
