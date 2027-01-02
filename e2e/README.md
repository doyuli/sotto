# Verification Entry Points

| Layer | Windows | macOS |
| --- | --- | --- |
| Shared logic and native UI Tester | `CGO_ENABLED=0 go test ./...` | `CGO_ENABLED=0 go test ./...` |
| Native engines / isolated system objects | Explicitly enable OCR and capture probes | Explicitly enable Vision, isolated pasteboard, and SCK probes |
| Desktop windows, focus, permissions, and multiple displays | [Windows acceptance](windows.md) | [macOS acceptance](macos.md) |

For subsystem architectures and platform integration details, see [Windows Architecture](../docs/windows.md) and [macOS Architecture](../docs/macos.md).

Tester does not create native windows; symbol loading does not prove actual selection capture or screen capture. Cross-compilation is not platform test execution. Default tests do not synthesize input, modify the general pasteboard, or capture the actual screen.

## Translation bubble keyboard focus

1. In an external editor, invoke selection translation and screenshot translation with their hotkeys in full mode. Without clicking the bubble, press `Esc` and verify focus returns to the editor. Repeat after using the input panel. Typing should not change the result's source. On macOS also check a full-screen Space and confirm the original app remains active.
2. Repeat with two services and press `Ctrl+Enter` on Windows or `⌘+Enter` on macOS. Immediately paste in the editor. Verify the first completed translation in display order, including whitespace. Repeat with the first result still streaming. Pin a bubble, then copy from another one and verify only the focused bubble closes.
3. In Screen OCR, copy and close before submission, then repeat after pressing Enter to translate. Verify the first copy contains the draft and the second the translation. Try an edited source and an active IME composition. Both must leave the clipboard unchanged and the bubble open.
4. Switch apps during acquisition or streaming. Verify late results leave keyboard focus alone. Repeat with auto-hide off. Verify the selection toolbar, PopClip, SnipDo and minimal results preserve source focus. Repeat selection translation and **替换原文** from the same editor.

## Translation bubble position

On Windows and macOS, open **翻译偏好 → 气泡与浮层 → 气泡位置**. Use two displays with different scales when available.

1. With **自动**, check that selection and screenshot results appear near the source. Input should open horizontally centered in the upper part of the screen.
2. With **跟随鼠标**, select text, move the pointer away from the selection and trigger translation. Move again during acquisition. The bubble should appear near the trigger point. For screenshots, check the pointer position at the end of the capture.
3. With **记住上次位置**, drag an unpinned bubble onto the second display, dismiss it and reopen immediately. Restart the app and repeat. Move a pinned bubble, then open a new translation. The last unpinned location should still apply. Disconnect the second display and verify the next bubble is fully visible.
4. With **屏幕居中**, check the first result on each display. Stream a long translation and verify that the header stays still. Drag the bubble and confirm that subsequent updates respect the move. Check that minimal overlays still appear by the source.

## Screenshot editor and pins

Run on Windows and macOS with non-sensitive sample content.

- **Capture** — Start from the tray and the shortcut. Click the frontmost window, then drag to reselect. Check edge resizing, pixel nudges and color sampling on displays with different scales and negative coordinates.
- **Multiple displays** — Select on A, including before the snapshot loads. Drag, click and try `Ctrl/Cmd + A` on B. B stays dimmed without a second selection or loupe. Edit and pin on A. Repeat, cancel from B and start a new capture there.
- **Session** — Repeating the shortcut preserves edits. Cancel and reopen immediately. Check cancellation during capture and display changes mid-selection.
- **Annotations** — Select, move and resize shapes, adjust line and arrow endpoints, and check tool and style changes. Test `Shift` constraints, deletion, undo and redo.
- **Text** — Near a crop edge, choose a Chinese IME candidate, insert a line break with `Shift + Enter` and confirm with `Enter`. Drag without switching tools. Double-click to edit, then press `Esc` to restore the original.
- **Mosaic** — Dab and draw a curve with each of the three brush sizes. The interior stays clear. Undo removes one stroke.
- **Export** — Compare pasted and saved PNGs at original resolution. Check text wrapping, placement and absence of editing controls. Canceling a save leaves existing files intact.
- **Pins** — Pin an annotated crop in place, then pin a different clipboard image. Zoom and opacity must not affect exports. Enable click-through on both and restore both from the tray. Pins hide during capture and return without stealing focus after cancellation.
- **OCR** — Ordinary screenshots make no OCR requests. Test explicit OCR and translation on the annotated crop, then the direct shortcuts in both translation modes.
- **Image Translation** — Start with a custom shortcut, then try the screenshot toolbar after adding annotations. Confirm that releasing the selection starts OCR inside the overlay and that changing the crop restarts OCR only after release. Test mixed DPI, screen edges, narrow and full-screen crops. Confirm the busy sweep, reduced-motion veil and fixed toolbar. Switch both languages during translation without repeating OCR. Check that Escape or a macOS Space change rejects late results. Retry OCR and translation failures separately. Text-only OCR should open the single-service overlay.
- **Image preview and export** — Compare wide and tall images, hold and release Space and check that only blue underlines show full translations on hover. Copy text and images from all three views. Check that unplaced translations appear in text copies. Verify Pin and Save always use the full-resolution translated image without controls or underlines. Confirm the resulting ordinary pin supports drag, zoom and click-through without a hover toolbar. Open the full bubble from the preview and check the original text and chosen languages, including in minimal mode.

