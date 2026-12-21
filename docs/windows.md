# Windows Architecture and Platform Integration

Sotto is built as a pure-Go desktop application for Windows and macOS; this document covers Windows (`CGO_ENABLED=0`) targeting 64-bit Windows 10 and Windows 11 (both `amd64` and `arm64`). It avoids cgo by interfacing with the Win32 API, Component Object Model (COM), and native system runtimes via `golang.org/x/sys/windows`, `github.com/go-ole/go-ole`, and `ebitengine/purego`.

This document records the architectural structure, Win32/COM subsystem integrations, memory and clipboard protection disciplines, and runtime models of the Windows platform implementation.

---

## 1. Architectural Overview and Subsystems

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
|       MyGo        |             |  Win32 Hotkey |                 | Screen Coords |
| (DirectComposition|             | (internal/    |                 | (internal/    |
|   / Win32 HWND)   |             |   hotkey)     |                 |  screencoords)|
+-------------------+             +-------+-------+                 +-------+-------+
        |                                 |                                 |
        v                                 v                                 v
+-------------------+             RegisterHotKey /                EnumDisplayMonitors /
| Native UI Windows |             Win32 Message Loop              Per-Monitor DPI V2
+-------------------+                     |
        |                                 |
        +---------------------------------+---------------------------------+
        |                                 |                                 |
        v                                 v                                 v
+-------------------+             +-------------------+           +-------------------+
|     Selection     |             |      Capture      |           |        OCR        |
| (internal/        |             | (internal/        |           | (internal/ocr)    |
|   selection)      |             |   capture)        |           +---------+---------+
+---------+---------+             +---------+---------+                     |
          |                                 |                               |
    +-----+-----+                           v                               +-----+-----+
    |           |                     Win32 GDI                             |           |
    v           v                 (BitBlt / DIBSection)                     v           v
   UIA       Guarded                                                     PP-OCRv6     WinRT
 (MTA COM)  (Ctrl+C +                                                   (ONNX 1.31) (PowerShell)
            3 Exclusions)
