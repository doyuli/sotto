package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/translate"
)

func TestSettingsMagpieSelectsAndEnablesModel(t *testing.T) {
	// A locked keyring must not hide a keyless service. Several models still require a choice.
	cfg := config.Default()
	cfg.Services = cfg.Services.Reorder("openai", "magpie")
	cfg.Services = cfg.Services.WithEnabled("openai")
	invalidated := make(chan struct{}, 1)
	saved := make(chan config.Settings, 1)
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		SaveSettings: func(s config.Settings) error {
			cfg = s
			saved <- s
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, errors.New("keyring locked") },
		DiscoverMagpie: func(_ context.Context, port int) (translate.MagpieGateway, error) {
			if port == 0 {
				port = 3425
			}
			return translate.MagpieGateway{Port: port, Models: []string{"workbuddy/auto", "group/translation"}}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			if name != "magpie" {
				t.Errorf("saving unexpected service: %q", name)
			}
			if changes.Port != nil {
				cfg.Services.Find("magpie").Port, _ = strconv.Atoi(*changes.Port)
			}
			if changes.Model != nil {
				cfg.Services.Find("magpie").Model = *changes.Model
			}
			return ServiceSaveResult{}, nil
		},
		Invalidate: func() {
			select {
			case invalidated <- struct{}{}:
			default:
			}
		},
	})
	defer v.Dispose()
	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	await := func(ready func() bool) {
		t.Helper()
		for {
			v.mu.Lock()
			ok := ready()
			v.mu.Unlock()
			if ok {
				return
			}
			select {
			case <-invalidated:
			case <-deadline.Done():
				t.Fatal("Magpie settings did not settle")
			}
		}
	}
	await(func() bool { return v.credentialErrors[""] != "" && v.magpie.gateway.Port == 3425 })
	tt := ui.NewTester(v.Render, 660, 600)
	tt.Frame()
	// An unreadable keyring leaves the enabled OpenAI service unconfirmed.
	if slices.ContainsFunc(tt.Texts(), func(text string) bool { return strings.Contains(text, "还没有启用的服务") }) {
		t.Fatal("reported no enabled services while credentials were unknown")
	}
	if _, ok := tt.Find("启用Magpie"); ok {
		t.Fatal("Magpie can be enabled without choosing among several models")
	}
	settingsClick(t, tt, "Magpie")
	// Adjacent form controls used to have different heights.
	port, hasPort := tt.Find("编辑端口")
	model, hasModel := tt.Find("选择 Magpie 模型")
	if !hasPort || !hasModel || port.H != model.H {
		t.Fatalf("inconsistent field heights: port=%+v, model=%+v", port, model)
	}
	settingsClick(t, tt, "编辑端口")
	tt.Type("4425")
	settingsClick(t, tt, "保存配置")
	await(func() bool { return v.magpie.gateway.Port == 4425 && !v.serviceSaving["magpie"] })
	tt.Frame()
	settingsClick(t, tt, "选择 Magpie 模型")
	settingsClick(t, tt, "group/translation")
	settingsClick(t, tt, "保存配置")
	await(func() bool { return v.settings.Services.Find("magpie").Model == "group/translation" })
	tt.Frame()
	settingsClick(t, tt, "启用Magpie")
	select {
	case got := <-saved:
		if got.Services.MagpieOptions() != (config.MagpieOptions{Port: 4425, Model: "group/translation"}) ||
			!got.Services.IsEnabled("magpie") {
			t.Fatalf("saved Magpie options: %+v; enabled: %v", got.Services.MagpieOptions(), got.Services.EnabledIDs())
		}
	case <-deadline.Done():
		t.Fatal("Magpie enablement was not saved")
	}
}