## Speech synthesis

1. On macOS, run `SOTTO_MACOS_NATIVE=1 CGO_ENABLED=0 go test ./internal/speech -run '^TestMacVoiceOptions$'` to check installed voice IDs and rate changes silently. On Windows, run `SOTTO_TEST_SAPI=1 CGO_ENABLED=0 go test ./internal/speech -run '^TestSAPIIntegration$'`.
2. In **语音合成**, switch **试听语言** between English and Chinese and compare the same sentence across services. In the editor, use **添加语言** and play two candidates in the new row’s menu. Check that the checkmark stays put and that closing the menu stops playback. Choose a voice by name, save and verify the voice and speed in the toolbar, bubble and history. Restore **使用默认音色** for one language and confirm the others keep their choices. Check that dictionary accent recordings still play.
3. With a test endpoint, preview an unsaved online voice. Check that the selected service stays local. Select the saved service, cancel during synthesis, then play a long passage. Interrupt the connection after the first segment and verify fallback resumes at the unplayed text. Disable fallback and check the error message.
4. Open **添加服务**, return from a draft and select another provider. With test accounts, preview Azure (fetch voices by region), Youdao (US and UK English), SiliconFlow and Doubao at normal and reduced speed. Check language overrides and try an invalid credential.
5. Import the [ElevenLabs example](../examples/plugins/elevenlabs) and a Bob TTS plugin. Check denial and cancellation during a download, preview without activation, uninstall during a long reading and restore without the package.
6. Change the selected test endpoint to another controlled address and leave the key blank. Verify that a preview uses the new address and saved test key, then save and check that the service remains selected. Restore a settings-only backup on a fresh profile and verify that services requiring credentials remain inactive.

## Selection toolbar

With desktop tests enabled, run `CGO_ENABLED=0 SOTTO_DESKTOP=1 go test ./internal/app -run '^TestSelectionButtonAppearsAtThePointer$' -count=5` on each platform. The helper presents the same native toolbar at two positions and checks that an explicit focus request leaves it unfocused. It does not click or send shortcuts.

For the interaction checks, use a disposable rich-text document and a read-only page.

1. Enable **划词后显示工具栏** in **划词辅助**. Check that **翻译** follows the selected display mode and **翻译并替换** matches its shortcut in the editor. Verify the toolbar does not steal focus or offer edits on known read-only text. Right-click the toolbar to disable it for this app, then verify that the shortcut still works. Test both filter modes, adding running apps and files, and verify that each list survives a restart.
2. Enable the other actions and drag **复制** to the front. Check the order after restarting, restoring preferences and undoing the restore. Repeat with a single action enabled.
3. Compare **复制** and **粘贴** with native shortcuts using formatted text. Switch windows or focused controls before dispatch and verify no text is pasted into the new target. Check that manual paste works in an editor that exposes no selection range. Start and stop **朗读** on English, Chinese and numeric selections. Verify that English uses an English voice, Chinese uses a Chinese voice and numbers use the system default.
4. Near each display edge, alternate between short and long toolbars. Verify every icon on mixed-DPI displays. Press one icon and release over another without triggering either action.
5. On Windows, click **复制** and immediately select another phrase. Repeat with two toolbars of equal width that show different actions. The first click must never act on the second selection. Check **粘贴** in an IA2 editor without a UIA text pattern, then repeat after moving the selection to another occurrence of the same word.
6. On macOS, start **翻译并替换** in an editor that uses simulated paste. While it is pending, select a different phrase and click **粘贴**. Check that only the intended selection changes, the original clipboard survives and the next paste responds normally.
7. Enable only **翻译并替换** and **粘贴**. Select read-only text and check that no empty toolbar appears. Enable **朗读**, start playback and quit Sotto while speech is active. Verify the app exits promptly.
8. In a disposable Sublime Text file on each platform, enable **粘贴** and **翻译并替换**. Put distinct text on the clipboard, then select a word in an editor that requires the Copy fallback. Verify both actions appear and the clipboard stays unchanged. Click Paste and verify the original clipboard text is inserted without a preliminary Copy. Repeat with a different selection for translation replacement and verify one undo restores the original.
9. On macOS, verify both edit actions appear in Sublime Text 4 (which exposes only the focused standard window) and an editable Chrome textarea. Check that static text, a read-only textarea and a PDF in Preview offer no edits. Switch focus before the translation finishes and verify the new target stays unchanged.
10. In an editor that handles clipboard shortcuts slowly, queue a selection replacement immediately after clicking **复制** or **粘贴**. Check that the copy finishes before the next clipboard snapshot and the paste consumes the intended content. Repeat after canceling the original operation.

