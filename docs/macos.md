# macOS Architecture and Platform Bridge

Sotto's macOS implementation is a pure-Go desktop integration (`CGO_ENABLED=0`) targeting macOS 14+ on Apple Silicon (`arm64`). Rather than relying on cgo or modifying the underlying MyGo runtime, Sotto bridges Apple system frameworks directly using `ebitengine/purego` and `purego/objc`.

This document records the architectural structure, subsystem bridges, threading and memory contracts, and platform constraints of the macOS port.

---

## 1. Architectural Overview and System Frameworks

```
                      +---------------------------------------+
                      |               Sotto App               |
                      |   (internal/app, internal/ui/bubble)   |
                      +-------------------+-------------------+
                                          |
        +---------------------------------+---------------------------------+
        |                                 |                                 |
        v                                 v                                 v
+-------------------+             +---------------+                 +---------------+
|       MyGo        |             |   Carbon Hotkey |                 |   MacNative     |
|   (AppKit Windows)|             | (internal/hotkey)               | (internal/     |
+-------------------+             +-------+-------+                 |   macnative)  |
        |                                 |                         +-------+-------+
        |                                 v                                 |
        |                      Carbon Event Manager                         |
        |                      (kEventHotKeyExclusive)                      |
        |                                                                   v
        +----------------------------------------------------+   AppKit / NSWorkspace / NSEvent
                                                             |   CoreGraphics / Permissions
                                                             v
        +----------------------------------------------------+------------------------------+
        |                                                    |                              |
        v                                                    v                              v
+-------------------+                              +-------------------+          +-------------------+
|     Selection     |                              |      Capture      |          |        OCR        |
| (internal/        |                              | (internal/        |          | (internal/ocr)    |
|   selection)      |                              |   capture)        |          +---------+---------+
+---------+---------+                              +---------+---------+                    |
          |                                                  |                              v
          +-------------------+                              v                        Apple Vision
          |                   |                       ScreenCaptureKit             (VNRecognizeText)
          v                   v                      (SCContentFilter)
     Accessibility      NSPasteboard
     (AXUIElement)     (Guarded Copy)
```

| Subsystem | macOS Framework | Purego Bridge | Package Path |
|---|---|---|---|
| **App Lifecycle & Events** | AppKit, NSWorkspace | Objective-C runtime & blocks | `internal/macnative` |
| **Global Shortcuts** | Carbon Events | C symbols (`RegisterEventHotKey`) | `internal/hotkey` |
| **Selection Capture** | ApplicationServices (AX) | C symbols (`AXUIElementCopyAttributeValue`) | `internal/selection` |
| **Guarded Copy Fallback** | AppKit, CoreGraphics, Carbon | Objective-C (`NSPasteboard`) & CGEvent | `internal/selection` |
| **Screen Region Capture** | ScreenCaptureKit, CoreGraphics | Objective-C (`SCScreenshotManager`) | `internal/capture` |
| **Local Screen OCR** | Vision, CoreGraphics | Objective-C (`VNRecognizeTextRequest`) | `internal/ocr` |
| **Speech Synthesis** | AVFoundation | Objective-C (`AVSpeechSynthesizer`) | `internal/speech` |
| **Secure Credentials** | Security (Keychain) | Managed via `mygo.Secrets` | `internal/keys` |

---

## 2. Window Policy and Workspace Lifecycle

### Accessory Application Policy

- Sotto runs strictly with `NSApplicationActivationPolicyAccessory`. It does not show an icon in the macOS Dock or the Cmd+Tab application switcher; it resides solely in the system menu bar (status item).
- Selection and screenshot translation hotkeys open the full bubble as a key nonactivating panel. Input and Screen OCR also focus the editor. Closing the panel releases keyboard focus to the active application.
- Minimal results, toolbar and extension results, and full results whose source application has changed use `ShowInactive` to preserve keyboard focus.
- Selection toolbar. The MyGo panel uses `DisableFocus` with `ShowInactive` to leave the source editor active during button clicks. Verify source focus, selection ownership and full-screen Spaces on hardware. [Panel setup](../internal/app/selection_button.go) · [Actions](../internal/ui/toolbar/view.go)
- Active presentation: Explicit user-initiated actions (clicking the bubble, pressing the typed input hotkey `⌥A`, opening Settings, or entering screenshot selection) explicitly request keyboard focus.

