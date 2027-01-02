# Windows Desktop Acceptance

The checklist below covers Windows desktop regression checks. See [Windows Architecture](../docs/windows.md) for the Win32 and COM integration.

Drive the **built production executable** as a user would: synthesize global hotkeys and inspect windows, focus, and blur. The automated smoke tests inspect Win32 window state. The manual checks also cover visible content and saved files.

## Running

Run from the repository root in an interactive Windows desktop session. Select bubble mode and quit Sotto before the tests. The smoke harness launches the x64 `build/windows-amd64/Sotto.exe` with the OCR assets beside it.

```powershell
$env:CGO_ENABLED = "0"
bun run build:win:x64 -skip-installer
go test -tags e2e ./e2e/ -v
```

## Coverage

| Test | Verification |
|---|---|
| `TestDPIAwarenessAlreadyInitialized` | The test process uses the same per-monitor DPI V2 mode as the app. Repeated initialization confirms the existing mode rather than treating "already set" as failure. Requires no desktop session and can run separately in CI. |
| `TestReopenAfterSnipDo` | Start via `--translate-stdin` with oversized text to show a passive result without calling a provider. An ordinary second launch must exit, leaving the original process with a focused input panel that the panel shortcut can dismiss. |
| `TestPanelAndSelectionShareBubble` | The panel hotkey opens and focuses the input bubble on a DirectComposition surface. Pressing it again closes the session. A third press opens a fresh input session in the same window. After blur hides it, the selection hotkey with no selected text focuses the same HWND with an editable fallback page. Escape returns focus to the source window. |
| `TestSnipOverlay` | The OCR hotkey opens a native screenshot overlay using a transparent DirectComposition window without whole-window fading. Confirms DWM has uncloaked it, `MyGoSurface` exists, and there is no WebView child window; it remains present after 700 ms. Twenty open/cancel cycles alternate Esc and right-click and verify that each round destroys all its HWNDs. Canceling during a drag also destroys each overlay and a new capture can open. |

Hotkey combinations are parsed from the app startup log's "hotkeys in force" line and sent as synthesized input. Tests follow changes to defaults or user bindings rather than hardcoding Alt+A/S/D.

## Known Test Environment Limitations

- At startup, tests confirm per-monitor DPI V2 mode. If it cannot be set and the current mode differs, fail explicitly rather than testing virtualized coordinates under mixed scaling.
- The Windows CI job runs ordinary tests, MyGo vet, and OCR preflight on x64. It vets the desktop smoke tests and runs `TestDPIAwarenessAlreadyInitialized` from that package. CI builds both Windows architectures without installers and checks that each package contains the executable and OCR assets. Desktop interaction and native ARM64 execution require separate validation.
- Hotkeys are synthesized with `SendInput`. The test process first grants the app foreground permission with `AllowSetForegroundWindow`, modeling the foreground rights of real keyboard hotkeys.
- This smoke test covers screenshot-window opening, cancellation, and reopening after drag cancellation. Native Tester separately covers drag geometry and cancel input. The complete Windows drag-to-capture-to-OCR path is covered by the manual acceptance checklist below. `sotto --ocr <png>` can independently check image recognition.

## Translation History

