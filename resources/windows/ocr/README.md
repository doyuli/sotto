# Windows offline OCR

On Windows, Sotto uses PaddleOCR's PP-OCRv6 small models, executed locally on CPU by ONNX Runtime 1.31.1 (for overall Windows platform architecture, see [Windows Architecture](../../../docs/windows.md)). The [PaddleOCR model documentation](https://github.com/PaddlePaddle/PaddleOCR/blob/main/docs/version3.x/algorithm/PP-OCRv6/PP-OCRv6.en.md) defines their 50-language scope: Simplified/Traditional Chinese, English, Japanese, and 46 Latin-script languages. This does not cover all languages.

Sotto implements language routing within that model scope. Requests without a language hint and explicit supported languages try PPOCR first. Unsupported explicit languages (such as Korean, Russian, Arabic, and Thai) go directly to Windows.Media.Ocr and require an installed OCR language pack. The requested language tag is retained when system fallback is needed.

Non-Latin script variants of the Latin languages are excluded, including regional defaults such as `az-IR`, `az-RU`, `uz-AF`, `uz-CN`, and `ku-IQ` from [Unicode CLDR](https://github.com/unicode-org/cldr-json/blob/main/cldr-json/cldr-core/supplemental/likelySubtags.json). Explicit scripts take precedence: `az-Latn-IR` can use PPOCR. Serbian requires `sr-Latn`. The recognition dictionary and model output classes are fixed together; adding dictionary entries alone cannot add language support.

Tags with an extlang subtag (such as `ms-zsm-Arab-MY`) go directly to Windows OCR: Sotto does not infer the model's support for a more specific language from the primary language tag. Numeric regions such as `es-419` continue to use the normal language routing.

## Resources

The ONNX models and matching dictionary are distributed by [RapidOCR v3.10.0](https://github.com/RapidAI/RapidOCR/blob/v3.10.0/python/rapidocr/default_models.yaml). RapidOCR is the resource source, not the inference engine or Sotto's routing implementation.

| File | Purpose |
|---|---|
| `det.onnx` | Text detection |
| `rec.onnx` | Text recognition |
| `ppocr_keys.txt` | Ordered recognition dictionary |
| `LICENSE`, `NOTICE` | Licenses and copyright notices |

[`internal/ocr/models.json`](../../../internal/ocr/models.json) records asset sizes, SHA-256 hashes, download URLs and tensor contracts. Update both models and the dictionary together. Tests and every local session initialization verify asset integrity.

Keep the dictionary's original LF bytes, whitespace entries and final newline. `.gitattributes` enforces LF on checkout. To repair an old CRLF checkout, restore the tracked dictionary and rebuild:

```powershell
git checkout-index --force -- resources/windows/ocr/ppocr_keys.txt
bun run build:win:x64
```

The models and dictionary live in `resources/windows/ocr`, shared by both Windows architectures. macOS uses the system Vision framework and ships neither these assets nor ONNX Runtime. Runtime DLLs live in `resources/windows-amd64/ocr` and `resources/windows-arm64/ocr`. MyGo builds combine the Windows assets and architecture-specific DLLs into `ocr/` beside `Sotto.exe`. `SOTTO_OCR_DIR` overrides that directory and must contain the complete model set and matching DLLs.

## Recognition behavior

- The screenshot UI supplies no language hint. By default it tries PPOCR first without detecting the screenshot's script in advance. Selecting Windows OCR in **设置 → 文字识别** skips PPOCR for screenshots, including drag preparation. The diagnostic `--ocr` command keeps its default language routing. Nonempty misrecognitions of unsupported scripts are returned as local results.
- Detection defaults to `min(4, runtime.NumCPU())` inference threads. Recognition uses 2.
- After detection, ONNX Runtime releases unused CPU arena regions. The recognition session reuses its arena across text lines.
- Default detection targets a short side of 448, capped at 1 Mi pixels and a 4,096-pixel side. Horizontal strips wider than eight times their height skip enlargement when the original crop is at least 48 pixels tall; padding, stride alignment and resource caps still apply. Narrower or very short crops keep the normal target. Recognition crops use the original screenshot.
- For supported languages or no hint, only failure to start the PP-OCR worker or initialize its engine triggers one system OCR fallback. Empty text, low confidence, recognition or layout errors, cancellation and deadlines do not switch engines. Explicit language hints outside the local model's scope go directly to system OCR.

Source images are limited to 16 Mi pixels and a 16,384-pixel side; detection to 1,000 candidates; recognition inputs to 3,200 pixels wide at the model height of 48. Lines with a normalized width of 3,201–3,520 are resampled across their full width to fit. Longer lines are recognized in overlapping sections and merged by token position into one line with the original bounding box. Each screenshot allows up to 1,000 recognition calls, including the extra sections. If a call fails or the budget runs out, the entire request fails without returning partial text or switching engines. Complex tables, vertical/inverted text and exact code indentation are not guaranteed.

Screenshot capture applies the same source-image budget after DPI conversion and client-bound clipping, before creating a GDI DIB or Go image. Win32 coordinate ranges and pixel-storage arithmetic are checked before narrowing or allocation. Oversized selections ask the user to select a smaller region.

## Worker lifetime

Each PP-OCR or WinRT attempt runs in a dedicated child process. See [capture and OCR ownership](../../../docs/resource-lifecycle.md#capture-and-ocr) for cleanup and cancellation.

With PP-OCR selected, screenshot selection attempts preparation once when the drag reaches 8 × 8 DIPs. Opening the overlay or pressing the pointer does not start OCR. If OCR is busy, preparation is skipped rather than queued. The eight-second timer starts with preparation. Moving the pointer does not reset it, and releasing the button does not stop it: the preparation task must receive the crop. Canceling the drag or reaching the deadline retires the worker.

For non-uniform images, `--ocr` and screenshots without a prepared worker start OCR on demand. If preparation failed to start the worker or initialize its engine, recognition uses the usual system fallback without retrying the same startup. WinRT never starts speculatively.

An exactly uniform crop returns no text before language routing, without waiting for other OCR jobs or running either engine. It still retires its own prepared worker. Near-uniform crops use normal recognition so faint text is not skipped.

## Diagnostics

During development, capture the same region several times in the app and inspect the terminal's `ocr:` summary: total time, selected engine, detection size, main stage durations, risk reasons and fallback costs. Failed requests additionally log full attempt details. These logs exclude recognized text and image data. Full diagnostics remain available in the recognition result; numeric fields ending in `Us` are microseconds.

On-demand local attempts include worker startup, model verification, and session initialization. Prepared attempts can overlap startup and initialization with selection; their initialization timing still reports the full model-loading duration even when it occurred before submission. Detection/recognition inference timings include the native bridge and cleanup, excluding synchronous output consumers. Detection postprocessing and CTC decoding retain their separate timing fields. Logged OCR time includes any recognition queue wait, but excludes screenshot capture, selection time, and translation. It also excludes final prepared-worker cleanup outside the recognition call, so measure submission-to-return separately for end-to-end OCR comparisons. Both engine attempts remain visible when fallback supplies the final result. Uniform images report `selection=solid-color` with no engine attempts.

For comparisons, set environment variables before launching a fresh app process:

| `SOTTO_OCR_PROFILE` | Short-side target (regular / wide strip) | Long-side cap | Pixel budget | Detector shrinking |
|---|---:|---:|---:|---|
| `balanced` (default) | 448 / native scale | 4,096 | 1 Mi | Bilinear |
| `quality` (opt-in) | 448 / native scale | 4,096 | 2 Mi | Area sampling when both axes shrink |
| `legacy` | 736 / 736 | 4,096 | 4 Mi | Bilinear |
| `bounded` (experimental) | 64 / native scale | 960 | 1 Mi | Bilinear |

Use `quality` for dense small text on large screenshots when the default misses lines. Start Sotto from PowerShell with `$env:SOTTO_OCR_PROFILE = 'quality'; .\Sotto.exe` after closing any running instance. This spends more time and peak memory on large inputs and is not an automatic retry; ordinary screenshots do not always benefit. Set `balanced` before launching to restore the default.

`SOTTO_OCR_DETECTOR_THREADS` overrides detector threads (1–16). The default uses up to 4 threads, capped by the logical CPU count; explicit overrides are not capped. Recognition stays at 2. Each local worker reads its configuration at startup. Smaller detection inputs and additional threads require accuracy and performance checks on the target device.

### Windows memory and latency comparisons

Keep a build of the previous commit and fixed, non-private screenshot samples. Compare builds on the same Windows host, CPU, architecture and environment. Use Task Manager to observe CPU, working set, commit size, thread and handle counts for the main process and its PowerShell worker separately. Record the build and scenario alongside each observation; a smaller working set alone does not establish that all allocations were released.

Compare the main process at startup and after each screenshot. Sample its private working set and commit size together with the PP-OCR child during preparation and recognition. Verify that the child exits after success and cancellation, and that a subsequent screenshot starts a fresh worker. Compare end-to-end latency for a single line and a full screen.

For drag preparation, measure overlay presentation, drag-to-release time, and release-to-result time separately. Use the [Windows screenshot checklist](../../../e2e/windows.md#manual-native-screenshot-acceptance-and-measurement) to verify worker reuse, cancellation, and expiry.

Repeat at least 20 requests and check worker, handle, and thread counts. Exercise Chinese, English, long screenshots, empty results, and language-pack fallback. Check that each WinRT fallback starts a fresh PowerShell process and reaps it before returning.

## Build and verification

```powershell
$env:CGO_ENABLED = "0"
go test ./internal/ocr/...
bun run build:win
```

On Windows, verify packaged runtime loading, model output shapes, and repeated requests against the real Windows OCR worker and installed language packs:

```powershell
$env:SOTTO_OCR_PREFLIGHT = "1"
go test ./internal/ocr -run '^(TestV6SmallRuntimePreflight|TestWinRTNativeRepeatedRequests)$' -count=1 -v
Remove-Item Env:SOTTO_OCR_PREFLIGHT
```

The preflight also exercises consumer errors, cancellation and panic recovery before reusing each native session, and checks both model output contracts including a maximum-width recognition tensor. Windows CI also runs the packaged x64 executable twice against the screenshot fixture. The default tests use fake runners/clocks and helper child processes; native model loading and inference remain opt-in. The preflight does not measure recognition accuracy or end-to-end reconstruction latency. Check real screenshots on x64 and ARM64: small text, light/dark backgrounds, mixed Chinese/English, code and numbers. Confirm nonempty local results with confidence risks or partially empty lines use one local attempt and retain their diagnostics. Uniform crops should skip both engines and reap any prepared child; non-uniform crops with empty final local text should use only PP-OCR. Corrupt or missing local resources should trigger one WinRT attempt. Also check missing language packs, repeated captures, cancellation, and immediate WinRT process cleanup.

To compare Go allocation traffic with and without the former recognition-output copy:

```powershell
$env:SOTTO_OCR_PREFLIGHT = "1"
go test ./internal/ocr -run '^$' -bench '^BenchmarkV6SmallRecognitionOutput$' -benchmem -count=3
Remove-Item Env:SOTTO_OCR_PREFLIGHT
```

Both benchmark cases run the same warm native recognition model and checksum consumer on a zero input. `copied` adds a full output copy; `borrowed` consumes native storage directly. The comparison reports Go allocation traffic and bridge/inference time, excluding image preprocessing and CTC decoding. Native allocations and complete-OCR peak/idle process memory require desktop sampling.

Capture acceptance additionally covers 1080p/4K selections, mixed DPI and negative monitor origins, and rejecting an over-budget physical selection before GDI allocation. A valid clipped selection must still work even when its unclipped dimensions exceed the budget. Check the smaller-selection error text in the screenshot bubble.