## Remote desktop selection

- Enable the selection toolbar on both computers. Connect with Windows Remote Desktop or Windows App on macOS. Drag and double-click in a remote editor. Verify the remote toolbar stays visible and translates the selection. On a native miss the viewer should log `fallback=skipped reason=remote_client` without sending copy. Repeat with UU Remote and Sunlogin.
- Use the explicit translation shortcut in the viewer. Check the usual copy fallback remains available when the shortcut is handled locally. Keep the viewer open in the background and repeat automatic selection in local Sublime Text. Verify the local toolbar appears and clipboard protection still applies.
- The [client policy](../internal/selection/passive.go) matches the foreground executable or bundle ID. Check the process owning the session window when testing another client version. Browser tabs and renamed executables may be unidentified.

## SnipDo and PopClip

Build with `bun run build:extensions` on macOS or Linux. Install the matching Sotto build and open `build/extensions/Sotto.pbar` in SnipDo or `build/extensions/Sotto.popclipextz` in PopClip. Also check a custom Windows installation directory.

1. Disable Sotto's selection toolbar, select bubble mode, and quit Sotto. Select a multiline passage with Chinese, emoji, quotes and shell punctuation, then click Sotto in the toolbar. Verify one resident instance starts and shows the selection once, without the input panel or an option to replace the original.
2. Keep Sotto running and enable bubble auto-hide. Repeat the action a few times. Check the source app keeps focus, the bubble stays visible after the toolbar closes, and a click outside dismisses it. Check that the input hotkey still opens a focused editor.
3. Switch to minimal mode and select `--settings`. Verify the overlay translates the literal text without opening Settings. Submit another selection while translation is in progress and check that the earlier request cannot overwrite it.
4. Send 18,001 non-whitespace characters through `--translate-stdin` in each mode. Check for the size warning and no partial translation. Confirm the clipboard is unchanged and an ordinary relaunch does not replay the request.
5. Quit Sotto, then pipe 1 MiB of ASCII text to `Sotto --translate-stdin`. Verify that the writer finishes without a broken pipe, Sotto shows the size warning, and the app stays running. Wait for the writer only.
6. Start Sotto from SnipDo or PopClip, dismiss the result, then open Sotto from Start or Launchpad. Verify the same process opens a focused input panel and the tray and hotkeys work. Type a draft and launch again. The draft must remain visible. Repeat in reverse order, starting from the desktop shortcut or Finder and selecting text with the extension. Check that the original process handles the selection and only one tray or menu bar icon remains.

## Native selection fallback

- With clipboard protection enabled and disabled, try text containing emoji and CJK in a standard Windows Edit control and in a macOS editor. Check the translation and clipboard. On a native fallback hit, logs show `edit hit=range` or `ax hit=range` and no clipboard transaction. Check read-only fields and verify password fields expose no text.
- In Sublime Text, drag and double-click to select text. Confirm the button still appears when only simulated copy works. Repeat in minimal mode and with the explicit shortcut. Confirm a changed selection cannot replace unrelated text.

## Translate and Replace

In a disposable document, test the shortcut, the toolbar and the bubble's **替换原文** with an editor that needs simulated paste. Supply an oversized or unreadable clipboard format after selecting text. With **保护剪贴板** off, verify one edit and one undo, with no restore warning. With protection on, verify the clipboard and document are unchanged when a backup is required but unavailable. Toggle protection while a translation is pending and verify the replacement honors the latest setting. Repeat with direct editor writes and explicit toolbar Copy and Paste, which should still work. Change the selection or publish a newer clipboard item during verification and check that no stale edit or restore occurs.

