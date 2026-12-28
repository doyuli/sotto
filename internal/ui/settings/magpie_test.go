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
	"sotto/internal/providers/magpie"
)

func TestSettingsMagpieDiscoveryPerWindow(t *testing.T) {
	// Switching tabs used to cancel an in-flight probe and refetch the catalog for each form.
	synctest.Test(t, func(t *testing.T) {
		var probes []context.Context
		release := make(chan struct{})
		cfg := config.Default()
		cfg.Services = cfg.Services.WithEnabled("magpie")
		v := NewView(TabGeneral, cfg, Actions{
			DiscoverMagpie: func(ctx context.Context, port int) (magpie.Gateway, error) {
				probes = append(probes, ctx)
				select {
				case <-release:
					return magpie.Gateway{Port: port, Models: []string{"group/only"}}, nil
				case <-ctx.Done():
					return magpie.Gateway{}, ctx.Err()
				}
			},
		})
		defer v.Dispose()
		cfg.Services.Find("magpie").Port = 3425
		v.ApplyExternalSettings(cfg)
		synctest.Wait()
		if len(probes) != 0 {
			t.Fatal("controller probed the gateway without a window")
		}
		v.AttachWindow()
		synctest.Wait()
		if len(probes) != 1 {
			t.Fatal("opening general settings did not start one probe")
		}
		v.SetActiveTab(TabServices)
		v.SetActiveTab(TabOCR)
		v.editOCR(config.NewOCRService(config.OCROpenAI))
		v.editOCR(config.OCRService{})
		synctest.Wait()
		if len(probes) != 1 || probes[0].Err() != nil {
			t.Fatal("navigation interrupted gateway discovery")
		}
		close(release)
		synctest.Wait()
		v.SetActiveTab(TabServices)
		v.selectService("magpie")
		v.startAddingService("openai")
		v.closeAddService()
		v.SetActiveTab(TabOCR)
		v.editOCR(config.NewOCRService(config.OCROpenAI))
		synctest.Wait()
		v.mu.Lock()
		ready := v.serviceReadinessLocked("magpie").ready
		v.mu.Unlock()
		if len(probes) != 1 || !ready {
			t.Fatalf("translation and OCR did not share the catalog, probes = %d", len(probes))
		}
		v.DetachWindow()
		v.AttachWindow()
		synctest.Wait()
		if len(probes) != 2 {
			t.Fatal("reopening settings did not make a fresh probe")
		}
	})
}

func TestSettingsMagpieFirstKeepsLayoutDuringDiscovery(t *testing.T) {
	// Discovery used to insert a second line in the list and briefly expand the connection form.
	cfg := config.Default()
	cfg.Services = cfg.Services.Reorder("magpie", "index-translate").WithEnabled("magpie", "index-translate")
	release := make(chan struct{})
	v := NewView(TabServices, cfg, Actions{
		DiscoverMagpie: func(ctx context.Context, _ int) (magpie.Gateway, error) {
			select {
			case <-release:
				return magpie.Gateway{Port: 3425, Models: []string{"group/translation"}}, nil
			case <-ctx.Done():
				return magpie.Gateway{}, ctx.Err()
			}
		},
	})
	defer v.Dispose()
	v.AttachWindow()
	tt := ui.NewTester(v.Render, 820, 560)
	tt.Frame()
	before := serviceColumnPositions(t, tt)
	if button, ok := tt.AccessByRole(ui.RoleButton, "测试连接"); !ok || !button.Disabled {
		t.Fatal("connection test should wait for gateway discovery")
	}
	preview := func(name string) {
		if dir := os.Getenv("SOTTO_SETTINGS_PREVIEW"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			writeSettingsPreview(t, tt, filepath.Join(dir, name))
		}
	}
	preview("magpie-checking.png")
	close(release)
	waitMagpieDiscovery(t, v, tt)
	preview("magpie-ready.png")
	if button, ok := tt.AccessByRole(ui.RoleButton, "测试连接"); !ok || button.Disabled || !tt.HasText("group/translation") {
		t.Fatal("discovery did not enable testing with the resolved model")
	}
	assertServiceColumnsStayInPlace(t, tt, before, "after Magpie discovery")
}

