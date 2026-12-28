# Runtime resource lifecycle

Sotto releases runtime resources after idle intervals, at the end of a request, and when a window or the app closes. Each idle deadline starts when its own resource becomes idle. The Go runtime manages garbage collection and returns unused heap pages to the operating system on its own schedule.

## Idle release

| Resource | Platform | Deadline | Release and reuse |
| --- | --- | --- | --- |
| Selection toolbar | Both | 30 seconds continuously hidden | Destroy the native window. Showing it cancels the timer. The pointer listener can create another toolbar while the feature is enabled. |
| Unpinned translation bubble | Both | 90 seconds after dismissal | Destroy the hidden window. A new presentation can reuse it and cancel the old timer. A pinned bubble closes on dismissal or app quit. |
| Speech engine | Both | 90 seconds after detecting playback completion | Retire the worker. Windows releases the SAPI voice and COM apartment on its owning thread. macOS releases `AVSpeechSynthesizer` on the main thread. Starting another utterance renews the worker's lifetime. On Windows, three consecutive playback-status errors for one utterance also retire the worker, with a one-second delay before the first retry and a one-minute delay before the final retry. |
| [Bundled ECDICT index](../internal/dictionary/ecdict/index.go) | Both | 90 seconds after the last eligible lookup | The dictionary translator and [OCR layout](../internal/ocr/ocr.go) share the index. An eligible lookup from either renews the deadline even on a miss. At expiry the cache drops its reference to the index. The next eligible lookup rebuilds it from the bundled dictionary. |
| [Imported MDict files](../internal/dictionary/mdict/library.go) | Both | 90 seconds of inactivity | Each book releases its MDX index and MDD resource volumes on independent timers. Import reuses the validated index for the first lookup. Removal and quit close open archives immediately after active reads finish. |

## Release on completion or closure

### Capture and OCR

- **Screenshot overlays and snapshots.** Submitting or canceling a screenshot clears the overlays' snapshot references and queues window destruction. Display changes also cancel the session. A submitted capture retains the selected display's pixels until it makes a separate crop. Windows releases GDI handles and the bitmap within each capture. On macOS the capture worker owns the ScreenCaptureKit objects and completion blocks through native completion, including when the caller times out. [Overlay session](../internal/ui/snip/session.go) · [Crop](../internal/ui/snip/capture.go) · [Windows capture](../internal/capture/capture_windows.go) · [macOS capture](../internal/capture/capture_darwin.go)
- **Uniform crops.** Both platforms return no text for an exactly uniform crop without waiting for another OCR job or invoking an engine. If Windows has already prepared a worker for this crop, it cancels the worker and waits for it to exit before returning. [Recognition entry](../internal/ocr/ocr.go) · [Preparation lifecycle](../internal/ocr/prepared.go)
- **PP-OCR calls.** On Windows with PP-OCR selected, a drag reaching 8 × 8 DIPs can start one worker to load models in the background if OCR is idle. The eight-second timer starts with preparation; pointer motion does not reset it. The preparation task stops the timer when it accepts the crop, not on mouse-up. It can reuse the worker even while models are loading. Canceling the drag or reaching the deadline retires the worker; a crop arriving after expiry uses OCR on demand. The parent waits for worker exit before fallback or the next request. [Preparation lifecycle](../internal/ocr/prepared.go) · [Worker protocol](../internal/ocr/ppworker.go) · [Windows worker](../internal/ocr/ppocr_windows.go)
- **Windows OCR.** Both direct and fallback requests start PowerShell for one image. The script disposes native images and streams before sending its response. The parent terminates and waits for the worker on success, failure, cancellation, or timeout. A failed write can retry once with a fresh worker. Both OCR engines share one admission gate through cleanup. The former `SOTTO_OCR_IDLE` and `SOTTO_OCR_WINRT_IDLE` settings have retired. [Worker lifecycle](../internal/ocr/winrt_worker.go) · [PowerShell worker](../internal/ocr/winrt.ps1)
- **Online OCR.** Only a confirmed crop reaches the selected endpoint. A drag starts no worker or network request. The engine validates the service before encoding, then the app rechecks the selection while reading credentials before submission. Online requests share the screenshot deadline, reject redirects and never retry with a different engine. Vision models supply formatted text. Cloud OCR uses local layout when all lines have boxes. [Online requests](../internal/ocr/online.go) · [Provider catalog](../internal/providers/builtin.go) · [Cloud requests](../internal/providers/internal/ocrwire/http.go)
- **Vision calls.** macOS creates and releases `VNRecognizeTextRequest` and `VNImageRequestHandler` per call. Vision manages its internal resources. [Vision bridge](../internal/ocr/vision_darwin.go)

### JavaScript plugins

With no local grants, startup skips plugin file access. The app links MoeJS into the executable and initializes its Go packages at startup. It creates a JavaScript runtime and event loop only for a plugin call.