Bind **翻译并替换** in Settings. Use a disposable document in a macOS AX editor, a Windows Edit control and an editor that exposes selections through IA2. Repeat in bubble and minimal mode.

- Select a phrase, invoke the shortcut and verify the same service as in minimal mode supplies a single complete edit. Undo once and check the original text.
- Repeat with **翻译并替换** on the toolbar. If an editor accepts the edit but cannot confirm it, verify there is no retry prompt or second write. A clipboard restoration failure alone should appear only in the log.
- Try a fast translation in an editor that requires simulated paste. No loading overlay should appear after the edit, even while the clipboard is being restored. With a slow service, the loading overlay should disappear before the edit. Dismiss it while still translating and verify that no edit occurs.
- In an editor that exposes the caret through AX or UIA, enable copy-current-line. Invoke the shortcut at a caret, then repeat with a whole line selected and collapse the selection while translation is pending. Neither attempt should change the document. Check that ordinary **划词翻译** still supports editors that require simulated copy.
- In an editor that requires simulated copy, select a phrase and verify replacement and clipboard restoration. Change the selection to different text during translation and verify no paste occurs. Without a native range, copying the same line twice cannot distinguish a caret from a whole-line selection.
- With auto-hide off, start another translation while the first is pending. Verify the old result cannot edit the document. Interrupt a streaming translation and verify no partial text reaches the editor.
- With auto-hide off, try an unsupported selection and a slow service failure. Check that each error disappears after two seconds near the selection, including when it replaces the loading indicator. Hover over the error or **复制译文** for more than two seconds, then move away. Verify the error stays open while hovered and closes two seconds after leaving. Repeat with a completed translation that could not be applied. Click **复制译文** and verify the complete translation is copied once. Ordinary minimal translations should stay open.

## Idle resource acceptance

