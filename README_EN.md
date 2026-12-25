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
- Pure-Go Native UI: Built with `CGO_ENABLED=0` with no bundled browser runtime—the system WebView (WebView2 on Windows) is loaded only on demand when viewing an imported MDict entry. Runs as a menu-bar accessory with no Dock icon on macOS; non-activating result overlays stay out of your focus and dismiss automatically on blur.
- Clipboard-Friendly Selection: Sotto prefers Windows UIA or macOS AX and tries to restore the clipboard after simulated copy or paste. Enable clipboard protection in selection settings to skip clipboard-based selection and replacement when backup fails. By default, these operations can continue and leave the source text or translation on the clipboard.
- Screen OCR runs locally by default. Windows defaults to the bundled PP-OCR and falls back to Windows OCR if initialization fails. You can also select Windows OCR directly in Settings → 文字识别 (Text Recognition). macOS defaults to Apple Vision.
- Under Settings → 文字识别 (Text Recognition), add an OpenAI-compatible vision model, Baidu OCR, Tencent Cloud OCR, or Volcengine OCR. OCR credentials are separate from translation credentials. Testing sends a bundled sample. Once you select an online service, both Screen OCR and Screenshot Translation send the confirmed crop to that service. Charges may apply. Editing the active vision endpoint switches OCR back to the local engine. Enter credentials for the new address if required and select the service again.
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
| AI LLMs | OpenAI-Compatible, SiliconFlow, Zhipu AI | Streaming responses, custom models and global or per-service translation instructions. OpenAI-compatible services also support custom base URLs. |
| Machine Translation APIs | DeepL (Free / Pro), Volcengine (ByteDance), Baidu Translate, Tencent Cloud (TMT), Youdao, Microsoft Azure | Bring your own API keys for fast, reliable side-by-side comparison |
| Self-hosted or third-party endpoints | DeepLX | Requires an endpoint URL. The token is optional. |

### Translate automatically and summarize on demand

New services run automatically by default. In **Settings → Translation Services**, you can leave Google Translate on automatic, set an AI service to **Summarize**, and turn off **Automatic execution** for that service. When you select text for translation, the translation appears first. Click **Run** on the AI service’s card in the full bubble whenever you need a summary.

Minimal mode uses the first available translation service set to run automatically. It skips manual services, offline dictionaries, and services in other modes.

### AI modes and prompts

Each supported AI service can **Translate** (default), **Polish**, **Summarize**, or run a **Custom** prompt. Polishing keeps the original language. Summaries use the original language by default, but you can specify a different language in the instructions.

In Custom mode, start with a built-in template or write your own prompt, such as `Translate from {{source}} to {{target}} and preserve code blocks: {{text}}`.

Sotto replaces `{{source}}` with the source language (`auto` for automatic detection), `{{target}}` with the target language, and `{{text}}` with the original input. If you omit `{{text}}`, Sotto sends the input as a separate user message.

> Polish, Summarize, and Custom send the full input to the service. Backups include prompts, so keep secrets out of them.

## Shortcuts & Usage

You can change or clear each global shortcut in **Settings → Shortcuts**. **Translate and Replace**, **Screen OCR**, **Screenshot** and **Pin** have no default shortcuts.

| Action | Windows Default | macOS Default | Description |
| :--- | :--- | :--- | :--- |
| Translation Panel | `Ctrl + Alt + A` | `⌥ Option + A` | Toggle the input bubble (`Enter` to translate, `Shift + Enter` for newline) |
| Screenshot | Unassigned | Unassigned | Drag a region or click a window, annotate, copy, save as PNG, pin, recognize text or translate |
| Pin | Unassigned | Unassigned | Pin the selected screenshot with annotations, or a clipboard image outside capture |
| Screenshot Translation | `Ctrl + Alt + S` | `⌥ Option + S` | Capture any screen region for OCR and instant translation |
| Selection Translation | `Ctrl + Alt + D` | `⌥ Option + D` | Read highlighted text in the active app and pop up results beside it |
| Translate and Replace | Unassigned | Unassigned | Select editable text and press the shortcut to replace it with its translation in the same app |
| Screen OCR | Unassigned | Unassigned | Select a region, then press `Enter` to copy the text and close the bubble, or click **Copy Original** to keep it open |
| Minimal Translation Mode | `Ctrl + Alt + F` | `⌥ Option + F` | Switch future selection/snip results between full Bubble and text-only Overlay |
| Translation History | `Ctrl + Alt + H` | `⌥ Option + H` | Toggle Translation History to search, copy, or retranslate with another service |

