<p align="center">
  <img src="resources/icons/app/app-icon.png" width="88" height="88" alt="Sotto logo">
</p>

<h1 align="center">Sotto</h1>

<p align="center">
  <strong>Select, snip, compare side by side — a lightweight native translator for Windows &amp; macOS</strong>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <strong>English</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Windows%2010%2B%20%7C%20macOS%2014%2B-blue" alt="Platform">
  <img src="https://img.shields.io/badge/Pure%20Go-Native%20UI-00ADD8" alt="Pure Go Native">
  <img src="https://img.shields.io/badge/Privacy-Zero%20Telemetry-success" alt="Zero Telemetry">
  <img src="https://img.shields.io/badge/License-GPL--3.0-lightgrey" alt="License">
</p>

<p align="center">
  Non-intrusive Selection · Offline Screen OCR · Streaming Multi-Engine Comparison · Minimal Overlays · Identifier Naming Styles
</p>

<p align="center">
  <img src="docs/images/modes-preview.png" width="100%" alt="Sotto Bubble Mode and Minimal Translation Mode preview">
</p>

## Features

### 1. Dual Modes: Deep Comparison or Quiet Reading
- **Bubble Mode** streams results from multiple services side by side and lets you run individual services on demand. You can collapse or retry a result, pin the bubble, listen to a translation, or replace the selected text with it.
- Minimal Translation Mode: Display selection and snip results as compact, text-only floating overlays right beside your target region. Multiple results coexist independently with smooth scrolling and drag-to-reposition, keeping reading and side-by-side work distraction-free—while the input shortcut still summons the full bubble anytime.

### 2. Crafted for Code & Daily Reading
- **Screen OCR** extracts text from any screen region, locally by default. Review, edit, and copy the text in the bubble without sending it to a translation service.
- Identifier Naming Styles: Copy English translations with one click into `camelCase`, `PascalCase`, `snake_case`, `CONSTANT_CASE`, or `kebab-case`.
- Smart Text Preprocessing: In **Settings → 文本与复制 (Text & Copy)**, you can split `camelCase`/`snake_case` identifiers, strip code comments and Markdown syntax, or flatten line breaks from PDFs and docs before translating.
- Search local history by original text or translation. Use the arrow keys to select an entry and press `Enter` to copy the first translation. You can also listen to it or translate the original with another service.

### 3. Native, Lightweight & Private by Default
- Pure-Go Native UI: Built with `CGO_ENABLED=0` with no bundled browser runtime—the system WebView (WebView2 on Windows) is loaded only on demand when viewing an imported MDict entry. Runs as a menu-bar accessory with no Dock icon on macOS; minimal translations and the selection toolbar keep keyboard focus in the source app.
- Clipboard-Friendly Selection: Sotto prefers Windows UIA or macOS AX and tries to restore the clipboard after simulated copy or paste. Enable clipboard protection in selection settings to skip clipboard-based selection and replacement when backup fails. By default, these operations can continue and leave the source text or translation on the clipboard.
- Speech uses system voices by default. In Settings → 语音合成 (Speech Synthesis), adjust the speed, assign voices by language, or use **添加服务** to add Azure Speech, Volcengine Doubao, Youdao, SiliconFlow, an OpenAI-compatible service or an installed speech plugin. Azure and Youdao can select voices by language. For OpenAI-compatible endpoints, enter the base URL, model and voice ID. Sotto appends `/audio/speech` and requests MP3 audio.
- Online previews send a built-in sentence. Once you select an online service, it receives the text you choose to hear from the selection toolbar, bubble and history. Charges may apply. Dictionary recordings retain their original voices.
- Screen OCR runs locally by default. Windows defaults to the bundled PP-OCR and falls back to Windows OCR if initialization fails. You can also select Windows OCR directly in Settings → 文字识别 (Text Recognition). macOS defaults to Apple Vision.
- Under Settings → 文字识别 (Text Recognition), add an OpenAI-compatible vision model, Baidu OCR, Tencent Cloud OCR, or Volcengine OCR. OCR credentials are separate from translation credentials. Testing sends a bundled sample. Once you select an online service, Screen OCR, Screenshot Translation and Image Translation send the selected region to that service. Adjusting the selection in Image Translation sends a new crop. Charges may apply.
- Editing an OCR or speech endpoint keeps the current selection. Blank credential fields reuse saved values. Check the new address before testing OCR, fetching voices or previewing speech, since these actions use the draft address before you save.
- Use **清除** (Clear) to omit a saved credential from tests and previews immediately. You can undo the change with **撤销清除** before saving. Saving deletes the credential from the system keyring. Removing an optional key keeps the service selected. Removing a required key from the active service switches to local OCR or system speech.
- A bundled offline dictionary gives instant phonetics and Chinese definitions for single English words, and you can import local MDX/MDD dictionaries under Settings → Translation Services → Dictionary to render full entries with companion styles and audio.
- Sotto collects no analytics or tracking data. Keys entered in credential fields are stored in Windows Credential Manager or macOS Keychain.

