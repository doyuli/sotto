# Runtime resource lifecycle

Sotto releases runtime resources after idle intervals, at the end of a request, and when a window or the app closes. Each idle deadline starts when its own resource becomes idle. The Go runtime manages garbage collection and returns unused heap pages to the operating system on its own schedule.

## Idle release

| Resource | Platform | Deadline | Release and reuse |
| --- | --- | --- | --- |
| PP-OCR | Windows | 90 seconds after the last request that used PP-OCR completes | Close detection and recognition sessions, discard the recognizer and its dictionary, release the ONNX Runtime environment and memory info, and unload the DLL. The next local OCR request loads them again. |
| Windows OCR fallback | Windows | 30 seconds after the last request that used Windows OCR completes | Close the PowerShell worker's input pipe, terminate the worker, and wait for exit. The next fallback request starts a fresh worker. |
| Selection button | Both | 90 seconds continuously hidden | Destroy the native window. Showing it cancels the timer. The pointer listener can create another button while the feature is enabled. |
| Unpinned translation bubble | Both | 90 seconds after dismissal | Destroy the hidden window. A new presentation can reuse it and cancel the old timer. A pinned bubble closes on dismissal or app quit. |
| Speech engine | Both | 90 seconds after detecting playback completion | Retire the worker. Windows releases the SAPI voice and COM apartment on its owning thread. macOS releases `AVSpeechSynthesizer` on the main thread. Starting another utterance renews the worker's lifetime. On Windows, three consecutive playback-status errors for one utterance also retire the worker, with retries one minute apart. |
| Offline dictionary index | Both | 5 minutes after the last eligible lookup | An eligible lookup renews the deadline even when the word is missing. At expiry the cache drops its reference to the index. The next eligible lookup rebuilds it from the bundled dictionary. |
| Imported MDict files | Both | 90 seconds of inactivity | Each book releases its MDX index and MDD resource volumes on independent timers. Import reuses the validated index for the first lookup. Removal and quit close open archives immediately after active reads finish. |

### Windows OCR deadlines

PP-OCR and Windows OCR keep independent deadlines and share one admission gate. Queued requests and active inference defer release. A canceled native call keeps the gate until it returns. An overdue release can run when the gate is returned. If the gate or worker is busy when release is attempted, the coordinator retries after one second.

Initialization failures can be retried on a later request. A Windows OCR pipe failure or response timeout discards the worker. A failed write can retry the transfer once with a new worker.

`SOTTO_OCR_IDLE` and `SOTTO_OCR_WINRT_IDLE` override the PP-OCR and Windows OCR defaults respectively. Sotto reads the variables at startup. Use positive Go durations such as `10s` or `2m`. Empty values use the defaults. Invalid values log a diagnostic and use the defaults.

See the [OCR coordinator](../internal/ocr/idle.go) and [Windows release implementation](../internal/ocr/lifecycle_windows.go).

## Release on completion or closure

### Capture and OCR

- **Screenshot overlays and snapshots.** Submitting or canceling a screenshot clears the overlays' snapshot references and queues window destruction. Display changes also cancel the session. A submitted capture retains the selected display's pixels until it makes a separate crop. Windows releases GDI handles and the bitmap within each capture. On macOS the capture worker owns the ScreenCaptureKit objects and completion blocks through native completion, including when the caller times out. [Overlay session](../internal/ui/snip/session.go) · [Crop](../internal/ui/snip/capture.go) · [Windows capture](../internal/capture/capture_windows.go) · [macOS capture](../internal/capture/capture_darwin.go)
- **PP-OCR calls.** Cancellation signals ONNX Runtime through a fresh set of run options. The call waits for native inference and the cancellation callback to finish before releasing those options and the input tensor. The output's data and shape are borrowed for the duration of the synchronous consumer. Validation, detection postprocessing, and recognition decoding finish before the output tensor is released. Deferred cleanup also handles consumer errors and panics. [ONNX Runtime bridge](../internal/ocr/onnx_windows.go) · [Native cancellation](../internal/ocr/native_cancel.go)
- **Windows OCR calls.** The PowerShell worker disposes per-request native images and streams and clears managed payload references before waiting for its next request. [PowerShell worker](../internal/ocr/winrt.ps1)
- **Vision calls.** macOS creates and releases `VNRecognizeTextRequest` and `VNImageRequestHandler` per call. Vision manages its internal resources. [Vision bridge](../internal/ocr/vision_darwin.go)

### Windows and translation tasks