Run the [Translation History checklist](README.md#translation-history) with a built app, a Chinese input method, and an external editor. Check that focus returns to the editor before pasting.

## Tray residency and upgrades

- Close other Sotto windows and dismiss an unpinned bubble. Reopen it after 45 seconds, between [renderer release and window destruction](../docs/resource-lifecycle.md#framework-managed-idle-resources). Check for a blank or stale first frame, compare latency with an immediate reopen, and type Chinese text to check that the first character appears exactly once.
- On a test installation, save a preference and leave Sotto running only in the tray. Run the new installer over that installation. Cancel the exit prompt and verify the old instance still responds. Repeat and accept the prompt. Verify the old process exits, the installation completes, and the saved preference survives relaunch.

## Application and Taskbar Icons

- Install Sotto and verify that `Sotto.exe` in Explorer and the Sotto entry in Start show the transparent bubble.
- Open Settings and confirm its taskbar button shows the transparent bubble. Check that opening translation history still leaves it out of the taskbar.
- From an extracted copy of Sotto, pin `Sotto.exe` directly in Explorer. Launch from the pin and open Settings. Confirm the pinned button becomes the running button without a duplicate and stays transparent before launch, while running, and after quitting from the tray. Repeat with a pin created from the running Settings button.

## Manual Selection and Clipboard Acceptance

Use a Windows desktop. Run `sotto.exe --grab clipboard`, switch to the target app, and select text within three seconds to exercise simulated copy. Compare with `--grab uia`: a successful UIA read leaves the clipboard untouched. The command writes captured text to stdout as JSON and diagnostic metadata to stderr.

- Enable the selection toolbar. Leave text selected behind Snow Shot or Snipaste, draw a rectangle on each display and adjust it after mouse-up. Verify no premature copy, stale button or clipboard change. Repeat with Win+Shift+S and check that the resulting screenshot pastes.
- Select files in Explorer and drag on a design canvas. Check that a native miss sends no copy. Then drag text in a browser, a custom editor with an I-beam and a PDF in Acrobat. Confirm the button translates the selected words. Verify that a selection shortcut can still copy in an editor with a custom cursor.
- In WPS Writer, enable both selection toolbars. Double-click a word and drag over a phrase. Leave the pointer still and verify both toolbars remain visible and the clipboard is unchanged. Check that a confirmed caret does not offer a translation. When the native readers miss, verify that a text gesture can still show actions and that only clicking a text action triggers a selection read through Copy. For a selection logged as `via=nativeom`, use **翻译并替换** on the toolbar and verify one edit, then undo it. Repeat and move the selection to another occurrence of the same word before replacement. Confirm no paste occurs.
- Switch focus between two controls in the same window while a slow clipboard provider is preparing its data. Verify that the second control never receives a simulated copy.
- In a control whose focused UIA child returns no text and whose ancestor reports multiple ranges, use the selection shortcut in full mode. Verify the copied text translates and replacement is unavailable.
- In an IAccessible2 editor where UIA and Edit miss, select a phrase containing emoji. Confirm `msaa hit=ia2_range`, only the selected phrase in the bubble, and an unchanged clipboard. Move the selection or focus during a read and verify the stale result is discarded. Repeat with a protected field and confirm no text or copy.
- Select multiple items in an MSAA list with no UIA text, then select an object reporting `CHILDID_SELF`. Check for `msaa outcome=object_selection` and no automatic copy. Switch focus between two editors sharing an HWND during an IA2 miss and verify neither receives copy. Verify that a slow provider logs a timeout and that a later grab can recover after the worker finishes.
- Exercise an editor that publishes through a helper process, one that accepts only Ctrl+C and a slow editor. Verify Ctrl+Insert runs first and Ctrl+C only follows when no publication appeared within 100 ms. Check for late copies after restoration and after paste. Confirm neither classic consoles nor mintty receive Ctrl+C.
- Double-click a word in VS Code and in your usual chat app. Trigger selection translation with plain text, HTML/RTF, an image, a copied file, and a cut file on the clipboard. Paste after each run and check the original content, formatting, or file operation.
- Copy images from Win+Shift+S, WeChat/QQ/Snipaste, or a browser. Include transparent PNGs, 4K and multi-display screenshots, and palette images. Compare raw bytes for each restored format, including registered formats and both DIB representations. Verify dimensions, pixels, transparency, color, synthesized `CF_BITMAP`, and `CF_PALETTE` colors and flags.

| Action | Expected result |
| --- | --- |
| Start with a 4K DIB and DIBV5 pair within the 128 MiB total budget. | Both formats are restored. |
| Include an unreadable format, exceed 128 MiB total, or exceed 32 MiB across non-DIB/DIBV5 formats. | With protection off, the fresh selection translates and remains available to paste. Neither mode shows a restore warning on success. With protection on, the shortcut explains the skip and offers **截图翻译** in the full bubble. The toolbar may appear before any backup attempt. The minimal overlay explains the failure on click and the original clipboard survives. |
| Select text in an app that publishes clipboard formats in batches without an owner window. | The panel translates the final selection. Pasting yields the same text. |
| Copy a recognizable value, then trigger capture with no selection and no clipboard sequence change. | The bubble shows feedback after the one-second copy wait. The old value stays on the clipboard. |
| Manually copy new content during capture. | The new copy remains available to paste. |
| Move the pointer or scroll vertically or horizontally during capture. | The selection translates. |
| Press the wheel as a middle button, press another mouse button or key, or switch windows during capture. | The pending selection is discarded. |
| Keep the clipboard busy during restoration and stay in the source window. | With protection on or off, the selection still translates. Neither mode shows a restore warning. |
| Switch windows or press a key during that same restoration attempt. | The pending selection is discarded. |

After an interrupted capture, verify that the next shortcut and the manual input panel both work.

- Inspect Windows clipboard history and your usual clipboard manager. Check Sotto's restoration writes for `CanIncludeInClipboardHistory=DWORD(0)`, `CanUploadToCloudClipboard=DWORD(0)`, and `ExcludeClipboardContentFromMonitorProcessing`. The source app's temporary copy may appear in history.
- Check UIA logs for `empty`, `miss`, `timeout`, `slot_busy`, `breaker_open`, and late worker returns. Keep one process running to verify that a blocked worker prevents further COM calls.
- For clipboard failures, check the stage, format ID/name, size or budget, and timing. Logs should omit clipboard content. For a copy without restoration, save the source → UIA → clipboard → end trace and identify both the app supplying the selection and the app that supplied the original clipboard.

For idle resource checks, see [the shared acceptance procedure](README.md#idle-resource-acceptance).

## Selection Replacement

Use disposable files in Cursor, VS Code, and Sublime Text, and also test a native Win32 Edit control. Start from both the floating selection toolbar and the shortcut. Try a streaming translation and select read-only text, including a read-only range inside a writable document. A completed translation can offer **替换原文** when the editor omits UI Automation selection attributes. On click, Sotto checks the source window and control, then compares the available UI Automation range and text. If the text is unavailable, Sotto verifies it with a fresh copy before sending Ctrl+V. Repeat near the end of a large file, including a selection at or beyond 262,144 UTF-16 code units.

- Select dummy text in a password control, including one whose focused child reports an empty range and whose parent exposes the password state. Check for the protected-input result from the shortcut, no floating button, and no `fallback=clipboard` log for that grab.
- Enable clipboard history on Windows 11. Select part of a sentence in Notepad, replace it, and verify the surrounding text, one-step undo, and restoration of the previous clipboard item. Repeat while copying a new item during staging. The newer copy must survive.
- In a freshly opened VS Code, Cursor, or Sublime Text editor, physically double-click a word and use the floating button. Repeat with the shortcut and then with a second selection. Check the button on a completed card, then click it, save, and undo. Test a partial word and a word far from the start of a line. With auto-hide off, shorten a selection without moving its start before clicking and verify the source stays intact. Also collapse a selection to a caret in the same UIA editor with copy-current-line enabled. Select the entire line first so a fresh copy alone would still match. Verify that replacement makes no edit. Repeat with a native Edit control and a read-only selection.
- Click **替换原文** with auto-hide enabled and disabled. The bubble closes once and the editor receives focus. Save and check that only the intended selection changed. Undo once and verify the original file. The native Edit path should leave the clipboard untouched. For an editor using Ctrl+V, check restoration of a known clipboard item and preservation of a new copy made during the attempt.
- In Sublime Text with UI Automation selection text unavailable, select `hello` and replace it after an ownerless copy. Verify one edit and one undo. After paste, the clipboard should contain the verified copy (`hello`). Repeat with a newer clipboard item published before staging or during paste and verify that it survives. A conflicting owner or changed clipboard during verification should report **无法替换原文，请重新划词**.
- With auto-hide disabled, change the selection before clicking. Include different text in an editor using the copy fallback, identical text in another control, and a later occurrence of identical text in an editor exposing UI Automation ranges. Verify the source stays intact. If a paste with UI Automation readback cannot be confirmed, check for at most one edit and a brief status message with the bubble still closed.
- Edit the bubble's source or pin and unpin the bubble. The replace action disappears. Open a fresh selection, copy the translation, then click outside with auto-hide enabled. Verify that the reused bubble dismisses. Repeat a selection in minimal mode and verify the ordinary overlay.

## Manual Native Screenshot Acceptance and Measurement

Pure logic and `ui.NewTester` cover selection gestures, cancellation, stale tasks, and cropping the same pixels displayed in the preview. Tester cannot replace actual Windows composition and multi-display validation.

- On single and multiple displays, including negative coordinates and mixed 100% / 125% / 150% / 200% scaling, verify the frozen preview covers each display. The selection border and DIP size label must agree with the final physical crop. Select cross-display content in separate operations.
- Open a native dropdown or Explorer context menu, then press the screenshot shortcut. Check that the first preview still shows the menu and that OCR receives its text. Try a Chromium menu as well.
- Submit or cancel with Esc/right-click, change the desktop, then reopen capture. The first frame shows the new desktop with a light veil and no previous selection or size label. Repeat with the pointer on an auto-hidden taskbar and with visible taskbars on multiple screens.
- While dragging a selection, press the screenshot shortcut again. The replacement preview and crop contain no trace of the first overlay. Press Esc before a slow snapshot opens and confirm no overlay appears later.
- Repeatedly trigger screenshots, invoke input/selection during capture, switch apps, lose pointer capture, and use Alt+F4. End the current unpinned bubble session; cancellation must not submit OCR or create stale ghost windows. Cross-display focus changes and startup must not cause unintended hiding.
- Disconnect a display or change resolution/layout/scaling during selection. Pending snapshots and active selections are canceled. Reopening uses the current layout.
- In **设置 → 文字识别**, select **Windows OCR** and restart Sotto. Confirm the choice persists. Try **截图识字**, **截图翻译** and minimal screenshot translation with an installed OCR language. Confirm no PP-OCR worker starts during the drag or recognition, and each submitted non-uniform crop runs WinRT once. Switch back to **PP-OCR v6 Small** for the following checks.
- With OCR idle, open the overlay and click without dragging: no OCR child should start. Drag over Chinese or English text until both sides reach 8 DIPs. Check that dragging stays responsive, then release promptly and verify that the same PP-OCR process handles the crop and exits. Check recognition in both languages and confirm the crop has no selection tint, border, or size label.
- Cancel a drag after the PP-OCR child appears and verify it exits. On a fresh drag over text, keep the button down and move the pointer for more than eight seconds after the child appears. Verify it exits before mouse-up; then release and confirm a new worker recognizes the crop.
- Select a solid-color region. Verify the no-text feedback appears, any prepared PP-OCR child exits, and no PowerShell worker starts. Trigger WinRT fallback twice in succession with a non-uniform crop; let the first request finish and cancel the second while PowerShell is running. Verify each PowerShell process exits before the next request.
- Check border and size-label readability on light/dark desktops. Quitting from the tray must actually close all native windows.

## Manual Bubble Edge and Long-Text Acceptance

Requires a Windows desktop session.

Windows tests in `internal/selection` use hidden windows and `NotifyWinEvent` to cover HWND ownership, foreground-notification filtering, foreground notifications without bubble blur, and shared-hook removal. Native menu activation, dismissal, and cross-app switching are covered by the manual checks below.

- Trigger selection and OCR at all four screen corners and above the taskbar. Keep margins; expand left when space to the right is insufficient and upward when space below is insufficient.
- Stream a result in a bubble that opened above its anchor. After the first text appears, check that new lines keep the top edge and the first line in place. Scroll to later text when the bubble reaches the work-area margin. Collapse and expand a card while a second service adds text on the same line, and check that the height transition still runs.
- With auto-hide enabled, change source and target languages using both mouse and keyboard. Opening native dropdowns, confirming an option, or canceling with Esc keeps the bubble visible; confirmation retranslates in the selected languages. Also check dropdowns extending beyond bubble bounds, initial display without focus, pinned bubbles, and disabled auto-hide. Clicking another app or using Alt+Tab, both while a dropdown is open and after confirmation, must still follow auto-hide.
- Open the input bubble on a secondary display and edit a draft; blur to hide, disconnect that display, then press the input hotkey. Clear the input and old translations, and place the bubble on a connected display. Disconnect a display with a visible bubble, change the layout, or reduce resolution; position and maximum height update together. Late results after the current session ends must not update the window or return it to old coordinates.
- Use long source text and multiple long translations. Source text has a height cap; translations expand fully without extra scrollbars inside cards or on the page itself. Content below the header scrolls together; the logo and close/pin buttons remain fixed. The scrollbar starts below the header; wheel input over the header must not scroll content.
- Hover alone does not show scrollbars. Wheel, trackpad, and keyboard scrolling show them; they fade after roughly 900 ms of inactivity. Text wrapping and cards remain stable as scrollbars appear/disappear.
- Pin and drag to a shorter display, continue translation, then unpin. Preserve the dragged position, keep new content within the work area, and retain draggable scrollbars.
- Check 100%, 125%, 150%, and 200% scaling in both themes. Also verify a blank new session from the input hotkey, hiding on blur, and tray quit.

## Manual Streaming Translation Acceptance

Requires a Windows desktop session. Local HTTP simulations and native UI tests cover protocol and state but cannot replace hardware acceptance.

- Enable Bilibili and a configured OpenAI-compatible service together and translate long text. Skeletons disappear when the first text arrives; the title shows "生成中" and the body grows progressively. New text fades in over roughly 150 ms without repeatedly flashing old text. With system reduced motion enabled, new text appears immediately.
- During generation, copy and speech are disabled. On completion, both become available. An English result shows the enabled naming formats.
- Disconnect the network after receiving partial text. Preserve text, show an incomplete notice, and keep copy disabled. Restore the network and retry one card; other cards and reading position remain intact.
- Use a slow model or controlled mock endpoint. Continuous heartbeats/reasoning/translation beyond 30 seconds must not hit an overall time limit. After text arrives, 30 consecutive seconds without data preserves text and reports generation timeout. A successful OpenAI connection test shows "连接成功".
- Return model-unavailable, insufficient-balance, rate-limit, and excessive-input errors from a mock endpoint. Connection tests and normal translation give consistent messages; streaming errors preserve existing text.
- Submit new source text, change languages, or close/reopen during generation. Old streams must not overwrite new content; canceled cards must not remain stuck on "生成中".
- Scroll, select text, and collapse cards during generation. Text selection remains stable and focus does not jump. Check both themes and short work areas.

## Manual Model Configuration Acceptance

- Change OpenAI, SiliconFlow, and Zhipu models separately. Settings persist across restart and remain independent; leaving a model blank restores its default.
- Changing a model clears the previous test result. Model editing is disabled during testing, and the OpenAI address is locked as well.
- Simulate a settings-save failure. The UI rolls back to the last successfully saved configuration; the connection test aborts and asks the user to save again. After another edit and successful save, testing uses the new configuration.

## Manual Bubble New-Session and Initial-Size Acceptance

Requires a Windows desktop session.

- Complete a long translation that expands the bubble beyond 400 DIPs, then blur and trigger screenshot translation. Blur ends the old unpinned session. The new bubble's first visible frame uses the short recognition-state size without flashing old translations or height; it grows normally after recognition.
- Take screenshots in rapid succession, close during recognition, and take another screenshot during recognition. Old OCR and layout acknowledgments must not redisplay the bubble or contaminate a new session. First capture after a cold start must also display normally.
- With the input panel visible, type an unsubmitted draft, manually choose languages, start translation, and press the input hotkey again. The panel closes and its pending translation stops. Press the hotkey again and verify a fresh, focused input session with an empty draft.
- Trigger slow selection capture while input is visible, then press the input hotkey before capture returns. Start a blank input session and revoke old capture; late results must not take over the window. Switching from screenshot selection to input also cancels overlays. Pinned windows always remain independent.
- With a controlled slow service, repeatedly close, change sessions, and quit. Late native height measurements and state updates must not redisplay old windows or expose old content. Initial presentation and sizing also have coverage in `internal/ui/bubble/ui_test.go`, `internal/ui/bubble/layout_test.go`, and regression tests.
- Pin an old bubble, then open new input, selection, or OCR. Pinned content and work remain; the new bubble is independent. Unpin while the new bubble is visible and while it is hidden: confirm the new bubble's HWND is destroyed, the unpinned window retains its content, and the next invocation starts a new session in it. Repeat with auto-hide disabled.
- Check initial size, anchors, and display boundaries at 100% / 125% / 150% / 200% scaling and on a negative-coordinate secondary display. Confirm tray quit still closes all windows.
- With a fast translation service, repeatedly transition from a short loading state to a long translation. Late short layouts must not shrink or persistently clip long content. Streaming growth and card collapse must update window size accordingly.
- Blur to dismiss a bubble during streaming. The current session is canceled; later size updates must not redisplay it. Pin another bubble still translating, then trigger a new entry; the old pinned bubble must continue growing with its translation.

## Manual Native Settings Acceptance

`internal/ui/settings/view_test.go` covers settings saves, credential operations, model configuration, ordering, and keyboard interaction. Use the following Windows desktop checks for regression acceptance:

- Open settings from the tray and bubble; confirm singleton reuse, correct reopening after closure, and process exit through tray quit while settings is open.
- Pin a bubble, open settings from its gear, and overlap the two windows. Settings controls in the overlap should be clickable while settings is focused. Switch away from settings and back to confirm the bubble stays open and settings gives up its topmost position on blur. Repeat with an unpinned bubble and auto-hide off; with auto-hide on, an unpinned bubble should dismiss as settings takes focus. `SOTTO_DESKTOP=1` enables `TestSettingsTopmostTracksFocus` in `internal/platform` to check the native focus transitions.
- Check all six settings tabs, long service lists, and minimum window size in both themes at 100% / 125% / 150% / 200% scaling.
- Operate controls with Tab, Shift+Tab, Enter, Space, and Esc. Check focus and credential drafts after drag reordering and service-group changes.
- Actually save and clear keys, then restart to check Windows Credential Manager persistence. Model and address fields remain locked during connection tests; results after window closure must not affect the new window.