```

| Subsystem | Windows Technology / API | Underlying Driver | Package Path | Concurrency Model |
|---|---|---|---|---|
| **Window & UI** | Win32 HWND, DirectComposition | MyGo | `internal/ui/` | Main UI thread |
| **DPI & Multi-Monitor** | Per-Monitor DPI V2 (`shcore.dll`) | Win32 / `x/sys` | `internal/screencoords` | Layout snapshot under lock |
| **Global Shortcuts** | `RegisterHotKey`, Win32 Msg Loop | MyGo / Win32 | `internal/hotkey` | Main thread event dispatch |
| **Selection (Primary)** | UI Automation (`IUIAutomation`) | COM MTA / `go-ole` | `internal/selection` | Dedicated MTA worker thread |
| **Selection (Fallback)**| `SendInput` (`Ctrl+C`) + Hooks | Win32 Low-Level Hooks | `internal/selection` | Serial transaction with mutex |
| **Clipboard Safety** | Win32 Clipboard + 3 Exclusion Formats | Win32 API | `internal/selection` | Serialized transaction; sequence checks |
| **Screen Capture** | GDI (`BitBlt`, `CreateDIBSection`) | Win32 GDI | `internal/capture` | Background worker |
| **Local OCR (default)** | PP-OCRv6 Small (ONNX Runtime 1.31.1) | Direct CPU DLLs (`purego`) | `internal/ocr` | Serial admission gate |
| **Local OCR (direct or fallback)** | `Windows.Media.Ocr` | PowerShell WinRT worker | `internal/ocr` | One process per attempt |
| **Speech Synthesis** | SAPI (`SAPI.SpVoice`) | COM Dispatch (`go-ole`) | `internal/speech` | Locked OS thread |
| **Secure Credentials** | Windows Credential Manager | Managed via `mygo.Secrets` | `internal/keys` | Worker goroutine |

---

## 2. Window Policy, DPI Awareness, and Overlay Lifecycle

### Per-Monitor DPI Awareness V2

- Sotto initializes with `DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2`.
- `internal/screencoords` maps UIA physical rectangles to MyGo logical units (DIPs). Screenshot selections map overlay-local DIPs to physical snapshot pixels using the same client-area projection as the preview.
- Multi-display setups with mixed scaling (e.g., 100%, 125%, 150%, 200%) and negative coordinate monitors (secondary displays positioned to the left or above the primary monitor) are snapshotted on-demand via `EnumDisplayMonitors` and `GetDpiForMonitor`.

### Native Screenshot Overlays

- Screenshot region selection uses one transparent DirectComposition window (`MyGoSurface`) per display with a usable snapshot.
- Each overlay shows the frozen snapshot captured before the windows opened. OCR receives a crop of that snapshot.
- On submission or cancellation, Sotto clears the preview state, hides each overlay, and schedules window destruction on the UI thread. The next capture creates new windows.
- Visual tokens, veil opacity, and selection geometry follow [DESIGN.md](../DESIGN.md).

### Outside-Click Dismissal

- For unpinned bubbles, Sotto installs a low-level mouse hook (`WH_MOUSE_LL`) via `WatchWindowLeave` in `internal/selection/hook_windows.go` when auto-hide is enabled.
- The hook returns immediately and dispatches an outside-click notification. After checking the current presentation, the manager ends the unpinned session, cancels its work, clears request identities, and hides it. The click continues to the target application.

---

## 3. Selection Text Capture and Clipboard Discipline

Selection capture in `internal/selection` strictly enforces a non-intrusive contract:

### Primary Path: UI Automation (UIA)

- Queries the active element's `TextPattern` interface without touching the system clipboard.
- If the focused element returns no text and an ancestor reports multiple ranges, translation can still use guarded copy. Sotto disables replacement for that selection. Multiple ranges during a paste recheck cancel the write.
- **Dedicated MTA Thread**: COM calls run on a dedicated Multi-Threaded Apartment (MTA) thread initialized with `CoInitializeEx(0, COINIT_MULTITHREADED)`.
- **Concurrency & Circuit Breaker**:
  - Request timeout: 800 ms (allowing slow accessibility trees like Chromium to warm up).
  - Slot queue timeout: 150 ms (if another COM query is in-flight).
  - Circuit breaker: After 3 consecutive request timeouts from one source PID, UIA opens a 60-second cooldown breaker for that source. An answer clears the source's timeout history. A gap of 60 seconds between timeouts starts a new streak.
  - Only timed-out sources occupy the table. The next timeout removes expired entries and evicts the earliest expiry if adding a source would exceed 128 entries. When available, process creation times distinguish reused PIDs.
  - Waiting 150 ms for an occupied slot also skips UIA, but does not increment the timeout count. The admission slot remains global because providers can interfere with one another across processes. The actual COM worker holds the slot until it returns, so a permanently blocked provider prevents further UIA calls while guarded clipboard fallback remains available.

### Additional native readers

After a UIA miss, Sotto can read a focused Unicode `Edit` control directly. It checks the selection offsets around a bounded text read, including in read-only fields. Password fields are excluded. A changed range cancels the grab. A caret, unavailable range, or custom editor leaves the guarded copy path available.

After UIA and Edit miss, the focused control can supply an MSAA object through `AccessibleObjectFromWindow`. The reader checks for a protected state and requests text only from a focused IAccessible2 text provider with a single, stable UTF-16 range. MSAA child identifiers (including `CHILDID_SELF`), object references and enumerators count as object selections. The reader never translates a control name or its entire value.

Some providers omit `STATE_SYSTEM_FOCUSED` even on the node returned by `accFocus`. If the first state lacks that flag, the reader skips IA2 text, still checks for selected objects and leaves guarded copy available. Once the reader confirms focus, it rechecks the node even when the text read misses. Losing that focus or timing out after confirming it cancels the grab before copy. This supplemental call shares the MTA slot, waits at most 250 ms and tracks its own per-process timeout streak. A stalled or busy UIA read does not start another probe.

### Automatic selection and guarded copy

Automatic selection checks the foreground process and the window under the physical release point for known screenshot tools before reading UIA. On a native miss, focused object controls, selected UIA items, remote clients and known design tools suppress simulated copy. A text cursor at either edge allows a normal copy attempt. Arrow and hand cursors require a text control, and custom cursors require a viewer exception. An unavailable cursor alone does not block copying. Explicit shortcuts bypass these gesture filters.

Touch gestures use native text only. Chromium can consume a touch without producing mouse events. On touchscreen systems with the selection button enabled, Sotto accepts UIA text selection changes and IA2 caret notifications from the foreground `Chrome_WidgetWin_*` window. The UIA subscription lives on a separate MTA thread until focus leaves the window or the setting is disabled. The independent WinEvent hook also works when UIA notifications are absent. A caret notification only requests a read; a collapsed caret is not a selection.

Both paths require recent input with no nearby key press, mouse gesture or wheel event. A suppressed cursor or a promoted finger event matching the last input tick identifies a possible touch. The callbacks do not read the document or retain a provider pointer.

A native notification supersedes the corresponding promoted release. The button follows the selection rectangle when available. An empty touch UIA read can retry once after 150 ms, outside the shared read slot and only if the same control remains current. A timeout, cancellation or protected field stops the retry.

For eligible mouse selections and explicit shortcuts, Sotto can simulate `Ctrl+C` when native reads cannot supply text:

1. **Safety Checks**: Confirms mouse buttons and keys are released (`waitCopyRelease`) and the foreground window still matches. When the original focus HWND is available, Sotto also checks that control before injecting copy, while reading and before restoring the clipboard.
2. **Low-Level Hook Protection**: Sotto temporarily installs `WH_KEYBOARD_LL` and `WH_MOUSE_LL` hooks. The keyboard hook recognizes Sotto's simulated copy keystrokes by their injection flag and the current transaction's unique `ExtraInfo` marker. Any other keyboard input or mouse button event cancels the transaction.
3. **Clipboard Restoration with Exclusion Markers**:
   Before sending `Ctrl+C`, Sotto snapshots the current clipboard. When restoring the original content, Sotto writes three Windows clipboard exclusion formats to request exclusion from history, cloud synchronization, and monitor processing:
   - `CanIncludeInClipboardHistory = DWORD(0)`
   - `CanUploadToCloudClipboard = DWORD(0)`
   - `ExcludeClipboardContentFromMonitorProcessing = BYTE(1)`

   These markers apply only to Sotto's writes. Third-party clipboard managers may not honor them, and temporary writes made by the source application in response to `Ctrl+C` are outside Sotto's control. They do not guarantee that content never enters clipboard history.

4. **Format & Budget Limits**:
   - Total snapshot budget: 128 MiB (up to 128 MiB for `CF_DIB` and `CF_DIBV5`; non-DIB formats limited to 32 MiB combined).
   - Palettes (`CF_PALETTE`) are backed up via `LOGPALETTE` (`GetObjectW`, `GetPaletteEntries`) and restored with `CreatePalette`.
   - Synthesizable `CF_BITMAP` is omitted during backup only after DIB data is securely captured.
   - If a full backup, restoration handles, or a clipboard owner window cannot be prepared, Sotto skips simulated copy when clipboard protection is enabled. By default it still sends the shortcut once. After a sequence change, an ownerless copy can supply stable text while the source remains foreground and input is undisturbed. Automatic restoration requires a matching owner process and sequence. A failed write is logged and the captured selection can still be translated.

---

## 4. Screen Region Capture and Geometry

Implemented in `internal/capture/capture_windows.go`:
- Uses Win32 GDI: captures the virtual screen DC using `CreateCompatibleDC`, `CreateDIBSection`, and `BitBlt`.
- `capture.SnapshotDisplays` resolves each MyGo display ID as an `HMONITOR` and reads its physical bounds before capture. Available snapshots are ready before showing selection overlays. `TestBitBltSmoke` exercises this path on the primary display.
- The selection overlay projects its display snapshot into client coordinates. The OCR crop uses the inverse projection, including mixed DPI and negative screen origins.
- Snapshots have a combined 64 Mi pixel budget. Selections remain limited to 16 Mi pixels or 16,384 pixels per side before crop allocation.

---

## 5. OCR Engines and Runtime Integration

Screen OCR and Screenshot Translation use the engine selected in **Settings → 文字识别**. Only Screenshot Translation automatically sends recognized text to translation services.

Both local engines keep images on the device. Sotto never falls back to an online service. Uniform crops skip OCR entirely.

### PP-OCRv6 Small (default)

- A one-shot `Sotto.exe --ocr-worker` loads the ONNX Runtime 1.31.1 CPU DLL and models before reading pixels. A drag can start this worker before mouse-up.
- RapidOCR v3.10.0 supplies the 50-language model files (`det.onnx`, `rec.onnx`, and `ppocr_keys.txt`). MyGo packages them with the architecture-specific DLLs in `ocr/` beside `Sotto.exe`.
- The pipeline consumes native model outputs directly to avoid full tensor copies. See [tensor ownership](resource-lifecycle.md#capture-and-ocr).

### Windows OCR (WinRT)

- Selecting **Windows OCR** runs `Windows.Media.Ocr` in a PowerShell worker (`winrt.ps1`) and skips PP-OCR preparation.
- By default, screenshots fall back to Windows OCR only if PP-OCR cannot start or initialize. Empty results and per-image errors do not trigger fallback.
- The `--ocr` diagnostic command routes explicit language hints outside PP-OCR's coverage directly to Windows OCR. The corresponding Windows OCR language pack must be installed.

### Online OCR (optional)

Sotto supports OpenAI-compatible vision models, Baidu OCR, Tencent Cloud OCR, and Volcengine OCR. OCR credentials are separate from translation credentials.

With online OCR selected, neither local worker starts. Both features send only the confirmed crop to the provider. Dragging or canceling sends no image. Testing a service uses a bundled sample. Charges may apply.

### OCR Resource Lifecycle

See [capture and OCR ownership](resource-lifecycle.md#capture-and-ocr) for request serialization and worker cleanup. The [OCR resource guide](../resources/windows/ocr/README.md) covers memory benchmarking and model hash verification.

---

## 6. Speech Synthesis and Credentials

- **Speech Synthesis (`internal/speech/sapi_windows.go`)**:
  - Uses Windows SAPI via `SAPI.SpVoice` through COM dispatch (`github.com/go-ole/go-ole`).
  - Executed on a thread locked with `runtime.LockOSThread()`.
  - See [speech idle release](resource-lifecycle.md#idle-release) for voice and COM cleanup.
  - Supports asynchronous speech with `speakAsync` and purges previous speech queues on new requests.
- **Credential Storage (`internal/keys`)**:
  - API keys are encrypted and stored in the **Windows Credential Manager** via `mygo.Secrets`. No plain-text secrets are stored in settings JSON.

---

## 7. Updates and Packaging

- The tray menu uses the [shared MyGo updater](macos.md#8-updates-signing-and-release-packaging).
- Windows packages can use the system WebView2 Runtime to display imported MDict entries. Native windows start without loading WebView2.
- The two-architecture build emits `build/windows-amd64/Sotto.exe` and `build/windows-arm64/Sotto.exe` with their respective OCR assets. MyGo also produces NSIS installers when NSIS is available and `-skip-installer` is absent.

## 8. Desktop Verification and Acceptance

- Automated smoke tests are in `e2e/smoke_windows_test.go`, with DPI mode checks in `e2e/dpi_windows_test.go`; execution instructions are in [e2e/windows.md](../e2e/windows.md).
- Real hardware acceptance tests covering multi-DPI layouts, UIA/clipboard preservation across apps, and PP-OCR memory baselines follow [e2e/windows.md](../e2e/windows.md).