For existing installations, startup verifies each archive and keeps its manifest. The first call reads and verifies the archive again before compiling it. A new import compiles during validation and retains its verified archive for the session. Compiled modules can be reused until the package is replaced, removed or the app quits. Each invocation has its own runtime, credentials and HTTP requests. Changing permissions cancels active jobs, including those waiting between translation chunks. [Loading](../internal/plugin/install.go) · [Execution](../internal/plugin/runtime.go) · [Cancellation](../internal/plugin/catalog.go)

### Windows and translation tasks

- The first expanded MDict card reuses the HTML read by its lookup for the opening response. If the dictionary is reimported or relocated before the opening response, the preview reads the entry from the replacement file. Each visible bubble creates at most one WebView, once the selected entry comes into view. Switching books, collapsing the card, hiding the window, or starting a new full request destroys that view. Restoring a pinned bubble reopens its selected entry when visible. A failed preview falls back to native text until retried. The system browser manages its auxiliary processes. [MDict preview](../internal/ui/bubble/mdict.go)

- Dismissing an unpinned translation bubble cancels its OCR and translation work and clears the current request identities. The window remains eligible for reuse until its idle deadline. On macOS, Space and sleep events cancel stale transient work and dismiss stale results. Pinned bubbles can be hidden by workspace changes and retain their independent jobs for explicit restoration. [Bubble manager](../internal/ui/bubble/manager.go) · [macOS workspace handling](../internal/app/app_darwin.go)
- The minimal-mode status window closes two seconds after showing. Minimal translation results close on dismissal and, with auto-hide enabled, on focus loss or replacement. Closing a result also cancels its pending work and removes its listeners. [Status window](../internal/ui/overlay/status.go) · [Minimal results](../internal/ui/overlay/manager.go)
- Hiding the selection toolbar drops its captured selection and cancels any pending selection read. Disabling the feature stops its pointer listener and destroys its window immediately. [Selection toolbar](../internal/app/selection_button.go)
- Closing history cancels the view's queries and removes its listeners. Closing settings silently discards unsaved service and global instruction drafts, releases native resources, cancels connection tests and quota queries, and clears transient UI state. Submitted writes continue through the app-owned settings controller and serial queue, which are reused on reopening. [History window](../internal/app/history.go) · [Settings state](../internal/ui/settings/state.go)
- A [multi-chunk translation](../internal/translate/stream.go) reuses its resolved Magpie gateway or YoudaoWeb session until that job ends. [Baidu’s rate limiter](../internal/providers/baidu/translate.go) is shared across jobs and connection tests.
- Translation request completion or cancellation closes response bodies and stops request timers. The last pending history write for a request completes before its conflict-resolution state is dropped. [Streaming request](../internal/providers/internal/chat/client.go) · [History request completion](../internal/history/store.go)

### Native monitors and clipboard

UIA and AX release native objects after each read. A timed-out native UIA call retains its worker slot until it returns. Simulated copy retains clipboard backups and temporary monitors for the current transaction and restores data only while ownership is confirmed. The temporary global Escape binding used during screenshot capture is removed when the snapshot is accepted or when the session is dismissed. [Windows UIA](../internal/selection/uia_windows.go) · [Windows clipboard](../internal/selection/clipboard_windows.go) · [macOS selection and clipboard](../internal/selection/selection_darwin.go) · [Screenshot session](../internal/ui/snip/session.go)

macOS bridge calls use `macnative.Pool` to drain autoreleased objects. The code explicitly releases objects it allocates or retains. Event monitors and workspace observers keep their blocks until they are unregistered. Loaded system frameworks are cached for the process lifetime. [macOS native objects](../internal/macnative/objects_darwin.go) · [Event monitors](../internal/macnative/events_darwin.go) · [Workspace observers](../internal/macnative/workspace_darwin.go)

### Application quit

App quit cancels active entry work, dismisses selection UI, and closes result windows. The settings controller stops accepting tasks and drains queued writes while the main thread continues processing native calls. The app closes speech, unregisters global hotkeys and listeners, and closes the history store after the app loop returns. [Quit handlers](../internal/app/app.go) · [Settings shutdown](../internal/ui/settings/state.go) · [History shutdown](../internal/app/run.go)

### History record retention

The history store reuses its SQLite connection from successful initialization until app shutdown. History defaults to a 30-day retention period. Users can choose 7 days, 14 days, or unlimited retention, and can delete individual entries or clear all history. The store prunes expired entries at startup, every 24 hours while the app is running, and when a finite retention policy changes. [Defaults and supported options](../internal/config/config.go) · [Daily sweep](../internal/app/history.go) · [History store](../internal/history/store.go)

## Framework-managed idle resources

MyGo releases software rendering buffers and text shaping resources two seconds after a window's last frame, and asks surfaces with idle support to release their own buffers. When a window closes, MyGo also releases its renderer and drops the last frame. Go's shared HTTP transport and the cloned chat transport manage their idle connections, with a 90-second default keep-alive idle timeout. [Chat transport](../internal/providers/internal/chat/client.go)

Use the [shared idle acceptance checks](../e2e/README.md#idle-resource-acceptance) and [Windows OCR memory and latency comparisons](../resources/windows/ocr/README.md#windows-memory-and-latency-comparisons) to verify behavior on the target OS.