func TestSettingsMagpieRefreshesPortAfterQueuedWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A queued settings write used to defer the port readback past its only refresh.
		cfg := config.Default()
		ports := make(chan int, 3)
		saving, release := make(chan struct{}), make(chan struct{})
		v := NewView(TabServices, cfg, Actions{
			GetSettings: func() config.Settings { return cfg },
			SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
				close(saving)
				<-release
				cfg.Services.Find("magpie").Port, _ = strconv.Atoi(*changes.Port)
				return ServiceSaveResult{}, nil
			},
			SaveSettings: func(next config.Settings) error {
				cfg = next
				return nil
			},
			DiscoverMagpie: func(_ context.Context, port int) (translate.MagpieGateway, error) {
				ports <- port
				return translate.MagpieGateway{Port: port, Models: []string{"group/translation"}}, nil
			},
		})
		defer v.Dispose()
		synctest.Wait()
		if len(ports) != 1 || <-ports != 0 {
			t.Fatal("expected an initial probe of the automatic port")
		}
		v.editMagpiePort("4425")
		v.saveService("magpie")
		<-saving
		v.mu.Lock()
		next := v.settings.Clone()
		next.Translation.TargetLanguage = "ja"
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		close(release)
		synctest.Wait()

		if len(ports) != 1 || <-ports != 4425 {
			t.Fatal("expected one probe of the newly committed port")
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		if !v.magpieReadyLocked() || v.settings.Translation.TargetLanguage != "ja" {
			t.Fatalf("queued saves were not applied: port=%d, target=%s", v.magpie.gateway.Port, v.settings.Translation.TargetLanguage)
		}
	})
}

func TestSettingsCanConfigureMagpieWithLockedKeyring(t *testing.T) {
	// Manual gateway setup must stay reachable when no keyring entries can be read.
	cfg := config.Default()
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
			cfg.Services.Find("magpie").Prompt = *changes.Prompt
			return ServiceSaveResult{}, nil
		},
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, errors.New("locked") },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "添加服务")
	settingsClick(t, tt, "配置Magpie")
	settingsClick(t, tt, "编辑自定义翻译指令")
	tt.Type("brief")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	tt.Frame()
	if cfg.Services.Find("magpie").Prompt.Translate != "brief" {
		t.Fatal("unavailable keyring prevented saving local settings")
	}
	settingsClick(t, tt, "删除Magpie")
	if !tt.HasText("移除「Magpie」的配置？") {
		t.Fatal("saved local configuration cannot be removed")
	}
}

func openMagpieForm(t *testing.T, tab Tab, actions Actions) (*View, *ui.Tester) {
	t.Helper()
	actions.Credentials = func(string) (CredentialStatus, error) { return CredentialStatus{}, nil }
	v := NewView(tab, config.Default(), actions)
	t.Cleanup(v.Dispose)
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 820, 560)
	if tab == TabOCR {
		settingsClick(t, tt, "添加在线识别服务")
		settingsClick(t, tt, "添加 OpenAI 兼容视觉模型")
	} else {
		settingsClick(t, tt, "添加服务")
		settingsClick(t, tt, "添加OpenAI 兼容服务")
	}
	waitMagpieDiscovery(t, v, tt)
	return v, tt
}

func waitMagpieDiscovery(t *testing.T, v *View, tt *ui.Tester) {
	t.Helper()
	waitForCondition(t, time.Second, func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.magpie.cancel == nil
	}, "gateway discovery did not finish")
	tt.Frame()
}

func TestMagpieCompatiblePicker(t *testing.T) {
	// Choosing a gateway model must update the saved draft, including its full route ID.
	for _, tab := range []Tab{TabOCR, TabServices} {
		t.Run(string(tab), func(t *testing.T) {
			var name, url, model, key string
			v, tt := openMagpieForm(t, tab, Actions{
				DiscoverMagpie: func(context.Context, int) (translate.MagpieGateway, error) {
					return translate.MagpieGateway{Port: 4425, Models: []string{"group/text", "group/Vision"}}, nil
				},
				SaveOCR: func(e OCREdit) error {
					name, url, model, key = e.Service.Name, e.Service.BaseURL, e.Service.Model, e.Secret
					return nil
				},
				SaveService: func(id string, changes ServiceChanges) (ServiceSaveResult, error) {
					name, url, model, key = *changes.Name, *changes.BaseURL, *changes.Model, changes.Credentials[keys.OpenAIKeyFor(id)]
					return ServiceSaveResult{}, nil
				},
			})
			output := os.Getenv("SOTTO_SETTINGS_PREVIEW")
			if output != "" {
				if err := os.MkdirAll(output, 0755); err != nil {
					t.Fatal(err)
				}
				writeSettingsPreview(t, tt, filepath.Join(output, string(tab)+"-magpie-offer.png"))
			}
			settingsClick(t, tt, "使用本机 Magpie")
			tt.Frame()
			if output != "" {
				writeSettingsPreview(t, tt, filepath.Join(output, string(tab)+"-magpie.png"))
			}
			if !tt.HasText("group/text") {
				t.Fatalf("picker did not open: %v", tt.Texts())
			}
			tt.Type("vis")
			if tt.HasText("group/text") {
				t.Fatal("search did not filter models")
			}
			if tab == TabServices {
				tt.Key(0, ui.KeyEnter)
			} else {
				settingsClick(t, tt, "group/Vision")
			}
			settingsClick(t, tt, "保存配置")
			waitSettingsIdle(t, v)
			if name != "Magpie · group/Vision" || url != "http://127.0.0.1:4425/v1" || model != "group/Vision" || key != translate.MagpieClientID {
				t.Fatalf("unexpected saved name=%q url=%q model=%q", name, url, model)
			}
		})
	}
}

