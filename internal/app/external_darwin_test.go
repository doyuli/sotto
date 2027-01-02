//go:build darwin

package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/platform"
	"sotto/internal/ui/bubble"
)

const reopenHelper = "SOTTO_REOPEN_HELPER"

func TestMacReopenAfterPopClip(t *testing.T) {
	// Launch Services reopens a resident app without starting a second
	// process. After a PopClip launch that used to leave no way in.
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive macOS session")
	}
	name := "Reopen" + rand.Text()
	app := filepath.Join(t.TempDir(), name+".app")
	bin := filepath.Join(app, "Contents", "MacOS", name)
	if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
		t.Fatal(err)
	}
	plist := fmt.Sprintf(`<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>app.sotto.test.%[1]s</string>
<key>CFBundleExecutable</key><string>%[1]s</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>LSUIElement</key><true/>
</dict></plist>`, name)
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/cp", exe, bin).Run(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, stdinFlag)
	cmd.Env = append(cmd.Environ(), reopenHelper+"="+app, "TMPDIR=")
	cmd.Stdin = strings.NewReader("hello")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reopen after selection: %v (deadline: %v)\n%s", err, ctx.Err(), out)
	}
}

// Give the probe its own AppKit main thread and identity. Don't register
// shortcuts, load user settings, or send the test selection to a provider.
func TestMain(m *testing.M) {
	runDesktopProbe()
	app := os.Getenv(reopenHelper)
	if app == "" || os.Getenv("SOTTO_DESKTOP") != "1" {
		os.Exit(m.Run())
	}
	platform.Init()
	args, err := launchArgs(os.Args[1:], os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a := newApplication()
	a.cfg = config.Default()
	a.cfg.Services = nil
	a.cfg.Translation.Bubble.AutoHide = false
	a.bubbles = bubble.NewManager(nil, bubble.Actions{})
	mygo.App.OnWindowAllClosed(func() {})
	// Exercise Launch Services alone. Taking a single-instance lock here
	// would leave a lock file for every disposable bundle.
	reopen := func() {
		a.bubbles.HideTransient()
		go func() {
			if err := exec.Command("/usr/bin/open", app).Run(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				mygo.App.Quit()
			}
		}()
	}
	success := false
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		var off func()
		off = w.OnShow(func() {
			off()
			w.Update(func() {
				// SnipDo and PopClip return to the editor after dispatch.
				if w.IsFocused() {
					fmt.Fprintln(os.Stderr, "extension result took keyboard focus")
					mygo.App.Quit()
					return
				}
				reopen()
			})
		})
		w.OnFocus(func() {
			w.Update(func() {
				success = w.IsFocused() && a.bubbles.HideVisibleInput()
				mygo.App.Quit()
			})
		})
	})
	mygo.App.WhenReady(func() {
		a.readyPlatform()
		a.handleLaunch(args, false)
	})
	if err := mygo.App.Run(); err != nil || !success {
		fmt.Fprintln(os.Stderr, "input panel did not gain focus", err)
		os.Exit(1)
	}
	os.Exit(0)
}