- The first expanded MDict card reuses the HTML read by its lookup for the opening response. If the dictionary is reimported or relocated before the opening response, the preview reads the entry from the replacement file. Each visible bubble creates at most one WebView, once the selected entry comes into view. Switching books, collapsing the card, hiding the window, or starting a new full request destroys that view. Restoring a pinned bubble reopens its selected entry when visible. A failed preview falls back to native text until retried. The system browser manages its auxiliary processes. [MDict preview](../internal/ui/bubble/mdict.go)

- Dismissing an unpinned translation bubble cancels its OCR and translation work and clears the current request identities. The window remains eligible for reuse until its idle deadline. On macOS, Space and sleep events cancel stale transient work and dismiss stale results. Pinned bubbles can be hidden by workspace changes and retain their independent jobs for explicit restoration. [Bubble manager](../internal/ui/bubble/manager.go) · [macOS workspace handling](../internal/app/app_darwin.go)
- The minimal-mode status window closes two seconds after showing. Minimal translation results close on dismissal and, with auto-hide enabled, on focus loss or replacement. Closing a result also cancels its pending work and removes its listeners. [Status window](../internal/ui/overlay/status.go) · [Minimal results](../internal/ui/overlay/manager.go)
- Hiding the selection button drops its captured selection and cancels any pending selection read. Disabling the feature stops its pointer listener and destroys its window immediately. [Selection button](../internal/app/selection_button.go)
- Closing history cancels the view's queries and removes its listeners. Closing settings releases the native window, discards unsaved service drafts, cancels connection tests and quota queries, and clears transient UI state. Submitted writes continue through the app-owned settings controller and serial queue, which are reused on reopening. [History window](../internal/app/history.go) · [Settings state](../internal/ui/settings/state.go)
- Translation request completion or cancellation closes response bodies and stops request timers. The last pending history write for a request completes before its conflict-resolution state is dropped. [Streaming request](../internal/translate/openai.go) · [History request completion](../internal/history/store.go)

### Native monitors and clipboard

UIA and AX release native objects after each read. A timed-out native UIA call retains its worker slot until it returns. Simulated copy retains clipboard backups and temporary monitors for the current transaction and restores data only while ownership is confirmed. The temporary global Escape binding used during screenshot capture is removed when the snapshot is accepted or when the session is dismissed. [Windows UIA](../internal/selection/uia_windows.go) · [Windows clipboard](../internal/selection/clipboard_windows.go) · [macOS selection and clipboard](../internal/selection/selection_darwin.go) · [Screenshot session](../internal/ui/snip/session.go)

macOS bridge calls use `macnative.Pool` to drain autoreleased objects. The code explicitly releases objects it allocates or retains. Event monitors and workspace observers keep their blocks until they are unregistered. Loaded system frameworks are cached for the process lifetime. [macOS native objects](../internal/macnative/objects_darwin.go) · [Event monitors](../internal/macnative/events_darwin.go) · [Workspace observers](../internal/macnative/workspace_darwin.go)

### Application quit

App quit cancels active entry work, dismisses selection UI, and closes result windows. The settings controller stops accepting tasks and drains queued writes while the main thread continues processing native calls. The app closes speech, unregisters global hotkeys and listeners, cancels macOS update work, and closes the history store after the app loop returns. [Quit handlers](../internal/app/app.go) · [Settings shutdown](../internal/ui/settings/state.go) · [macOS updater](../internal/platform/updates_darwin.go) · [History shutdown](../internal/app/run.go)

### History record retention

The history store reuses its SQLite connection from successful initialization until app shutdown. History defaults to a 30-day retention period. Users can choose 7 days, 14 days, or unlimited retention, and can delete individual entries or clear all history. The store prunes expired entries at startup, every 24 hours while the app is running, and when a finite retention policy changes. [Defaults and supported options](../internal/config/config.go) · [Daily sweep](../internal/app/history.go) · [History store](../internal/history/store.go)

## Framework-managed idle resources

MyGo releases software rendering buffers and text shaping resources two seconds after a window's last frame, and asks surfaces with idle support to release their own buffers. When a window closes, MyGo also releases its renderer and drops the last frame. Go's shared HTTP transport and the cloned chat transport manage their idle connections, with a 90-second default keep-alive idle timeout. [Chat transport](../internal/translate/openai.go)

Use the [shared idle acceptance checks](../e2e/README.md#idle-resource-acceptance) and [Windows OCR memory and latency comparisons](../resources/windows/ocr/README.md#windows-memory-and-latency-comparisons) to verify behavior on the target OS.
