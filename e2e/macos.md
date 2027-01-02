# macOS Desktop Acceptance

For idle resource checks, see [the shared acceptance procedure](README.md#idle-resource-acceptance).

Supported scope: macOS 14+, Apple Silicon. Use an interactive desktop session; do not terminate existing user instances. Record the OS version, launch method, display layout, and permission state. For the purego subsystem bridge architecture, see [macOS Architecture](../docs/macos.md).

## Automated Entry Points

```bash
CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=0 SOTTO_MACOS_NATIVE=1 go test ./internal/hotkey -v
CGO_ENABLED=0 SOTTO_MACOS_NATIVE=1 go test ./internal/ocr -run '^TestVisionNativeSmoke$' -count=1 -v
CGO_ENABLED=0 SOTTO_MACOS_NATIVE=1 go test ./internal/selection -run '^TestMac(IsolatedPasteboardItems|CompatibilityPasteboardOwnership)$' -count=1 -v
bun run build:mac -skip-dmg -skip-notarize
CGO_ENABLED=0 SOTTO_DESKTOP=1 go test -tags e2e ./e2e -run '^TestMacPanelFocus$' -count=1 -v
CGO_ENABLED=0 SOTTO_DESKTOP=1 go test ./internal/app -run '^TestMacReopenAfterPopClip$' -count=5 -v
CGO_ENABLED=0 SOTTO_DESKTOP=1 go test ./internal/ui/bubble -run '^TestReusedOCRBubbleFirstFrame$' -count=5 -v
```

The isolated pasteboard tests exercise snapshot, temporary writes, and restoration on a private pasteboard. Grant Screen Recording permission to the ScreenCaptureKit probe process before running this command.

```bash
CGO_ENABLED=0 SOTTO_MACOS_NATIVE=1 go test ./internal/capture -run '^TestMacCaptureNative$' -count=1 -v
```

`TestMacPanelFocus` builds and launches a temporary probe. Its JSON reports unfocused passive presentation, input-mode focus acquisition, main-queue dispatch, and screenshot overlay coverage. It also checks that Settings moves to the floating level when focused and returns to the normal level when the screenshot panel takes focus. Record missing permissions, missing desktop sessions, and assertion failures separately.

`TestMacReopenAfterPopClip` starts an isolated app bundle with stdin and no TMPDIR, dismisses the selection result, and uses Launch Services to reopen it. It checks that the same process presents a focused input panel. Check the installed extension separately with the [toolbar checklist](README.md#snipdo-and-popclip).

## Manual Checklist

All items below require acceptance on actual hardware. Check each after a clean start and during warm operation. Do not report unit-test results as desktop passes.

Run the [Translation History checklist](README.md#translation-history) with a built app, a Chinese input method, and an external editor, including a full-screen Space.

| Preconditions | Action | Expected Result |
| --- | --- | --- |
| Settings is recording a hotkey | Press another Sotto action's combination, then an available one; try arrow-key, punctuation, and Tab combinations | In-app conflicts appear on the current row without triggering translation; recording can continue, and a successful combination takes effect |
| A combination is intercepted by the system or another app | Choose it in "手动设置" and save | Detectable conflicts produce an explicit error; the old binding remains usable without automatic substitution; missing key events alone must not be classified as a conflict |
| A hotkey has been saved | Blur, cancel, close/reopen settings, and restart the app; use both Chinese and English input methods | Recording cancels correctly; saved combinations persist; startup registration failures show "未生效"; macOS configuration and logs use Option/Cmd |
| Accessibility/Screen Recording permission is missing | Trigger selection and screenshots separately, retry after denial, then grant access in System Settings | Explain required permissions and recovery; do not automatically replay old entries; revoking permission produces an explicit error again |
| Menu bar permission shortcuts | Open **系统权限** and choose **辅助功能** and **屏幕录制** in turn | Each opens its corresponding System Settings pane |
| Selection toolbar enabled, text selected behind a screenshot overlay | Adjust a region in ⇧⌘5 and Snow Shot on a secondary display | No stale translation button or injected copy. The region stays adjustable until confirmed |
| Selection toolbar enabled, AX hit testing takes over 250 ms | Drag on the slow surface, then select text in TextEdit | The slow gesture sends no copy. The subsequent selection works normally |
| Selection toolbar enabled | Select Finder rows, drag a design object, then select text in TextEdit | No simulated copy for object selections. Native text still produces a toolbar. Check explicit shortcut fallback separately |
| Selection toolbar enabled, AX cannot identify the selection | Double-click and pan an image in WeChat preview, then double-click and drag over chat text | With standard arrow or grab cursors in the preview, no simulated copy occurs. With an I-beam over text, fallback still works. Verify the explicit shortcut separately |
| Translate & Replace and Paste enabled | Select part of an unsent WeChat draft, try each action separately, then switch chats during translation | Both actions appear and affect only the selected text. Nothing is sent. A delayed translation must not change the new draft |
| WPS Writer and Sotto selection toolbars enabled | Double-click a word and drag over a phrase in a saved document and an unsaved draft. Repeat in a WPS PDF, then use the selection shortcut | Both toolbars stay visible and the clipboard stays unchanged until an action is clicked. With AX text unavailable, check translation, replacement and speech on separate selections. Paste must use the existing clipboard. Check a moved selection cancels replacement. In a recognized PDF, verify a native miss defers Copy until a text action. Confirm the explicit shortcut can still copy immediately |
| Selection toolbar enabled, a custom table exposes AXGroup | Select one row, then multiple rows, then edit text within a row | Selected objects suppress automatic copy. Selecting actual text still works. Logs contain only diagnostic categories and no row contents |
| An editor exposes a selected range through AX | Clear the selection while the range text is being retrieved | A changed or missing range produces no stale translation or simulated copy |
| Accessible text in TextEdit/a browser | Select text and trigger translation; then trigger copy fallback in a target without AX support | The primary path does not modify the clipboard; fallback reads only the current source; compare paths with `--grab ax` and `--grab clipboard` |
| Recognizable backup content on the general pasteboard | Copy text, rich text, images, file URLs, and multiple items separately; trigger fallback, then paste to inspect | Check item boundaries and representations after restoration. With an unreadable or oversized representation and protection off, translation continues without a restore warning in either mode. With protection on, the shortcut explains the skip and offers **截图翻译** in the full bubble. The minimal overlay shows the reason, the passive probe leaves the button hidden, and the original clipboard survives |
| Fallback selection capture is running | Interrupt by copying new content, switching apps, pressing keys, or clicking, then try another selection. Separately, scroll the document with a mouse wheel or trackpad while awaiting translation | New content survives. The current shortcut shows failure feedback when interrupted. A subsequent shortcut can translate immediately. Scrolling alone allows the original selection to translate |
| Auto-hide is enabled | Trigger selection/OCR in an external app without clicking the bubble; use ⌘Tab within the same Space | The full bubble takes keyboard focus without activating Sotto. Switching apps ends transient sessions and stops old streams. With auto-hide off, later results leave focus in the new app |
| Input panel, settings, or screenshot entry | Explicitly open it, type text, and use shortcuts | Keyboard focus is acquired while Accessory and nonactivating policies remain intact, with no Dock icon |
| A pinned translation bubble partially overlaps Settings when opened | Open **配置翻译服务** from the bubble. Click an exposed part of the bubble, then an exposed part of the original app's window. Reopen Settings from the menu bar | Settings comes in front of the bubble and accepts keyboard input. The bubble comes forward when clicked. Settings yields to the original app, stays open, and returns to the same page when reopened |
| A native dropdown menu is open | Confirm/cancel, then click an external app; also check settings and child windows | Internal menu interaction does not dismiss unexpectedly; external interaction follows auto-hide |
| A transient bubble has a slow request | Switch Spaces, enter a full-screen app, sleep/wake, then immediately start a new entry | Old transient work is canceled; late notifications do not close the new entry; no ghost windows appear |
| Pinned bubbles include a slow request | Pin two bubbles and switch Spaces. Restore one from **恢复固定气泡**, reopen the menu, then restore the second from its numbered action and close it | Hiding preserves work and content. Restoration does not resend translation. The menu clears the restore actions after both bubbles become visible. A stale action cannot reopen a closed bubble |
| A pinned input bubble has been restored while another selection entry is still capturing | Unpin, then press the input-panel hotkey | Reacquire the input entry and revoke old capture; late selection results do not overwrite the input panel |
| Retina and non-Retina external displays, including negative coordinates to the left/above | Select known patterns near edges and below the menu bar; change the display layout and retry | Overlay, capture area, and bubble anchor agree; screenshots contain no app tint; display changes revoke old tasks |
| A Finder or browser dropdown menu is expanded | Press the screenshot shortcut, then select menu text from the frozen preview | The preview covers the full display with one menu bar at its original position. The dropdown remains visible in the preview and the crop excludes tint and labels |
| A 6K display or several high-resolution displays are connected | Trigger a screenshot on each display, then cancel and repeat | A display within the snapshot budget can still be used when another display fails. Crops match the preview and repeated cancellation releases the overlays |
| A screenshot request has been submitted | Quickly switch entries or cancel; repeat and inspect resources | Old results do not appear; retain objects until native completion, then release them; workers/windows do not accumulate |
| A screenshot is still waiting for display snapshots | Press Esc before the selection panels appear, then trigger a fresh screenshot | The canceled snapshots never open a panel. The next screenshot opens normally |
| Keychain is available | Save/delete keys, close/reopen settings, and restart the app | Credential persistence remains separate from settings JSON; drafts/stale requests do not leak into the new window |
| System speech is available | Speak repeatedly, replace requests, and quit while work is queued | The latest request supersedes older requests; quitting does not deadlock; queued work does not speak after closure |
| Settings saves are pending and several windows are open | Quit from the tray/menu bar | Tasks drain in order, all OnClose handlers allow closure, and the process actually exits |

## Selection Replacement

Sotto offers replacement after a completed selection translation, including when the editor omits Accessibility text attributes. On click, Sotto checks the source app and compares the window, control, and range when the editor exposes them. If AX cannot read the selected text, Sotto copies it again and requires an exact match before sending a keyboard paste. The native menu and AX setter remain available for verified AX selections. See the [replacement flow](../internal/selection/replace_darwin.go) and [clipboard handling](../internal/selection/replace_paste_darwin.go).

Use a disposable file in TextEdit, Cursor, VS Code, and Sublime Text. Record save and undo separately for each editor.

- Start from both the floating selection toolbar and the selection shortcut. Copy a completed translation immediately. Verify **替换原文** appears for a completed Sublime Text translation when selection capture falls back to Copy. Check a read-only selection and a protected field separately, and verify that neither is edited.
- Select text in a read-only view that exposes its AX range and has a disabled standard Paste command. Click **替换原文** and verify **当前位置无法粘贴译文** appears, the document stays intact, and the clipboard is restored. Repeat in an editable plain-text field with an initially empty clipboard: the staged translation should paste once and undo once.
- In a paste-only editor exposing a selection range and `AXValue` without `AXEditable` or AX setters, try the shortcut, toolbar and bubble. Select a short phrase after an emoji near the end of a long document. Check that only that phrase changes. Repeat in an editor that keeps the inserted text selected and verify there is no false warning. For terminal output that uses the same value fallback, select text and verify translation remains available and no text enters the prompt. Check the IDE’s regular editor separately.
- Click **替换原文** with the bubble focused, with auto-hide enabled and disabled. Verify that the bubble closes once, stays closed, and the original editor receives the edit and keyboard focus.
- Save the file and verify it contains exactly one replacement. Undo once, save again, and verify the original bytes. Repeat with a known clipboard item and check that it can still be pasted after replacement.
- With auto-hide disabled, switch source windows or select different text before clicking **替换原文**. Verify the editor is unchanged and Sotto asks you to select the text again. In an AX editor, repeat with another occurrence of the same text at a different range. For an unconfirmed AX write, verify that the file contains at most one replacement and Sotto reports **未能确认替换结果，请检查原应用**. In each case the status message keeps focus in the editor and the bubble stays closed.
- Copy new content during a clipboard-backed attempt and verify that it remains available afterward.
- Edit the bubble’s source or pin and unpin it. The replace action disappears. Open a fresh selection, copy the translation, and click outside with auto-hide enabled. Verify that the reused bubble dismisses. Repeat a selection in minimal mode and verify the ordinary overlay.

## Verification Coverage

Hotkey checks cover Sotto's internal duplicates, the public system list, and exclusive registrations. Third-party nonexclusive registrations remain a [known limitation](../docs/hotkeys.md#known-limitation-third-party-nonexclusive-registration).

Use the desktop checklist to verify global shortcuts, the general pasteboard, source apps, and the full screenshot workflow. The native capture probe exercises a small capture region.