Repeat on Windows and macOS using the same settings and the [default idle deadlines](../docs/resource-lifecycle.md#idle-release). Sample the same process at startup, after feature use, shortly after the idle deadline, and again a few minutes later without new input. On Windows record private working set and commit size for the main process and any OCR workers; see the [OCR comparison guide](../resources/windows/ocr/README.md#windows-memory-and-latency-comparisons). On macOS record the Activity Monitor memory footprint.

- Enable the offline dictionary and look up an English word. Look up an unlisted English word before the first deadline, wait past the renewed dictionary deadline measured from that miss, then look up the original word again and compare the pronunciation and definitions. The [dictionary regression test](../internal/dictionary/ecdict/index_test.go) checks expiry and index rebuild directly.
- Import two MDX files matching the same headword. Scroll over a long entry with a mouse wheel or touchpad and continue past its copy button into the next card without moving the pointer. Check that a short entry fits its text and that an image loaded after layout expands the card. Follow an entry link, then go back and check the reading position. Switch to the second card, pin and hide the bubble, then restore it. Check the selected book reopens and that collapsing it releases its preview. Move one MDX and use **重新定位** in Settings to restore it in the same position.
- Enable the selection toolbar. Show it, hide it, and wait for its deadline. Select new text and click the button. Verify the pointer placement and the translated selection. Repeat with the toolbar visible across the previous deadline.
- Dismiss the unpinned translation bubble. Translate again before its deadline and verify that the bubble stays visible across the previous deadline. Dismiss it again, wait past the deadline, and verify that the next translation can create a new bubble.
- Play an utterance longer than the speech idle interval. Let it finish, wait a little past the deadline, and play another. Check for uninterrupted playback and correct voice selection after restart.

## Service setup and repair

Use a disposable OS account, test credentials and endpoints you control. See the [provider guide](../docs/services.md) for protocol tests.

- Enable DeepLX with a URL that has no path, such as `http://127.0.0.1:1188`. Verify that translation reaches `/translate` without an authorization header. Enter a token without the `Bearer` prefix and check the request carries exactly one prefix. Clear it and verify the service stays enabled. Try a full custom path and verify it stays intact.
- Compare DeepL with the default URL, a proxy ending in `/v2` and a custom path such as `/deepl`. The first two offer usage lookup. The custom path should receive only translation requests.
- Add two OpenAI-compatible services with distinct endpoints, models and keys. Enable both. Retry one card and check that only its endpoint receives the retry. Check that minimal mode uses the first available automatic translator.
- With Sotto closed, clear the URL of an enabled custom instance in the test profile. Reopen Settings, disable the instance, clear its key and save. Confirm that the original row remains editable and cannot be enabled until repaired.
- With a local Magpie gateway running, compare the built-in translator with **使用本机 Magpie** in a new compatible translation or vision draft. Change the draft URL before saving and check that the prefilled client ID clears. Use a vision-capable model for OCR.
- Test a built-in online OCR provider with the bundled sample and confirm that saving a new service leaves the current engine selected. For a vision service, select it and change its URL to another controlled test endpoint. Check that a probe with the key left blank uses the saved test key, then save and verify the service stays selected. Repeat with a replacement key.
- In both OCR and speech, use **清除** on a saved optional key at a loopback endpoint. Check that the draft request omits the key, use **撤销清除** and check that the next request includes it. Save a removal and verify the service stays selected. Repeat with a required key on an active service. Check the warning, cancel once, then save the removal and verify fallback to local OCR or system speech. Reopen the service and verify that only the cleared field needs repair.
- Import a trusted translation or OCR plugin and turn off any suggested network access. With bubble auto-hide enabled, choose **允许一次** when the plugin connects. Verify the bubble stays open, polling continues without repeated prompts, and another port prompts separately. Choose **拒绝** and verify that a new request to the same address does not prompt again. Add the address in **详情与权限** and retry.
- In a translation bubble, deny a new address and click **重新授权**. Verify only that service retries. Choose **允许一次** and confirm the next chunk of a long translation asks again. Deny it and confirm the partial translation remains visible. Click **重新授权**, choose **始终允许** and confirm the entire translation completes.
- Choose **始终允许** for a new destination and restart. Confirm that access persists. Save a changed API URL and check that the grant list stays unchanged. Test a translation service and an unsaved OCR draft with new endpoints. Each should ask before sending a request. Revoke access during a request and verify it stops.
- In **详情与权限**, add a wildcard for a controlled HTTPS domain alongside an exact address. Check a nested subdomain is allowed and the parent domain still prompts. Append `*` and confirm a new endpoint works without prompting after restart. Reimport an updated archive, then remove only `*`. Both previous rules should remain and other destinations should prompt again.

## Settings Backup and Restore

On both platforms, use a disposable OS account with test credentials and a temporary history database.

- Upgrade from v0.3.11 with recording off, unlimited retention, a cleared shortcut and a custom service. Restart twice and verify the preferences and service order survive in one `settings.json`.
- Save the default selection without a password and verify that it excludes credentials. Enable **包含服务凭证**, check that short or mismatched passwords block export, then confirm a valid password. Check that the dialog adds the extension once and the file hides settings and credentials. Repeat with no saved credentials and verify that settings remain encrypted.
- Reopen the encrypted file after restart and in another disposable account. Verify that a wrong password keeps settings hidden and the original password opens the preview. Repeat with a v1 password-protected file. Verify that export leaves the clipboard and credential store unchanged.
- Export only **翻译服务**. Check that the file excludes global preferences, hotkeys and OCR credentials. Import it twice. Verify that services keep their IDs, backup order comes first, and local-only services remain at the end.
- Check that **保留本机快捷键** starts unchecked on the same platform and checked across Windows and macOS. On registration failure, keep local shortcuts and retry. A v0.4.0 backup without OCR must leave the local engine unchanged.
- Merge translation and OCR services with matching IDs. Complete services win over incomplete ones regardless of the enabled flag. Confirm that keeping a service preserves its endpoint, model, prompt and credentials together. Repeat with overwrite and verify that omitted optional fields are cleared. Cancel the conflict prompt and check that nothing changes.
- Restore a settings-only backup containing a custom translator and a selected remote vision service. Use valid URLs and IDs with detached keys in the test vault. Verify that the old keys are cleared, both services stay pending under their original IDs, and OCR falls back to the local engine. Repeat after restart and check that probes cannot use the old key.
- Start with a local custom translator missing its URL and a vision service missing its model. Restore a complete backup for the same IDs. Use **还原自动备份** and verify that the previous incomplete rows and their original credentials return. A portable export of those incomplete rows should fail.
- After importing new and conflicting services, inspect the local encrypted snapshot for plaintext settings and secrets. Add translation and OCR services with test credentials after the import. Restart and use **还原自动备份**. Cancel once, then confirm. Verify that no password or merge prompt appears, previously detached keys return, both imported and later-added services and their keys disappear, and the original lists, credentials and preferences return. Startup and history preferences stay local.
- Make the test credential store unavailable. Restore must fail before overwriting settings or credentials. Reopen settings with a corrupted snapshot or a missing snapshot key. Verify that **还原自动备份** is unavailable and no settings or keys change.

## Translation History

Run the SQLite acceptance cases and the native UI Tester on the host. The tests use temporary history databases and a fake clipboard.

```bash
CGO_ENABLED=0 go test ./internal/history ./internal/ui/history ./internal/ui/settings ./internal/app -run '^TestHistory' -count=5
```

On macOS, use the SQLite library from a production bundle to verify its actual load and database operations separately from window behavior.

```bash
CGO_ENABLED=0 bun run build:mac -skip-dmg -skip-notarize
MYGO_NATIVE_SQLITECORE="$PWD/build/darwin-arm64/Sotto.app/Contents/Resources/libSqlitecore.dylib" \
  CGO_ENABLED=0 go test ./internal/history -count=1 -v
```

On Windows, verify the architecture-specific package includes `Sqlitecore.dll` beside `Sotto.exe`. With that package on an interactive Windows desktop, check history creation and readback after restart.

- In an external editor, translate at least two entries. Open **翻译历史** from the tray/menu bar and a global shortcut; press the shortcut again while open to confirm it closes and returns focus. Verify the panel shortcut likewise closes a visible transient input panel (without closing pinned, selection, or OCR bubbles).
- Dismiss all Sotto windows after recording a translation. With Sotto in the tray, check that its process still has `sotto.db` open using Process Explorer on Windows or `lsof` on macOS. Reopen history and copy the saved result. Disable recording and confirm earlier entries remain accessible.
- Type a search quickly and press Enter before the filter settles: it must not copy a result from the previous query. Search for a phrase found only in a later provider's translation, clear search via its `×` button, use Up/Down to select an original, and press Enter. Verify history closes, focus returns to the editor, and pasting yields the first stored provider's complete translation (including newlines).
- Look up **water** with **有道查词与翻译**. In the same app session, speak the source with the system voice, play the British and American recordings in quick succession, then speak the source again. Verify each switch starts the selected playback and stops the previous one. On Windows, `SOTTO_TEST_SAPI=1` enables the corresponding native `TestSAPIIntegration` check with a silent MP3. Compare **复制词条** with the text copied from history, including both transcriptions and bilingual examples. Disconnect the network and use history to speak the headword with the system voice. Check the offline dictionary’s single speaker button as well.
- Open history across multiple displays (including displays left/above primary and mixed scales) to confirm placement and saved-bounds preservation. Check the borderless search bar at the top: drag blank space around search to move, resize from edges, and close via the `×` button without changing the clipboard.
- Verify outside click and app-switching dismiss history without copying, while clicking search, **换源翻译**, or the clear-history confirmation keeps it open. With a Chinese IME, confirm Up/Down/Enter during composition do not copy or close, while Escape after composition closes without copying. Double-click an original, copy the original (`复制原文`), copy per-provider results, copy English naming chips (`aB`/`AB`/`a_b`/`A_B`/`a-b`), and collapse/expand result titles; confirm the window stays open and shows toast/checkmark feedback.
- Verify **换源翻译** lists enabled services missing a result for their current mode in order, offers **词典** for single English words with the bundled dictionary, and also for single-line entries up to 100 characters with an imported dictionary (including phrases and non-English headwords), and hides once all eligible services have results. Verify **重译** updates only that service, disabled services remain copyable, switching entries keeps retry feedback scoped, offline retry stays layout-stable without button/icon flicker, and closing mid-request still saves when recording is on.
- Dismiss a normal input bubble immediately after a completed translation appears. Reopen history and verify the completed result is saved; closing before completion must not record partial text.
- Restart the packaged app to verify persistence, provider order, pagination counts, turning off recording without losing existing rows, retention-shortening confirmation, single/full deletion, and quitting from tray/menu bar while open. On macOS, confirm no Dock icon or Space jump; on Windows, confirm foreground focus returns to the editor.

## Tray Click Actions

- Set **点击托盘图标** to the input panel and then to history. For each, verify that the first left-click opens the window, the second closes it, and the third reopens it. The corresponding shortcut should still toggle the window.
- On Windows, repeat with the **托盘菜单** action. Verify that left-click closes the menu whether it was opened by left-click or right-click. The next left-click opens it again. Check all three actions with the icon on the taskbar and in the notification-area overflow.
- With the pointer over the icon, switch away from the window via keyboard, then immediately left-click the icon. It should reopen on the first click. Repeat after opening and dismissing the tray context menu (right-click on Windows; right-click or Control-click on macOS).

## Clearing Global Shortcuts

On Windows and macOS, assign an available combination to a shortcut. Verify another application cannot register it as an exclusive global shortcut while Sotto holds it. Click **清除** in **设置 → 快捷键** and verify the row shows **未绑定**. While Sotto is still running, register the same combination in the other application and confirm it receives the shortcut. Restart Sotto with the other application still holding it. Verify the row stays unbound without a registration error. Release the combination in the other application and rebind it in Sotto.

Clear the selection shortcut and verify the tray or menu-bar hint shows **快捷键未绑定**. With **划词后显示工具栏** enabled, select text with the mouse and use the button to translate.

## Quit with pending settings

On each platform, enable desktop tests and run `CGO_ENABLED=0 SOTTO_DESKTOP=1 go test ./internal/app -run '^TestQuitWithPendingSettings$' -count=5`. The helper opens a passive toolbar and translation bubble, holds a font preference write until the first quit is canceled, then checks that the write reaches a temporary file and both windows close on retry. It uses local sample text and no translation provider.

Run `CGO_ENABLED=0 SOTTO_DESKTOP=1 go test ./internal/ui/snip -run '^TestSnipCloseAndQuit$' -count=5` on both platforms. The helper creates two hidden screenshot panels without capturing the desktop. Closing the first panel must cancel its selection. The second panel must allow app quit.

Separately, use a disposable installation to verify updates. Check that **立即重新启动** starts the installed version with an idle settings queue. If a pending settings task delays the quit, confirm the saved preference and installed version on the next launch.

## Settings Navigation and Drafts

- Open Settings from the tray and verify **翻译偏好** is selected. Switch to **通用**, then use the bubble gear to bring the same window forward. It should stay on **通用**. Close the window and reopen it from the gear to verify it starts on **翻译偏好**. Check that **配置翻译服务** and **划词辅助设置…** still open **翻译服务** and **划词辅助** respectively.
- At the minimum window size, scroll **翻译偏好**, switch to **文本与复制**, and return. Check that each page keeps its position. Use Tab and Space on a switch, then click its label and verify each interaction toggles it once.
- Edit global instructions and a service without saving, then close Settings. Verify the window closes without a prompt and reopens with only saved values. Repeat after submitting a save and check that the write completes.
- Select a service, then reorder enabled services. Verify the active row keeps keyboard focus and Tab reaches its enable switch. Check that a canceled drag leaves the saved order unchanged.
- Edit two services, start adding another, press Esc and verify the new form closes immediately. Verify the other drafts survive. Switch tabs without a dialog, check the “未保存” hint and return to the same service. Verify the edits survive, then quit from the tray with the drafts still open and verify the process exits.
- Enter more than five lines in both instruction editors. Check that the text scrolls inside each field and the variable buttons stay in place. Switch between **翻译偏好** and **翻译服务** and verify each editor retains its own draft.

## Settings Window on Multiple Displays

- Minimize Settings on one display, then open it from the tray/menu bar on another. A normally sized window should fit the second display on the first click. A window that was maximized before minimizing should stay maximized; opening a full-screen Settings window should not resize it.
- Leave the pointer on another display and use the keyboard to open **启用翻译源** in history or **配置翻译服务** in a translation bubble. A normally sized Settings window should open on the source window's display, even when reusing a window already open elsewhere. Maximized and full-screen Settings windows should stay on their current display.

## AI service modes

- Enable a general chat service alongside an ordinary translation service. Switch among **翻译**, **润色**, **总结** and **自定义**, edit each prompt, save and reopen. Check that switching back restores each prompt. Insert variables at a selection and at the caret. Verify an empty custom prompt blocks saving.
- Select a formatted document longer than 1,800 characters. Check that the translation follows cleanup settings, the summary covers the full input, and the polish card preserves the original language. Check speech, copy and replacement on a completed polish card. Summaries should have no replacement action.
- Run the same input and language direction again after changing the service mode. Search for each result in history, copy both and retry the original task. Confirm the other result and the configured mode survive. Check minimal mode skips the non-translation service.
- Round-trip these settings through a settings-only backup and an encrypted backup with disposable credentials. Verify the service retains its selected mode and each prompt.

## Minimal Translation Mode

On each desktop platform, verify the following for **简约翻译模式**.

- Switch modes from the tray menu, **翻译偏好** settings, and the configured shortcut. Reopen the menu to verify its checkmark after each switch. The same tray item should show a filled speech bubble in bubble mode and an outlined bubble in minimal mode. On light and dark Windows taskbars, check for a white S in the filled blue bubble and a blue S on a translucent white fill in the outlined bubble. Both icons should be transparent outside the bubble. On macOS, verify both follow the menu bar tint. Hover to confirm the mode name, then restart in minimal mode and verify the outlined icon appears immediately.
- With the mode off and another app focused, enable it using `⌥F` on macOS or `Ctrl+Alt+F` on Windows. Verify focus stays in the source app and the **翻译偏好** settings switch shows the mode is on. Restart Sotto while the mode is on and verify it is still enabled. Use the shortcut to turn it off. Check that switching in either direction by shortcut or tray menu shows no status popup. Record a custom binding in Shortcuts and verify it takes effect.
- With **简约浮层自动隐藏** off (the default), keep two translations open from different selections, including a request that completes after the next selection. Drag and scroll each independently. The first presentation leaves focus in the source app, a right-click closes its own result, and Escape closes the focused result.
- Enable **简约浮层自动隐藏** in **翻译偏好** settings and restart Sotto. Verify the switch is still on. Show a long result, drag it, and scroll inside it. It should stay open. Click another app's window and verify the result closes. Repeat using the keyboard to switch apps with the result visible.
- With auto-hide on and a result visible, select different text using the keyboard. Press the selection translation shortcut and verify the old result closes immediately. For a slow request, enable history recording and translate text that is new to history. While the first request is still loading, open the manual input panel using its shortcut. Verify the old result stays closed and the canceled text has no history entry. Repeat using the selection translation shortcut on different text to interrupt the slow request.
- With auto-hide on, start a screenshot while a result is visible. Verify the result closes when the screenshot starts and stays closed after you press Escape to cancel the selection. Repeat while a translation is still loading and verify its result never appears afterward.
- With auto-hide on and then off, trigger selection translation without selecting text in an external editor. Verify the error appears in the translation overlay near the pointer.
- With a slow service, verify the loading dots appear after a short delay and the same window shows the result. Close a loading window and verify no result appears for that request. With Reduce Motion enabled, the loading dots stay still.
- With a streaming service, verify the first translated text replaces the waiting state and more text arrives in the same window. Scroll back while it is generating and verify the reading position is preserved. Close another streaming result and verify its late updates do not reopen it.
- Translate a long paragraph. Verify the 320-DIP width limit and six-line viewport, then scroll to the end without a visible scrollbar. Check the display edge, mixed scaling and, on macOS, a full-screen Space.
- On macOS with auto-hide off, switch apps within the same Space and verify results remain, then switch Spaces or put the display to sleep and verify old results have closed and pending translations do not reappear.
- With auto-hide off, capture a region previously covered by a translation. Existing results should be absent from the screenshot and restored after submitting or canceling the capture. Move a result or scroll it before starting the capture so its restored position and scroll offset can be checked.
- Verify the selected service follows saved service order. With auto-hide off, keep a completed overlay and a streaming overlay visible, then disable the mode. Both should stay in place, the stream should finish in its original overlay, and the next selection should open a full bubble. Repeat using **翻译偏好** settings. Toggle while selecting a screenshot region and verify that submitting it still uses the mode in effect when the snip started. Confirm the manual-input shortcut still opens the full panel, and quit from the tray with multiple results visible.

On an interactive Windows desktop, the native first-frame regression test opens a short translation near the bottom of the work area and checks that the card appears with input enabled and without taking focus.

```powershell
$env:SOTTO_DESKTOP = "1"
$env:CGO_ENABLED = "0"
go test ./internal/ui/overlay -run '^TestOverlayAppearsNearWorkAreaBottom$' -v
Remove-Item Env:SOTTO_DESKTOP
```

Regular Windows CI runs noninteractive tests, ONNX runtime/model preflight, repeated WinRT worker requests, e2e vet, and DPI initialization checks on x64. It builds both Windows architectures without installers and checks that each package contains the executable and OCR assets. Regular macOS CI runs noninteractive tests, native image conversion, Vision recognition, and isolated pasteboard tests. It builds and verifies an ad-hoc signed app and DMG and checks that Windows OCR assets are excluded. Full desktop acceptance requires an interactive session, the appropriate permissions, and hardware.

For POSIX shell examples on Windows, set each variable separately in PowerShell with `$env:NAME = "value"` before running the command.
