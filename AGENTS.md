# Sotto — Agent Working Rules

Translation utility built with MyGo (version pinned in `go.mod`) for Windows and macOS. The Go backend, screenshot overlays, translation bubbles, and settings use a pure-Go stack with `CGO_ENABLED=0`.
See `PRODUCT.md` for product positioning and `DESIGN.md` for brand and visual guidelines. Local mygo source code is the sole source of truth for its APIs.

## Development Loop

```bash
export CGO_ENABLED=0
bun install --frozen-lockfile  # Install locked dependencies
bun run dev                    # Run the desktop app with hot reload
CGO_ENABLED=0 go test ./...     # Run unit and native UI Tester cases
CGO_ENABLED=0 bunx mygo vet .   # Check Go code and MyGo UI lifetimes
```

For local validation of a production build, use the command for the target platform.

```bash
bun run build:mac -skip-dmg -skip-notarize  # Apple silicon .app
bun run build:win:x64 -skip-installer       # Windows x64 executable and runtime assets
```

Use `build:win:arm64` for Windows ARM64. See the [build instructions](README_EN.md#development--building) for release packaging and the [verification guide](e2e/README.md) for platform probes and desktop smoke tests.

## Hard Rules

1. **Do not invent mygo APIs.** Consult the local source: `go list -m -f '{{.Dir}}' github.com/egoist/mygo`
   from this checkout. Before using common window/event/clipboard/hotkey signatures, read
   `window.go`, `ipc.go`, `clipboard.go`, and `modules.go` in the resolved directory.
2. **Dependency allowlist**
   - Allowed direct dependencies are `github.com/egoist/mygo`, `github.com/ebitengine/purego` (including `purego/objc`), `golang.org/x/sys`, `golang.org/x/time`, and `github.com/go-ole/go-ole`.
   - JavaScript plugins may also use `github.com/MoeForge/moejs` (including `moejs/eventloop`). Keep `github.com/MoeForge/moego` as an indirect dependency through MoeJS.
   - Use the standard library for everything else. Report the need for a new dependency before adding one. Bridge macOS system capabilities directly in this project. Do not modify mygo.
3. **Always use CGO_ENABLED=0.** Put platform code in `*_windows.go` / `*_darwin.go`; keep stubs with the appropriate build tags for unimplemented platforms.
4. **Threading model**:
   - GlobalShortcut/tray/menu callbacks run on the **main thread**: dispatch only, never block; move expensive work into a goroutine.
   - `Window` methods (Show/Hide/SetPosition, etc.) marshal internally and are safe to call from goroutines.
   - Native views mount once. Bind changing properties to signals or memos and key dynamic rows by stable IDs. Keep signal reads and writes on the main thread. Capture `ui.Current()` before a worker starts and return through `Context.Post` or `Window.Update`. Check the current window and request identity before applying a result. Release controller locks before triggering effects. Keep capture and OCR out of paint callbacks.
   - UIA/COM calls run only on the dedicated MTA thread (see internal/selection/uia_windows.go).
   - macOS supports Apple Silicon (arm64) only. Keep the app in Accessory mode with no Dock icon; create interactive windows as nonactivating panels. Use `ShowInactive` for translation results; background results must not activate or focus windows. Run AppKit operations on the main thread, and AX / Vision in the background. Explicitly manage the lifetimes of objects and Blocks retained across asynchronous calls.
5. **Pure logic and native UI behavior that can be regression-tested require unit tests** (see the tradeoffs below). Platform-native behavior such as selection/capture/ocr also requires acceptance testing on actual hardware; unit tests cannot replace desktop validation.
7. **Clipboard discipline**: Every Windows write produced by simulated copy must include the three exclusion pseudo-formats (see internal/selection/clipboard_windows.go). On macOS, preserve all readable types per item. Keep backups only for the current copy transaction and skip restoration when ownership is uncertain. Never overwrite newer clipboard content. Do not use clipboard monitoring to trigger selection translation. Detect clicks outside bubbles with Windows `WH_MOUSE_LL` or a macOS `NSEvent` monitor; callbacks must return immediately.
8. **Error handling**: Wrap errors with `fmt.Errorf("...: %w", err)`. Map service errors to user-readable Chinese messages (see UserMessage in internal/translate).
9. Match existing comments: English, explaining why. UI copy is Chinese.
10. If API behavior conflicts with documentation or an unexpected platform anomaly occurs, record the behavior and source-code references, stop, and report it. Do not work around it.
11. **Tray residency and quitting** (a subtle mygo pitfall): An empty `OnWindowAllClosed` listener keeps the app running, but quitting closes windows one by one, and **calling `PreventDefault` in any window's `OnClose` aborts the entire quit sequence**. This project sets `quitting` in `OnBeforeQuit` to block new entries while settings drain. Bubble and snip `OnClose` handlers allow closure when MyGo sets `CloseEvent.Quitting`. The settings queue can defer an ordinary quit and retry it when submitted work drains. Preserve this path whenever changing window-close logic.
12. **Maintain tests alongside changes**: Update relevant tests when changing functionality, and remove invalid cases, outdated assertions, and unused test helpers.

## Testing Tradeoffs and Methods

- Prioritize inputs and outcomes: use `ui.NewTester` to drive clicks, keys, dragging, focus, and scrolling, then assert state changes or external actions. Examples include recording and saving hotkeys, canceling screenshots, and rejecting stale results. Add a brief English comment explaining the original bug in regression tests.
- Do not write mechanical assertions for copy inventories, form-row order, or implementation details, or test MyGo's own widgets and animation internals. Assert defaults only when they are explicit contracts, such as configuration migration, compatibility, and platform hotkeys. Do not remove these protections to simplify tests.
- Control asynchronous results with channels, fake runners/clocks, or `testing/synctest`; do not guess completion times with fixed real `time.Sleep` calls. Reuse existing `Actions` injection and test helpers. Restore replaced global hooks with `t.Cleanup`.
- Use `Tester.Advance` for delayed work. Its final frame advances a further 16 ms. Check both `FrameRequested()` and `NextTimer()` for idle behavior. Review `Untracked()`, `StaticEffects()`, `OwnedWrites()` and `StoreWrites()` when changing bindings.
- Verify visuals primarily with rendered images or native windows. Use the existing `SOTTO_SETTINGS_PREVIEW` to export settings previews. Pixel assertions should protect explicit behavior such as overlay coverage and opacity; avoid tying entire images to layout and antialiasing details.
- After adding or changing UI regression cases, check stability with `CGO_ENABLED=0 go test <package-path> -run '^TestCaseName$' -count=5`. Fix synchronization or assertions when failures are intermittent; do not mask them with automatic retries.

## Git Conventions

- Use Conventional Commits (`<type>[optional scope]: <description>`) to stay consistent with the project.
- Follow `.github/pull_request_template.md`, organized into `Summary`, `Verification`, and `Scope`. Describe the final change, actual verification results, and scope, and identify pending validation.
- Do not commit unrelated clutter; `node_modules/ dist/ build/` are already ignored.
- Run the routine checks and the applicable [platform verification](e2e/README.md) before committing.

## Project Structure at a Glance

```
main.go               # Calls app.Run
resources             # Application artwork, tray variants, and packaged platform assets
internal/app          # Lifecycle, controllers, hotkeys, service assembly, entry tasks, screenshot orchestration
internal/ui/bubble    # Bubble window pool, native views, layout, and translation sessions
internal/ui/history   # Translation history search, details, and copy actions
internal/ui/overlay   # Text-only results and mode status overlays for minimal translation
internal/ui/settings  # Native settings view and asynchronous save state
internal/ui/snip      # Selection overlays, display snapshots, and screenshot sessions
internal/ui/toolbar   # Non-focusing selection actions and speech status
internal/ui/pin       # Pinned screenshot windows, zoom, and copy
internal/ui/shared    # Shared UI components, icons, and display labels
internal/design       # Design tokens for native views and dictionary pages
internal/platform     # URLs, updates, CLI diagnostics, and platform window policies
internal/config       # Settings + atomic reads/writes (keys use mygo.Secrets, never JSON)
internal/history      # Local translation history storage, search, and retention
internal/keys         # Secrets wrapper
internal/hotkey       # Hotkey parsing, normalization, registration transaction; macOS Carbon bridge
internal/langdetect   # Coarse Unicode-script detection (pure functions)
internal/languages    # Supported language definitions and tags
internal/dictionary/ecdict # Bundled English dictionary shared by translation and OCR
internal/dictionary/mdict  # Imported dictionary lookup and preview documents
internal/naming       # Identifier splitting + five naming styles (pure functions)
internal/service      # Translation and online OCR contracts, scoped credentials
internal/providers    # Built-in catalog, vendor implementations and shared protocol helpers
internal/translate    # Translation dispatch, connection assembly, chunking and progress
internal/usermessage  # Converts errors into concise Chinese messages for the desktop UI
internal/selection    # Windows UIA / macOS AX primary path + simulated-copy fallback; outside-click detection
internal/capture      # Windows GDI / macOS ScreenCaptureKit capture
internal/ocr          # Windows PP-OCR + Windows.Media.Ocr fallback; macOS Vision
internal/ocr/pipeline # Platform-independent PP-OCR detection, recognition, and text layout
internal/speech       # Text-to-speech synthesis (Windows SAPI / macOS AVFoundation)
internal/screencoords # Screen coordinate conversions between DIPs and physical pixels
internal/macnative    # Purego macOS system bridge (workspace, geometry, permissions)
```

## Platform Verification and Coordinate Contracts

- Put shared logic and Tester cases in ordinary `_test.go` files, and platform API tests in `_windows_test.go` / `_darwin_test.go`. Pure functions that accept a platform parameter must cover both platforms on every host; do not duplicate tests.
- Real capture, permissions, and desktop interaction require explicit opt-in. Use `SOTTO_CAPTURE_NATIVE=1` for Windows capture, `SOTTO_MACOS_NATIVE=1` for Mac native engines/isolated pasteboards, and additionally `SOTTO_DESKTOP=1` for desktop tests. See `e2e/README.md` for entry points and verification boundaries.
- Record symbol loading, compilation, Tester coverage, real system calls, and desktop acceptance separately. Do not report cross-compilation as a platform test pass.
- UI/global-screen coordinates use MyGo logical space; snip gestures are overlay-local. `capture.SnapshotDisplays` takes MyGo display IDs and returns physical pixels for the displays it captured. The framework displays and crops the snapshot using the same projection from display bounds into the overlay content area. OCR quadrilaterals use physical pixels.