func TestMagpieCompatibleEndpointChange(t *testing.T) {
	// Editing the address must not forward the gateway's client ID to another endpoint.
	for _, tab := range []Tab{TabOCR, TabServices} {
		t.Run(string(tab), func(t *testing.T) {
			v, tt := openMagpieForm(t, tab, Actions{
				DiscoverMagpie: func(context.Context, int) (translate.MagpieGateway, error) {
					return translate.MagpieGateway{Port: 3425, Models: []string{"group/only"}}, nil
				},
			})
			settingsClick(t, tt, "使用本机 Magpie")
			label := "编辑模型"
			if tab == TabOCR {
				label = "编辑视觉模型"
			}
			if input, ok := tt.AccessByRole(ui.RoleComboBox, label); !ok || input.Value != "group/only" {
				t.Fatal("single model was not selected")
			}
			settingsClick(t, tt, "展开模型列表")
			if !tt.HasText("group/only") {
				t.Fatal("model list was not reopened")
			}
			tt.Key(0, ui.KeyEscape)
			settingsClick(t, tt, "编辑Base URL")
			tt.Type("x")
			v.mu.Lock()
			defer v.mu.Unlock()
			if tab == TabOCR {
				if v.ocrEditor.magpie || v.ocrEditor.edit.Secret != "" {
					t.Fatal("OCR retained gateway credentials")
				}
			} else {
				d := v.serviceDrafts[v.addingService]
				if d.magpie || len(d.credentials) != 0 {
					t.Fatal("translation retained gateway credentials")
				}
			}
		})
	}
}

func TestMagpieCompatibleRefresh(t *testing.T) {
	// A failed catalog request must still allow a manually entered route and a retry.
	var saved OCREdit
	var attempts int
	v, tt := openMagpieForm(t, TabOCR, Actions{
		DiscoverMagpie: func(context.Context, int) (translate.MagpieGateway, error) {
			attempts++
			switch attempts {
			case 2:
				return translate.MagpieGateway{Port: 3425, Models: []string{"group/one", "group/two"}}, nil
			case 4:
				return translate.MagpieGateway{Port: 4425, Models: []string{"group/new"}}, nil
			default:
				return translate.MagpieGateway{Port: 3425}, errors.New("catalog offline")
			}
		},
		SaveOCR: func(e OCREdit) error { saved = e; return nil },
	})
	settingsClick(t, tt, "编辑服务名称")
	tt.Type("Local")
	settingsClick(t, tt, "使用本机 Magpie")
	settingsClick(t, tt, "编辑视觉模型")
	tt.Type("custom")
	// A second catalog error should leave the last usable suggestions available.
	for range 2 {
		settingsClick(t, tt, "刷新模型")
		waitMagpieDiscovery(t, v, tt)
		settingsClick(t, tt, "展开模型列表")
		if !tt.HasText("group/one") {
			t.Fatal("refresh lost the last successful model list")
		}
		tt.Key(0, ui.KeyEscape)
	}
	settingsClick(t, tt, "刷新模型")
	waitMagpieDiscovery(t, v, tt)
	settingsClick(t, tt, "更新地址")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	if saved.Service.BaseURL != "http://127.0.0.1:4425/v1" || saved.Service.Name != "Local" || saved.Service.Model != "custom" {
		t.Fatalf("unexpected draft after changing ports: %q %q %q", saved.Service.BaseURL, saved.Service.Name, saved.Service.Model)
	}
}