- Start Screenshot from the tray or assign keys such as `F1` for Screenshot and `F3` for Pin. After selecting a region, use the Pin shortcut or the toolbar to pin it. Press `C` to copy a hex color. Arrow keys nudge the selection or selected mark by one pixel. Hold Shift to resize. Press Enter to copy, Ctrl/Cmd+S to save, or Esc to cancel. Only explicit OCR and translation actions pass the annotated crop to the chosen OCR engine.
- Press Ctrl/Cmd+A for the current display or hold Space to hide the toolbar. After drawing a shape or confirming text, you can immediately move or edit any mark. The toolbar highlights the selected mark’s tool and shows its style. Click empty space to clear the selection. Pen, Mosaic and Blur stay active for repeated strokes.
- Select a shape to change its color or stroke width. Drag its outline to move it. Drag square handles to resize rectangles and ellipses or adjust either end of a line or arrow. Hold Shift while drawing or dragging a corner or endpoint for squares, circles or lines and arrows at 45° intervals.
- Choose Text and click in the selection to type. Adjust the color and font size as you type. Press Shift+Enter for a new line, Enter to confirm, or Esc to discard the edit. Drag existing text to move it or double-click to edit it.
- With Mosaic or Blur selected, click to dab or drag to paint. The circular cursor shows the brush size. You can undo, move or delete individual strokes.
- Drag pins to move them. Scroll or press `+` / `-` to zoom, double-click or press `0` to reset the initial size, and hold Ctrl/Cmd while scrolling to adjust opacity. Right-click a pin to see its current opacity, choose a preset, zoom, copy or save the original image, enable click-through, or close the pin. When click-through is active, choose **关闭鼠标穿透** in the tray to restore pointer input for all pins.
- Select text before using **Translate and Replace**. Switching windows, typing or changing the selection while waiting cancels the write. If Sotto cannot confirm the original selection, you can copy the translation from the result overlay. Showing the toolbar never simulates Copy. If native selection APIs cannot read the text, Sotto waits until you choose an action that needs it.
- Selection toolbar — Enable it under **Settings → Selection Assistance** and drag actions to reorder them. Translate and Translate & Replace are selected by default. You can also enable Read Aloud, Copy and Paste. Copy and Paste use the source app’s shortcuts. Replacement and paste are hidden for known read-only selections and may appear when an editor does not report editability. Exclude apps or enable the toolbar only in selected apps. Right-click the toolbar to disable it for the current app. Manual shortcuts remain available.
- Bubble Window: Automatically hides on blur, or click the pin icon to keep it visible; press `Esc` to close.
- Minimal Overlay: Drag anywhere to move, scroll smoothly through long results, and press `Esc` or right-click to dismiss—or enable auto-hide on blur in Settings.

### Translate with SnipDo or PopClip

1. Download `Sotto.pbar` for SnipDo (Windows) or `Sotto.popclipextz` for PopClip (macOS) from [Sotto Releases](https://github.com/doyuli/sotto/releases/latest). Double-click to install and enable the extension.
2. Select text and click **Sotto** in the toolbar. Sotto starts if needed and shows your preferred bubble or minimal overlay. The extension can’t replace the selected text.

If the toolbars overlap, turn off Sotto’s selection toolbar in **Settings → Selection Assistance**.

## Back up and restore settings

In **Settings → General → Settings Backup**, choose which app preferences, translation services, and OCR settings to back up or restore.

Backups exclude keyring credentials by default. Select **Include service credentials** and set a password to encrypt the entire file. **URLs and prompts are part of the settings.** Secrets embedded in them appear in plain text in local settings and unencrypted backups. Check both before sharing a file.

Restore applies the selected preferences and merges services by ID, favoring complete accounts. If services conflict, choose whether to keep local services or replace their settings and credentials together. Replacing a service clears any of its local credentials omitted from the backup. After restoring, look under **待配置** in Translation Services to supply missing credentials.

Sotto keeps one encrypted snapshot on this device from before the latest restore. **Restore Automatic Backup** restores preferences, translation and OCR services, and their credentials together, overwriting later changes.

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
2. Permissions: Selection translation requires Accessibility permission; screen snip OCR requires Screen Recording permission.

</details>

## Development & Building

To add a translator or online OCR service, see the [provider guide](docs/services.md) for configuration, credentials, registration and tests.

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
