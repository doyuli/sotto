package app

import (
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
)

func TestQuitDrainsPluginPermissionEdit(t *testing.T) {
	// Closing the catalog on the first quit used to invalidate an already
	// submitted permission edit before the settings worker could save it.
	t.Cleanup(plugin.Close)
	a := newApplication()
	a.cfg = config.Default()
	a.cfgPath = filepath.Join(t.TempDir(), "settings.json")
	a.bubbles = bubble.NewManager(nil, bubble.Actions{})
	pack := testPluginCapabilities(t, "export function translate(){}", `["translate"]`)
	a.cfg.ChangePlugin(pack.Prefix(), pack, "old.example.com")
	plugin.Publish(pack.Prefix(), pack, "old.example.com")

	started, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	v := settings.NewView(settings.TabPlugins, a.cfg, settings.Actions{
		SavePluginNetwork: func(p *plugin.Package, edit plugin.NetworkEdit) error {
			close(started)
			<-release
			err := a.savePluginNetwork(p, edit)
			result <- err
			return err
		},
	})
	a.settingsView = v
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 920, 660)
	defer tt.Close()
	for _, label := range []string{"管理" + pack.Name, "编辑允许访问的地址"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new.example.com")
	if err := tt.Click("保存权限"); err != nil {
		t.Fatal(err)
	}
	<-started
	retried := make(chan struct{})
	retry := func() { close(retried) }
	var first, last mygo.QuitEvent
	a.prepareQuit(&first, retry)
	close(release)
	if !first.DefaultPrevented() || !a.isQuitting() {
		t.Fatal("quit did not wait for the pending grant")
	}
	<-retried
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	a.prepareQuit(&last, retry)
	if last.DefaultPrevented() || plugin.Lookup(pack.Prefix()) != nil {
		t.Fatal("quit did not release the plugin after draining")
	}
	cfg, err := config.Load(a.cfgPath)
	if err != nil || len(cfg.Plugins) != 1 || cfg.Plugins[0].Network != "https://new.example.com" {
		t.Fatalf("saved grants = %+v, err = %v", cfg.Plugins, err)
	}
}

func TestSessionEndDoesNotScheduleQuitRetry(t *testing.T) {
	// The OS cannot defer logout, so no worker should post a second quit.
	synctest.Test(t, func(t *testing.T) {
		a := newApplication()
		started, release := make(chan struct{}), make(chan struct{})
		a.settingsView = settings.NewView(settings.TabGeneral, config.Default(), settings.Actions{
			ReadOpenAtLogin: func() bool { close(started); <-release; return false },
		})
		a.settingsView.RefreshOpenAtLogin()
		<-started
		retried := false
		end := mygo.QuitEvent{SessionEnding: true}
		a.prepareQuit(&end, func() { retried = true })
		close(release)
		synctest.Wait()
		if end.DefaultPrevented() || retried {
			t.Error("OS session end attempted to defer shutdown")
		}
	})
}