<p align="center">
  <img src="docs/images/dictionary-history-preview.png" width="100%" alt="Sotto Dictionary Lookup and Translation History preview">
</p>

## Translation Engines

Toggle engines, drag to reorder cards, or configure custom LLM endpoints right inside Settings:

| Category | Supported Services | Details |
| :--- | :--- | :--- |
| No separate API key | Offline Dictionary, Youdao Dictionary & Translation, Bilibili (Index), Google Translate, Magpie | Bundled and imported MDX/MDD dictionaries work offline. Online lookups include UK/US pronunciations and bilingual examples. Start the local gateway before using Magpie. |
| AI LLMs | OpenAI-Compatible, SiliconFlow, Zhipu AI | Streaming responses, custom models and global or per-service translation instructions. OpenAI-compatible services support custom base URLs. The API key is optional for loopback addresses. |
| Machine Translation APIs | DeepL (Free / Pro), Volcengine (ByteDance), Baidu Translate, Tencent Cloud (TMT), Youdao, Microsoft Azure, Alibaba Cloud Machine Translation, Caiyun, NiuTrans | Bring your own API keys for fast, reliable side-by-side comparison |
| Self-hosted or third-party endpoints | DeepLX | Requires an endpoint URL. The token is optional. |

### Translate automatically and summarize on demand

New services run automatically by default. In **Settings → Translation Services**, you can leave Google Translate on automatic, set an AI service to **Summarize**, and turn off **Automatic execution** for that service. When you select text for translation, the translation appears first. Click **Run** on the AI service’s card in the full bubble whenever you need a summary.

Full mode hides automatic services that do not support the language pair. Running one manually shows the reason. Minimal mode tries automatic translation services in order, skipping manual services, offline dictionaries, and services in other modes. It moves to the next service when the language pair is known to be unsupported and no translation has been produced.

### AI modes and prompts

Each supported AI service can **Translate** (default), **Polish**, **Summarize**, or run a **Custom** prompt. Polishing keeps the original language. Summaries use the original language by default, but you can specify a different language in the instructions.

In Custom mode, start with a built-in template or write your own prompt, such as `Translate from {{source}} to {{target}} and preserve code blocks: {{text}}`.

Sotto replaces `{{source}}` with the source language (`auto` for automatic detection), `{{target}}` with the target language, and `{{text}}` with the original input. If you omit `{{text}}`, Sotto sends the input as a separate user message.

> Polish, Summarize, and Custom send the full input to the service. Backups include prompts, so keep secrets out of them.

## Plugins

Import a local `.sottoplugin` or compatible `.bobplugin` in **Settings → 插件**, review network access, then configure the service in **翻译服务**, **文字识别** or **语音合成**. Only install code you trust. Plugins can read the text, cropped image and credentials supplied to them. Backups include service settings and exclude code and local permissions.

