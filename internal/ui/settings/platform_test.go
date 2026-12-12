package settings

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/mdict"
)

func writeSettingsPreview(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsPlatformShortcutPresentation(t *testing.T) {
	themes, widths := []bool{false}, []int{780}
	if os.Getenv("SOTTO_SETTINGS_PREVIEW") != "" {
		themes, widths = []bool{false, true}, []int{660, 780}
	}
	for _, dark := range themes {
		for _, width := range widths {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
				defer v.Dispose()
				tt := ui.NewTester(v.Render, width, 600)
				tt.SetDark(dark)
				tt.Frame()
				defaults := config.Default().Hotkeys
				for _, key := range []string{defaults.Panel, defaults.Ocr, defaults.Selection, defaults.MinimalTranslation} {
					if !tt.HasText(displayHotkey(key)) {
						t.Fatalf("missing native shortcut %s", displayHotkey(key))
					}
				}
				if output := os.Getenv("SOTTO_SETTINGS_PREVIEW"); output != "" {
					if err := os.MkdirAll(output, 0755); err != nil {
						t.Fatal(err)
					}
					save := func(state string) {
						t.Helper()
						name := fmt.Sprintf("settings-%d-dark-%t-%s.png", width, dark, state)
						writeSettingsPreview(t, tt, filepath.Join(output, name))
					}
					save("idle")
					if err := tt.Click("翻译面板手动设置"); err != nil {
						t.Fatal(err)
					}
					save("manual")
					if err := tt.Click("翻译面板快捷键"); err != nil {
						t.Fatal(err)
					}
					save("recording")
					v.CaptureGlobalHotkey(config.Default().Hotkeys.Selection)
					tt.Frame()
					save("conflict")
					if err := tt.Click("清除划词翻译快捷键"); err != nil {
						t.Fatal(err)
					}
					drainSettingsTasks(v)
					tt.Frame()
					save("unbound")
				}
			})
		}
	}
}

func TestSettingsPlatformGeneralAndNamingPreview(t *testing.T) {
	output := os.Getenv("SOTTO_SETTINGS_PREVIEW")
	if output == "" {
		return
	}
	if err := os.MkdirAll(output, 0755); err != nil {
		t.Fatal(err)
	}
	for _, tab := range []Tab{TabGeneral, TabNaming} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int{660, 980} {
				name := fmt.Sprintf("%s-%d-dark-%t", tab, width, dark)
				t.Run(name, func(t *testing.T) {
					v := NewView(tab, config.Default(), Actions{})
					defer v.Dispose()
					tt := ui.NewTester(v.Render, width, 700)
					tt.SetDark(dark)
					tt.Frame()
					writeSettingsPreview(t, tt, filepath.Join(output, name+".png"))
				})
			}
		}
	}
}

func TestSettingsPlatformServicesPreview(t *testing.T) {
	output := os.Getenv("SOTTO_SETTINGS_PREVIEW")
	if output == "" {
		return
	}
	if err := os.MkdirAll(output, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]int{{820, 560}, {980, 700}} {
			width, height := size[0], size[1]
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				cfg := config.Default()
				cfg.Services = append(cfg.Services, config.Service{ID: "openai-deepseek", Provider: "openai-compatible", Name: "DeepSeek", ServiceOptions: config.ServiceOptions{BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"}})
				cfg.Services = cfg.Services.WithEnabled("index-translate", "dictionary", "youdaoweb", "openai-deepseek")
				cfg = config.Normalize(cfg)
				v := NewView(TabServices, cfg, Actions{
					Credentials: func(string) (CredentialStatus, error) {
						return CredentialStatus{
							Stored:     []string{keys.OpenAIKeyFor("openai-deepseek"), keys.DeeplKey},
							Configured: []string{"openai-deepseek", "deepl"},
						}, nil
					},
					DeeplUsage: func(context.Context) (DeeplUsage, error) {
						return DeeplUsage{Used: 12000, Limit: 500000}, nil
					},
					MDictBooks: func() []mdict.Book {
						return []mdict.Book{
							{ID: "oxford", Title: "牛津高阶英汉双解词典", Path: "/Users/demo/Dicts/oald.mdx"},
							{ID: "extended", Title: "OALDPEX En-Cn 精装版反查 V2026.11.23 · 英汉双解与例句", Path: "/Users/demo/Dicts/extended.mdx"},
							{ID: "ja", Title: "日汉双解学习词典 第二版", Path: "/Users/demo/Dicts/jp.mdx"},
							{ID: "de", Title: "朗氏德汉双解大词典（修订版）", Path: "/Users/demo/Dicts/de.mdx", Unavailable: true},
							{ID: "concise", Title: "简明英汉词典", Path: "/Users/demo/Dicts/concise.mdx"},
						}
					},
					ImportMDict: func(context.Context, string) error { return nil },
				})
				defer v.Dispose()
				waitSettingsIdle(t, v)
				tt := ui.NewTester(v.Render, width, height)
				tt.SetDark(dark)
				tt.Frame()
				save := func(state string) {
					t.Helper()
					name := fmt.Sprintf("services-%d-dark-%t-%s.png", width, dark, state)
					writeSettingsPreview(t, tt, filepath.Join(output, name))
				}
				save("bilibili")
				if width == 980 {
					settingsClick(t, tt, "Google")
					save("google")
				}
				settingsClick(t, tt, "词典")
				drainSettingsTasks(v)
				tt.Frame()
				save("dictionary")
				settingsClick(t, tt, "DeepSeek")
				save("selected")
				settingsScrollClick(t, tt, "自定义模式", width, height)
				tt.Scroll(float32(width)-44, float32(height)/2, 0, 240)
				settingsScrollClick(t, tt, "编辑自定义提示词", width, height)
				tt.Type("请用 {{target}} 解释以下内容：\n\n{{text}}")
				save("custom")
				settingsClick(t, tt, "填入内置模板")
				save("templates")
				tt.Key(0, ui.KeyEscape)
				settingsClick(t, tt, "添加服务")
				save("add-catalog")
				settingsClick(t, tt, "添加OpenAI 兼容服务")
				save("add-openai")
			})
		}
	}
}