func TestMagpieAutoModelFollowsPort(t *testing.T) {
	// A new port used to inherit the old gateway's automatic model and optional hint.
	v := NewView(TabServices, config.Default(), Actions{
		DiscoverMagpie: func(context.Context, int) (magpie.Gateway, error) {
			return magpie.Gateway{Port: 3425, Models: []string{"group/only"}}, nil
		},
	})
	defer v.Dispose()
	v.AttachWindow()
	tt := ui.NewTester(v.Render, 980, 700)
	waitMagpieDiscovery(t, v, tt)
	settingsClick(t, tt, "Magpie")
	settingsClick(t, tt, "编辑连接")
	checkAuto := func(want bool) {
		t.Helper()
		picker, ok := tt.AccessByRole(ui.RolePopUpButton, "选择 Magpie 模型")
		if !ok || slices.Contains(picker.DescribedBy, "选填") != want || tt.HasText("自动 · group/only") != want {
			t.Fatalf("automatic model should follow the current port, want auto=%v, hints=%v", want, picker.DescribedBy)
		}
	}
	checkAuto(true)
	settingsClick(t, tt, "编辑端口")
	tt.Type("4425")
	checkAuto(false)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	checkAuto(true)
}

func TestSettingsMagpieRefreshKeepsDraft(t *testing.T) {
	// Losing an auto-discovered gateway used to hide its unsaved edits and the retry button.
	results := make(chan error, 1)
	results <- nil
	v := NewView(TabServices, config.Default(), Actions{
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
		DiscoverMagpie: func(ctx context.Context, _ int) (magpie.Gateway, error) {
			select {
			case err := <-results:
				if err != nil {
					return magpie.Gateway{}, err
				}
				return magpie.Gateway{Port: 3425, Models: []string{"group/only"}}, nil
			case <-ctx.Done():
				return magpie.Gateway{}, ctx.Err()
			}
		},
	})
	defer v.Dispose()
	v.AttachWindow()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 700)
	waitMagpieDiscovery(t, v, tt)
	settingsClick(t, tt, "Magpie")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "刷新 Magpie 模型")
	results <- errors.New("gateway offline")
	waitMagpieDiscovery(t, v, tt)
	if _, ok := tt.Find("刷新 Magpie 模型"); !ok {
		t.Fatal("gateway failure closed the current editor")
	}
	settingsClick(t, tt, serviceInstructionsEditor)
	tt.Type("brief")
	settingsClick(t, tt, "Bilibili")
	settingsClick(t, tt, "Magpie")
	if button, ok := tt.AccessByRole(ui.RoleButton, "刷新 Magpie 模型"); !ok || !button.Disabled {
		t.Fatal("retry should keep the editor open without accepting another refresh")
	}
	results <- nil
	waitMagpieDiscovery(t, v, tt)
	if field, ok := tt.AccessByRole(ui.RoleTextField, serviceInstructionsEditor); !ok || field.Value != "brief" {
		t.Fatal("retry lost the current draft")
	}
	if _, ok := tt.Find("启用Magpie"); !ok {
		t.Fatal("retry did not restore the service")
	}
}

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
		DiscoverMagpie: func(_ context.Context, port int) (magpie.Gateway, error) {
			if port == 0 {
				port = 3425
			}
			return magpie.Gateway{Port: port, Models: []string{"workbuddy/auto", "group/translation"}}, nil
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
		StateChanged: func() {
			select {
			case invalidated <- struct{}{}:
			default:
			}
		},
	})
	defer v.Dispose()
	v.AttachWindow()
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
		if got.Services.MagpieOptions() != (magpie.Options{Port: 4425, Model: "group/translation"}) ||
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
			DiscoverMagpie: func(_ context.Context, port int) (magpie.Gateway, error) {
				ports <- port
				return magpie.Gateway{Port: port, Models: []string{"group/translation"}}, nil
			},
		})
		defer v.Dispose()
		v.AttachWindow()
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
		if !v.serviceReadinessLocked("magpie").ready || v.settings.Translation.TargetLanguage != "ja" {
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
	v.AttachWindow()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 820, 560)
	waitMagpieDiscovery(t, v, tt)
	if tab == TabOCR {
		settingsClick(t, tt, "添加在线识别服务")
		settingsClick(t, tt, "添加 OpenAI 兼容视觉模型")
	} else {
		settingsClick(t, tt, "添加服务")
		settingsClick(t, tt, "添加 OpenAI 兼容")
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

func TestMagpieFillHonorsDraft(t *testing.T) {
	// A delayed shortcut must never overwrite a typed key or fill another protocol.
	gateway := magpie.Gateway{Port: 3425, Models: []string{"local"}}
	v := NewView(TabServices, config.Default(), Actions{})
	defer v.Dispose()
	v.startAddingService("deeplx")
	v.fillMagpieService("deeplx", gateway)
	if _, changed := v.serviceDrafts["deeplx"]; changed {
		t.Error("applied OpenAI settings to DeepLX")
	}

	id := config.NewOpenAICompatibleID()
	key := keys.OpenAIKeyFor(id)
	v.startAddingService(id)
	v.editServiceCredential(id, key, "typed")
	v.fillMagpieService(id, gateway)
	if d := v.serviceDrafts[id]; d.baseURL != nil || d.credentials[key].value != "typed" {
		t.Error("gateway replaced the translation draft")
	}

	for _, provider := range []string{config.OCRBaidu, config.OCROpenAI} {
		s := config.NewOCRService(provider)
		creds := make(map[string]string)
		if provider == config.OCROpenAI {
			creds[config.OCRSecret] = "typed"
		}
		original := creds[config.OCRSecret]
		editor := ocrEditor{edit: OCREdit{Service: s, Credentials: creds}}
		editor.useMagpie(gateway)
		if editor.edit.Service != s || editor.edit.Credentials[config.OCRSecret] != original {
			t.Errorf("gateway changed %s draft", provider)
		}
	}
}

func TestMagpieCompatibleRetriesAfterStartup(t *testing.T) {
	// Starting Magpie after opening settings used to leave both forms without a gateway link.
	for _, tab := range []Tab{TabOCR, TabServices} {
		t.Run(string(tab), func(t *testing.T) {
			var attempts int
			_, tt := openMagpieForm(t, tab, Actions{
				DiscoverMagpie: func(context.Context, int) (magpie.Gateway, error) {
					attempts++
					if attempts == 1 {
						return magpie.Gateway{}, errors.New("gateway offline")
					}
					return magpie.Gateway{Port: 3425, Models: []string{"group/only"}}, nil
				},
			})
			settingsClick(t, tt, "使用本机 Magpie")
			if field, ok := tt.AccessByRole(ui.RoleTextField, "编辑Base URL"); !ok || field.Value != "http://127.0.0.1:3425/v1" {
				t.Fatal("the newly started gateway was not applied")
			}
		})
	}
}

func TestMagpieCompatiblePicker(t *testing.T) {
	// Choosing a gateway model must update the saved draft, including its full route ID.
	for _, tab := range []Tab{TabOCR, TabServices} {
		t.Run(string(tab), func(t *testing.T) {
			var name, url, model, key string
			v, tt := openMagpieForm(t, tab, Actions{
				DiscoverMagpie: func(context.Context, int) (magpie.Gateway, error) {
					return magpie.Gateway{Port: 4425, Models: []string{"group/text", "group/Vision"}}, nil
				},
				SaveOCR: func(e OCREdit) error {
					name, url, model, key = e.Service.Name, e.Service.BaseURL, e.Service.Model, e.Credentials[config.OCRSecret]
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
			if name != "Magpie · group/Vision" || url != "http://127.0.0.1:4425/v1" || model != "group/Vision" || key != magpie.ClientID {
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
				DiscoverMagpie: func(context.Context, int) (magpie.Gateway, error) {
					return magpie.Gateway{Port: 3425, Models: []string{"group/only"}}, nil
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
				if v.ocrEditor.magpie || v.ocrEditor.edit.Credentials[config.OCRSecret] != "" {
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
	gateway := magpie.Gateway{Port: 3425}
	v, tt := openMagpieForm(t, TabOCR, Actions{
		DiscoverMagpie: func(context.Context, int) (magpie.Gateway, error) {
			if gateway.Models == nil {
				return gateway, errors.New("catalog offline")
			}
			return gateway, nil
		},
		SaveOCR: func(e OCREdit) error { saved = e; return nil },
	})
	settingsClick(t, tt, "编辑服务名称")
	tt.Type("Local")
	settingsClick(t, tt, "使用本机 Magpie")
	settingsClick(t, tt, "编辑视觉模型")
	tt.Type("custom")
	// A second catalog error should leave the last usable suggestions available.
	for _, models := range [][]string{{"group/one", "group/two"}, nil} {
		gateway.Models = models
		settingsClick(t, tt, "刷新模型")
		waitMagpieDiscovery(t, v, tt)
		settingsClick(t, tt, "展开模型列表")
		if !tt.HasText("group/one") {
			t.Fatal("refresh lost the last successful model list")
		}
		tt.Key(0, ui.KeyEscape)
	}
	gateway = magpie.Gateway{Port: 4425, Models: []string{"group/new"}}
	settingsClick(t, tt, "刷新模型")
	waitMagpieDiscovery(t, v, tt)
	settingsClick(t, tt, "更新地址")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	if saved.Service.BaseURL != "http://127.0.0.1:4425/v1" || saved.Service.Name != "Local" || saved.Service.Model != "custom" {
		t.Fatalf("unexpected draft after changing ports: %q %q %q", saved.Service.BaseURL, saved.Service.Name, saved.Service.Model)
	}
}