The [plugin guide](docs/plugins.md) (in Chinese) covers installation, network permissions and [Bob plugin compatibility](docs/plugins.md#bob-兼容范围).

## Shortcuts & Usage

Set or clear individual global shortcuts in **Settings → Shortcuts**.

| Action | Windows Default | macOS Default | Description |
| :--- | :--- | :--- | :--- |
| Translation Panel | `Ctrl + Alt + A` | `⌥ Option + A` | Toggle the input bubble (`Enter` to translate, `Shift + Enter` for newline) |
| Screenshot Translation | `Ctrl + Alt + S` | `⌥ Option + S` | Capture any screen region for OCR and instant translation |
| Selection Translation | `Ctrl + Alt + D` | `⌥ Option + D` | Read highlighted text in the active app and pop up results beside it |
| Image Translation | Unassigned | Unassigned | Translate a capture in place, compare it with the original, and copy or save the image |
| Translate and Replace | Unassigned | Unassigned | Select editable text and press the shortcut to replace it with its translation in the same app |
| Minimal Translation Mode | `Ctrl + Alt + F` | `⌥ Option + F` | Switch future selection/snip results between full Bubble and text-only Overlay |
| Translation History | `Ctrl + Alt + H` | `⌥ Option + H` | Toggle Translation History to search, copy, or retranslate with another service |
| Screenshot | Unassigned | Unassigned | Capture a region or window to annotate, copy, save, or pin |
| Pin | Unassigned | Unassigned | Pin the selected region during capture. Otherwise, pin the clipboard image |
| Screen OCR | Unassigned | Unassigned | Extract text without automatic translation. Click **Copy Original** or press `Enter` to translate |

In a full bubble, press `Ctrl + Enter` (Windows) or `⌘ + Enter` (macOS) to copy the first completed translation in service order. The bubble closes after a successful copy. The shortcut skips dictionary entries, polished text, summaries and custom prompts. If you edit the source, press `Enter` to translate it again first.

Selection and Screenshot Translation hotkeys give the full bubble keyboard focus, so you can also close it with `Esc`. The selection toolbar, PopClip and SnipDo leave focus in the source app.

In the Screen OCR editor, press `Ctrl/Cmd + C` to copy the selection or the full text if nothing is selected. Before submitting a translation, `Ctrl/Cmd + Enter` copies the full source and closes the bubble. After submission, it copies the translation.

### Screenshots and pins

Choose **Screenshot** from the tray menu. Drag to select a region or click a window. Each capture is limited to one display.

- **Switch tools** — The active tool stays on for repeated annotations. Click the highlighted tool again to turn it off, then drag an empty area inside the selection to move it.
- **Annotate** — Drag annotations to move them, drag handles to adjust shapes, or double-click text to edit it. Choose from three **Mosaic** brush sizes and undo each stroke separately.
- **Copy or save** — Press `Enter` to copy the image, `Ctrl/Cmd + S` to save a PNG, or `Esc` to cancel.
- **Pin** — Click **Pin** in the toolbar to keep the selection on top. Drag to move, scroll to zoom, or double-click to reset the size. Right-click to adjust opacity or enable click-through. Choose **关闭鼠标穿透** (Disable Click-Through) in the tray to restore mouse input for all pins.
- **Image Translation** — Choose 图片翻译 in the screenshot toolbar to translate the selection in place. Hold `Space` to see the original or choose 对照 to compare both versions. Pin and Save always use the translated image.

Sotto processes ordinary screenshots locally. Only **OCR**, **Translate** and **Image Translation** pass the annotated selection to your configured OCR engine.

### Text selection and translation windows

- Select text before using **Translate and Replace**. Switching windows, typing or changing the selection while waiting cancels the write. If Sotto cannot confirm the original selection, you can copy the translation from the result overlay. Showing the toolbar never simulates Copy. If native selection APIs cannot read the text, Sotto waits until you choose an action that needs it.
- Selection toolbar — Enable it under **Settings → Selection Assistance** and drag actions to reorder them. Translate and Translate & Replace are selected by default. You can also enable Read Aloud, Copy and Paste. Copy and Paste use the source app’s shortcuts. Replacement and paste are hidden for known read-only selections and may appear when an editor does not report editability. Exclude apps or enable the toolbar only in selected apps. Right-click the toolbar to disable it for the current app. Manual shortcuts remain available.
- Bubble Window: Automatically hides on blur, or click the pin icon to keep it visible; press `Esc` to close.
- Minimal Overlay: Drag anywhere to move, scroll smoothly through long results, and press `Esc` or right-click to dismiss—or enable auto-hide on blur in Settings.

### Translate with SnipDo or PopClip

1. Download `Sotto.pbar` for SnipDo (Windows) or `Sotto.popclipextz` for PopClip (macOS) from [Sotto Releases](https://github.com/doyuli/sotto/releases/latest). Double-click to install and enable the extension.
2. Select text and click **Sotto** in the toolbar. Sotto starts if needed and shows your preferred bubble or minimal overlay. The extension can’t replace the selected text.

If the toolbars overlap, turn off Sotto’s selection toolbar in **Settings → Selection Assistance**.

## Back up and restore settings

In **Settings → General → Settings Backup**, choose which app preferences, translation services, OCR settings and speech settings to back up or restore.

Backups exclude keyring credentials by default. Select **Include service credentials** and set a password to encrypt the entire file. **URLs and prompts are part of the settings.** Secrets embedded in them appear in plain text in local settings and unencrypted backups. Check both before sharing a file.

Restore applies the selected preferences and merges services by ID, favoring complete accounts. If services conflict, choose whether to keep local services or replace their settings and credentials together. Replacing a service clears any of its local credentials omitted from the backup. After restoring, look under **待配置** in Translation Services to supply missing credentials.

When restoring speech settings between Windows and macOS, Sotto keeps the system voices on this device. Online voice choices follow their service. If the selected service needs a missing credential or plugin, playback switches to system speech.

Sotto keeps one encrypted snapshot on this device from before the latest restore. **Restore Automatic Backup** restores preferences, translation, OCR and speech services, and their credentials together, overwriting later changes.

## Download & Installation

Download the package for your platform from [GitHub Releases](https://github.com/doyuli/sotto/releases/latest):

| OS | Architecture | Package |
| :--- | :--- | :--- |
| Windows 10 / 11 | x64 (`x86_64`) | `sotto-setup-<version>-amd64.exe` |
| Windows 10 / 11 | ARM64 (`arm64`) | `sotto-setup-<version>-arm64.exe` |
| macOS 14+ | Apple Silicon (`arm64`) | `sotto-<version>-arm64.dmg` |

<details>
<summary>macOS First-Launch Guide (Gatekeeper & Permissions)</summary>

1. Gatekeeper Approval: The macOS build uses ad-hoc signing. After dragging Sotto to `Applications`, if Gatekeeper blocks the first launch, open System Settings → Privacy & Security and click "Open Anyway" ([Apple Support](https://support.apple.com/en-us/102445)).
2. Selection translation requires Accessibility permission. Screenshots require Screen Recording permission.

</details>

## Development & Building

You can add a translation, OCR or speech service in JavaScript without building Sotto. Follow the [plugin development guide](docs/plugins.md#开发第一个插件) (in Chinese) to package an offline plugin, or adapt the [streaming translation](examples/plugins/translate), [OCR](examples/plugins/ocr) and [ElevenLabs speech](examples/plugins/elevenlabs) examples.

To add a built-in service, see the [provider guide](docs/services.md) for configuration, credentials, registration and tests.

Requires [Go](https://go.dev/) >= 1.27.3 and [Bun](https://bun.sh/):

```bash
bun install                 # Install MyGo CLI toolchain
bun run dev                 # Run desktop app with hot reload
CGO_ENABLED=0 go test ./... # Run unit tests and UI regression cases
bunx mygo vet .             # Check MyGo UI usage and lifetimes
```

<details>
<summary>Release Builds & E2E Testing</summary>

```bash
bun run build:win   # Build Windows x64/arm64 executables, OCR assets, and NSIS installers
bun run build:mac   # Build Apple Silicon .app bundle and DMG (run on macOS)
bun run build:extensions  # Package both toolbar extensions in build/extensions (requires sh and zip)
```

- For single-architecture Windows builds, use `bun run build:win:x64` or `bun run build:win:arm64` (add `-skip-installer` to skip NSIS packaging). For local macOS `.app` verification, run `bun run build:mac -skip-dmg -skip-notarize`.
- See [e2e/README.md](e2e/README.md) for platform probes and desktop acceptance tests.
- Other tools can run Sotto with `--translate-stdin`. Write up to 18,000 characters as UTF-8, then close stdin without waiting for Sotto to exit.

</details>

---

## Acknowledgments

- [Easydict](https://github.com/tisfeng/Easydict): For inspiring Sotto's multi-engine comparison design and user experience.
- [Mygo](https://mygo.egoist.dev/): The lightweight, modern Go desktop UI framework powering Sotto.
- [LINUX DO](https://linux.do/): For the community's support of Sotto.

---

## License

GPL-3.0-only. See [LICENSE](LICENSE).