### Multi-Space and Outside-Click Dismissal

- **Transient and pinned bubbles**. With auto-hide enabled, blur or an outside click ends the unpinned presentation. See [window and translation task lifetimes](resource-lifecycle.md#windows-and-translation-tasks) for what dismissal releases and how pinned bubbles survive workspace changes.
- **Outside-Click Detection**: `WatchWindowLeave` in `internal/selection/selection_darwin.go` combines local/global `NSEvent` monitors from `internal/macnative/events_darwin.go` with application-activation notifications. Callbacks dispatch dismissal work and return immediately; local callbacks return the original event. Auto-hide and current presentation identity are checked before dismissal.
- **Workspace and Sleep Transitions**: `internal/macnative/workspace_darwin.go` registers for:
  - `NSWorkspaceActiveSpaceDidChangeNotification`
  - `NSWorkspaceWillSleepNotification`
  - `NSWorkspaceScreensDidSleepNotification`
  Each transition increments the atomic `workspaceGeneration` used to identify stale presentations. The [workspace state contract](translation-state.md#macos-application-and-workspace-events) describes how this generation affects restoration.

---

## 3. Selection Text Capture

Selection translation follows a two-tier strategy in `internal/selection`:

1. **Primary Path (Accessibility / AXUIElement)**:
   - Queries the frontmost application via `NSWorkspace.frontmostApplication`.
   - Obtains the focused UI element using `AXUIElementCreateApplication` and `kAXFocusedUIElementAttribute`.
   - Reads `kAXSelectedTextAttribute`. If text is present, it returns directly without touching the system clipboard.
   - When selected text is missing or empty, Sotto can request `AXStringForRange` for a nonempty `AXSelectedTextRange`. Only a complete UTF-16 result for a stable range is accepted. A changed or lost range cancels the request before copy. A confirmed caret blocks deferred actions and automatic replacement.
   - When range queries are unsupported, Sotto extracts the selected UTF-16 range from `AXValue` in Core Foundation before converting just that range to UTF-8. A missing `AXEditable` attribute leaves Paste available even without AX setters. Explicit read-only and disabled controls block editing. Only this value fallback checks for terminal output using known terminal app IDs and xterm.js DOM classes, since Paste can target a separate prompt.
   - A transient `AXSelectedText` or `AXValue` read gets one retry if time permits. For an ordinary selection captured through `AXValue`, a missing value at replacement time allows a guarded Copy only when the original window, control and nonempty range still match. If the app omits its focused window, Sotto checks the control’s owning window. A conflicting window, a moved range, a failed read or a different copy cancels the edit. The WPS Writer range policy is independent.
   - When a write leaves the translation selected but selected text is unavailable, Sotto can verify the inserted range. If the original text is still present immediately after a successful AX setter call, Sotto waits for the existing readback interval and checks once more. It never repeats an ambiguous write. A failed read of the original selection before dispatch is reported separately from a confirmed text change.
   - AX reads share one admission slot. A selection read waits up to 150 ms for a concurrent AX call. If the slot stays busy, a shortcut may try guarded copy and an automatic read stops because it could not check the pointer target. Replacement writes continue waiting for their context deadline because they cannot safely issue a second write without the AX check.
   - Automatic reads check both the frontmost bundle and the AX element at mouse release for known screenshot tools. The hit test and role lookup share a 250 ms budget. While holding the AX slot, Sotto sets the process-wide messaging timeout for the hit test and immediately resets it to the system default. A timeout cancels the gesture without sending copy.
   - Showing the toolbar never sends Copy. On a native miss, object selections, remote clients and known design tools block deferred actions. Translation, replacement and speech recheck AX on click before attempting guarded copy. Toolbar Copy and Paste check the source window and control, then send the shortcut directly. Paste uses the current clipboard without rechecking the original range.
   - WPS Writer dismisses its floating formatting toolbar on simulated Copy. Automatic selection first uses AX, including a stable UTF-16 range in the focused control’s string value. In desktop testing Writer returned an empty range on the focused `AXSplitGroup` during a text drag. Sotto ignores this container range while retaining caret checks on text controls. Unknown tabs and unsaved drafts use the Writer reader. Recognized PDF, spreadsheet and presentation files use the standard AX reader. All WPS documents share the same cursor policy.
   - When AppKit supports `NSCursor.currentSystemCursor`, Sotto compares the cursor size and hot spot at mouse-down and mouse-up with standard system cursors. A drag that starts with a resize or pan cursor needs native text or a confirmed nonempty range, even if it ends over text. A drag starting on an I-beam can end on a window edge.
   - A text control, an I-beam or a custom cursor can permit deferred actions. Without other text evidence, a drag from an arrow to a custom cursor is accepted only in WPS, which also accepts a crosshair or two unknown samples. Explicit shortcuts bypass gesture filters.
   - Without a confirmed range, list and cell roles require an I-beam at both ends and a successful object check. Sotto treats `{0,0}` as a placeholder only for a matching focused `AXGroup` or `AXCell` under those conditions. Deferred reads and replacement recheck the captured target and role, with the same 250 ms object probe budget.
   - After an AX text miss on a custom control, a nonempty `AXSelectedTextRange` preserves text fallback. Otherwise `AXSelected` or a positive count for `AXSelectedRows` or `AXSelectedChildren` indicates an object selection. The probe uses a separate 250 ms budget and does not fetch the entire collection. A timeout or AX messaging failure blocks deferred actions. Unsupported attributes alone leave the cursor check available.
2. **Fallback Path (Guarded Simulated Copy)**:
   - When AX yields no selected text (`ErrNoSelection` or an empty successful result), Sotto may simulate `⌘C` in the verified source process via `CGEventPostToPid`. Other AX errors are returned. If `IsSecureEventInputEnabled` is active at the start of the copy fallback, Sotto returns `ErrProtectedSelection`.
   - **Pasteboard Preservation**: Sotto attempts to snapshot every representation of every item before simulated copy or clipboard-based replacement. With **保护剪贴板** enabled, a failed backup blocks these operations. A verified direct AX write remains available. By default a failed backup allows the operation to continue and may leave the selected text or translation on the pasteboard.
   - **Guards**: Pasteboard `changeCount` checks detect version changes; they do not identify the writer. The transaction also checks the source application, workspace generation, held controls, secure input, and local/global input events. If ownership becomes uncertain, Sotto skips restoration. macOS provides no pasteboard lock or compare-and-swap operation, so these checks cannot make version validation and writing atomic. See [clipboard resource ownership](resource-lifecycle.md#native-monitors-and-clipboard).

### Pasteboard snapshot scheduling

All `NSPasteboard` and `NSPasteboardItem` access stays on the main thread. Snapshotting builds detached items from immutable `NSData` copies before sending the copy shortcut and yields to the event loop between representations. Each turn checks cancellation and the original change count, including a final check before accepting the snapshot. An individual synchronous `dataForType:` call can still block while the provider prepares its data.

---

## 4. Screen Capture and OCR

Screen OCR and Screenshot Translation share the same OCR engine. Only Screenshot Translation automatically sends recognized text to the configured translation services.

### ScreenCaptureKit Capture (`internal/capture/capture_darwin.go`)

- Lists shareable content once per shortcut and takes available display snapshots before showing the selection overlays using `SCScreenshotManager.captureImageWithFilter:configuration:completionHandler:`. A failed display leaves the other snapshots usable.
- **Self-Window Exclusion**: The capture filter (`SCContentFilter`) explicitly excludes Sotto's own transparent selection overlay window and active translation bubbles so they never appear in the captured image.
- The preview and the OCR crop share the same display snapshot. Selection geometry accounts for the actual overlay client origin and the snapshot's physical pixel dimensions.

### Apple Vision (default)

[Apple Vision](../internal/ocr/vision_darwin.go) recognizes text on-device. Images stay on the Mac. Sotto bundles no OCR models or runtimes and never falls back to an online service.

- Sotto uses `VNRecognizeTextRequest` in accurate mode and lets Vision choose the compute device. Uniform images return no text without invoking Vision. Results use the shared `ocr.Text` format.
- Without a language hint, `visionLanguages` enables automatic detection and selects the supported entries from `zh-Hans`, `zh-Hant`, and `en-US`. An unsupported explicit hint returns an error.
- Capture converts `CGImage` to owned sRGB RGBA pixels. Vision reads a `CGImage` snapshot without a PNG round trip. The conversion supports subimages and premultiplied alpha. See [capture and OCR ownership](resource-lifecycle.md#capture-and-ocr).

### Online OCR (optional)

In **Settings → 文字识别**, select an OpenAI-compatible vision model, Baidu OCR, Tencent Cloud OCR, or Volcengine OCR. Sotto stores OCR credentials separately from translation credentials.

With online OCR selected, both features send only the confirmed crop to the provider. Dragging or canceling sends no image. Testing a service uses a bundled sample. Charges may apply.

---

## 5. Global Hotkeys and Carbon Bridge

Managed in `internal/hotkey/backend_darwin.go`:
- Global hotkeys use Apple's Carbon Event Manager (`RegisterEventHotKey`).
- Hotkeys are registered with `kEventHotKeyExclusive` so that Sotto receives priority over nonexclusive handlers.
- Before committing registration, Sotto queries `CopySymbolicHotKeys` to detect collisions with enabled macOS system shortcuts (e.g., Spotlight, Mission Control).
- All Carbon registration and event handler unregistration calls are strictly serialized on the main thread (`mygo.RunOnMain`).
- Standard platform accelerator conventions: `Option` (`⌥`), `Command` (`⌘`), `Control` (`⌃`), `Shift` (`⇧`).

---

## 6. Permissions and Recovery

Two macOS system permissions are required:

| Permission | Purpose | System Check API | User Prompt API |
|---|---|---|---|
| **Accessibility** | Reading selected text via AXUIElement | `AXIsProcessTrusted()` | `AXIsProcessTrustedWithOptions` (with `kAXTrustedCheckOptionPrompt`) |
| **Screen Recording** | Region snip via ScreenCaptureKit | `CGPreflightScreenCaptureAccess()` | `CGRequestScreenCaptureAccess()` |

- Permission checks are performed lazily only upon an explicit user action (never during app startup or background loops).
- If permission is denied, Sotto displays an actionable error in the bubble guiding the user to macOS System Settings (`Privacy & Security`), without replaying stale selections. The menu bar provides links to the relevant permission settings.

---

## 7. Threading, Memory, and Lifetimes

1. **Main Thread Confinement**:
   - AppKit window mutations, menu updates, Carbon registration, and `NSEvent` monitors must execute on the OS main thread via `mygo.RunOnMain` / `macnative.PostMain`.
2. **Background Processing**:
   - Vision OCR recognition, ScreenCaptureKit pixel conversion, AX element polling, and HTTP translation streaming execute in background goroutines.

See [native monitor and block ownership](resource-lifecycle.md#native-monitors-and-clipboard) and [ScreenCaptureKit completion ownership](resource-lifecycle.md#capture-and-ocr) when changing Objective-C callbacks. The [shared idle policy](resource-lifecycle.md#idle-release) covers timed reclamation on both platforms.

---

## 8. Updates, Signing, and Release Packaging

Both platforms use MyGo's native updater. “检查更新…” opens its window immediately. The “自动检查更新” setting controls background checks. Users can opt in to automatic installation in the update window. [Updater registration](../internal/app/run.go)

- `MYGO_UPDATER_PUBLIC_KEY` enables GitHub updates and verifies archive signatures independently of Apple code signing. [Build configuration](../mygo.config.ts)
- CI uses ad-hoc signing and skips notarization. Publishing requires the arm64 DMG, signed update archive, and manifest, plus the assets for both Windows architectures. [Release workflow](../.github/workflows/release.yml) · [Publish workflow](../.github/workflows/publish-release.yml)
- For a trusted download blocked on first launch, use **System Settings → Privacy & Security → Open Anyway** if the Mac allows it. Verify Gatekeeper and permission persistence after updates on a real desktop. [Apple instructions](https://support.apple.com/en-us/102445)
- To build the ad-hoc DMG locally, run `bun run build:mac -sign - -skip-notarize`. For an app-only build, add `-skip-dmg`.
