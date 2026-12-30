# Design

## Brand

Sotto is a quiet, precise desktop utility: it stays out of the way, shows the answer immediately, and makes comparison effortless. The reusable brand system is a neutral surface ladder with a single blue signal color, system UI type, soft corners, and one speech-bubble S mark.

- **Mark** — The macOS app uses the speech-bubble S on a `#1B2436` rounded tile (`rx="224"`). The Windows app, Start menu, and taskbar use the speech-bubble S on a transparent canvas. The speech bubble uses `#2F7FE8` (`AccentLight`), and the S uses `#F7FAFF`. The 20 DIP in-app variant uses the theme accent for the bubble and the panel color for the S. The speech-bubble S is the only decorative brand element. Keep wordmarks out of the panel.
- **Color**: the blue accent belongs to the mark, the detected-language word, and focus rings. Everything else is a neutral: panel, recessed control, card title strip, card body. Never use flags, third-party service logos, or a browser-opening icon.
- **Type**: one system sans. The reading size defaults to 14 DIP. Labels use 13 DIP and metadata uses 12 DIP. Body line height is 1.55–1.65 for Chinese.
- **Shape** — The bubble window uses 12 DIP corners on macOS and the system’s 8 DIP corners on Windows 11. On Windows 10, MyGo clips the bubble content to 12 DIP corners when DirectComposition is available. Inside the app, bubble cards use a 10 DIP radius, settings cards 12 DIP, and icon buttons 6 DIP. A single soft shadow gives the panel elevation.
- **Icons**: use a consistent stroke and subdued color, with stronger contrast on hover. Use `ActionIconSize` for compact actions.
- **Voice**: direct Simplified Chinese; controls name their action; errors name the problem and the recovery.

### Icon assets

| Directory | Artwork and usage |
|---|---|
| [`resources/icons/app`](resources/icons/app) | `app-icon.svg` supplies the 1024 px PNG for macOS development and the README, plus the ICNS for macOS releases. `app-icon-windows.svg` supplies the transparent 1024 px PNG for the Windows executable, installer, and updater. |
| [`resources/icons/tray`](resources/icons/tray) | Each platform has filled and outline variants. The PNG exports are 36 px on macOS and 64 px on Windows. |
| [`resources/icons/ui`](resources/icons/ui) | The bubble header and selection button embed these theme-aware SVGs directly. |

Edit the SVG and refresh its PNG or ICNS exports in the same change. Keep the exports checked in so builds can use them on either platform. MyGo packages the application icons, and Go embeds the runtime artwork through explicit paths and platform-specific files.

### Applying the brand

- Start from the shared panel and use each window's surface ladder to separate controls from content.
- Use the speech-bubble S as the only brand ornament. Do not add a wordmark or a second decorative icon inside app chrome.
- Give the accent one job per surface: brand mark, selected/detected state, or focus. Never tint a whole region with it.
- Use shared control icons in place of emoji or third-party service marks.
- Ship light and dark from the same token names, not two hand-tuned palettes.

## Shared tokens

The selected app theme controls the bubble, settings, history and dictionary preview. The default follows the OS color scheme. Shared runtime values live in [design tokens](internal/design/tokens.go). Native palettes convert these CSS-compatible colors with `ui.Hex`, while native window options and the MDict stylesheet use the strings directly. Change a shared value in the token definition so all consumers receive it.

| Token | Used by |
|---|---|
| `AppPanel`, `AppText` | Settings, history and status overlays |
| `Accent`, `AccentText`, `OnAccent` | Brand mark, focus and selected states, accent button labels |
| `Success`, `Error` | Service and translation feedback |
| `SelectionLight`, `SelectionDark` | Text selection, with a shared opacity for settings and history |
| `BubbleRadius`, `BubbleCardRadius` | Bubble window and its result cards |
| `CardRadius`, `IconButtonRadius` | Settings cards, status overlay and compact icon buttons |
| `IconButtonSize`, `ActionIconSize` | Compact copy, speech and related actions in bubble and history |

## Bubble surface

Operate. The translation bubble is a frameless desktop panel where the editable source sits directly on the clean panel canvas above an inline language/action bar and hairline divider. The window and its native view share `BubblePanel`. Result cards use `BubbleCard`, and the MDict page and its WebView share `MDictPreview`. In dark mode the preview uses the same background as the card. In light mode the preview has a white page inside the soft-tinted card. Bubble-specific controls and text colors are defined in the [bubble palette](internal/ui/bubble/view.go).

## Settings surface

The settings window adds a navigation rail, a two-column master-detail view for translation services, and recessed fields. The [settings palette](internal/ui/settings/palette.go) owns the colors specific to those surfaces, including the rail, selected list row, modal dialog, field, order badge and warning states. Its primary buttons use the light accent text color and the dark accent color for their backgrounds.

The 164 DIP settings sidebar groups text-only links under “翻译”, “取词与识别” and “应用”. New windows open on “翻译偏好” unless a specific page was requested. Muted headings separate the groups, and a blue marker identifies the current page.

“通用” groups app preferences, history and backups. “翻译偏好” covers target language, global translation instructions, result presentation. “划词辅助” manages the selection toolbar, app filters and clipboard protection. “翻译服务” owns service order and per-service configuration. “文字识别” selects the shared engine for both screenshot actions and manages online OCR accounts. “语音合成” uses the same service rows for system and online speech, with separate preview and edit actions, per-language voices, speed and fallback preferences. “快捷键” manages bindings. “文本与复制” groups translation preprocessing and copy formats. The single-column pages remember their own scroll positions while the window is open.

Settings and dialogs share the [text button](internal/ui/shared/button.go). Keep selectors, segmented controls and switch rows in the settings package. A switch row accepts clicks across its label and description while the native switch owns keyboard focus. Keep Chinese hints short, using commas between related clauses and omitting final periods.

Settings pages use 24 DIP top and side insets. Page titles are 18 DIP and section titles are 16 DIP, both semibold. Optional 12 DIP descriptions sit 4 DIP below their title. Page blocks are spaced 16 DIP apart, with 8 DIP between a section heading and its content. Use spacing rather than a rule below the page header.

In “语音合成”, “试听语言” sets the sample for all service rows while Settings is open. Each row previews its saved voice and the shared speed without activating the service. “服务配置” and “音色设置” share a fixed-height scrolling area so the tabs and footer stay in place. The voice editor shows the default and only the languages added by the user. A missing required voice ID leaves the play button visible but disabled. Users can preview a complete draft before saving. “添加语言” opens the new row’s voice menu or focuses its manual ID field. Each menu lists voices without displaying the sample sentence. A check identifies the draft choice and a stop button identifies the playing voice. Previewing leaves the draft untouched. “使用默认音色” removes only the current language’s override when saved.

The left service list has a fixed width, and the detail pane fills the remaining space. “已启用” follows translation order with numbered drag handles. An enabled service that needs repair keeps its switch so users can turn it off. Disabled accounts that need an address or credentials appear under “待配置” without an enable switch. Ready services appear under “可启用”.

The `+` action opens “添加翻译服务” for built-in services and repeatable OpenAI-compatible instances. The `−` action resets a built-in configuration or deletes a custom instance. The separate “添加在线识别服务” dialog tests OCR drafts with a bundled image. Saving a new OCR service leaves engine selection unchanged.

The service list shows the saved mode next to the name for non-translation modes. Configured AI services summarize the model, host and credential status above the mode selector. “编辑连接” expands the fields. Service-specific translation instructions take precedence over the global instructions managed in “翻译偏好”.

The right detail pane holds a draft for the selected service's configuration fields. “保存配置” applies the draft, “放弃更改” restores saved values, and “测试连接” uses the saved configuration when the draft is clean. Selecting another service retains pending edits and flags the previous row with an unsaved hint. Undoing a staged credential removal restores any replacement value already entered in the draft. Removing a required credential from an enabled service shows the effect before saving. Previously saved credentials are never displayed.

Switching tabs keeps service and global instruction drafts in memory without a prompt or an implicit save. Inactive tabs with pending edits show “未保存”. Both instruction editors stay five lines tall and scroll internally.

Restoring a backup requires saving or discarding pending edits first. Leaving the add-service form silently drops only its own draft. Closing Settings silently discards all unsubmitted drafts. Submitted saves continue across navigation and closing. If a write fails while the window stays open, the draft remains available for retry.

## History surface

History shares the settings window's base panel, primary text, accent and feedback colors. The [history palette](internal/ui/history/view.go) defines the list rail, search field, selected row and search-match highlight. History results use the default reading size and their own line height for the details pane. The provider menu and the general settings dropdowns share the [floating menu frame](internal/ui/shared/popup.go).

## Type and shape

- The reading size defaults to 14 DIP and ranges from 12 to 24 DIP. The composer text and its placeholder use the selected size at 1.5 line height, and translation results use it at 1.65. Dictionary text scales with the same setting.
- The text-only overlay shares the reading size and reflows within its bounded window. Its line height scales from 23 DIP at the default size. With the bubble or overlay focused, hold Command on macOS or Ctrl on Windows. Press `+` or `=` to increase the saved size by 1 DIP, and `-` to decrease it by 1 DIP.
- Elevation: one soft panel shadow; cards use the surface ladder instead of borders.
- Compact action icons use the host palette for default and hover colors.

## Components

- **Top bar**: speech-bubble S mark at the left, with settings, pin, and close at the right in that order. The source edit hint appears here when no contextual status is shown. Pinned bubbles drag by the whole bar.
- **Composer**: borderless source textarea directly on the panel canvas, starting at one line and growing to 112 DIP, capped further at 18% of the bubble height on short work areas, then scrolling internally. Directly beneath it sits a quiet panel-level control bar with native language menus and inline swap button on the left, and source actions on the right. With nonblank text, speak, copy, and clear stay visible beside a round blue submit button. After submission, a muted circular arrow replaces the submit icon for retranslation. Editing the text brings back the submit button. Whitespace alone shows only clear. An empty composer hides these actions. Screen OCR opens recognized text as a draft in the same composer, while Screenshot Translation submits it automatically. When automatic detection resolves the source, the source trigger displays `自动 · <language>` with the detected language in `AccentText`. When automatic target resolves, the target trigger displays `自动 · <language>` while keeping the automatic option checked in its menu. Contextual status appears below the controls so it can change without moving the editor. A `1 DIP` hairline divider separates this source canvas from the soft-tinted result cards below.
- **Result cards**: unified soft-tinted cards with `BubbleCardRadius`, quiet service label and collapse chevron (down expanded, left collapsed) at top, full-height translation text with no card scrollbar, and a compact left-aligned tools row with speak/copy/replace icons followed by a subtle vertical divider and naming-style chips.
- **Overflow and placement.** Position the bubble and fit its first result beside the selection where there is room. Once that result is visible, keep the top edge fixed and grow toward the bottom of the work area. The bubble is capped at 760 DIPs and stays within the display's 12 DIP margins. The header stays fixed while the composer and results scroll below it. Content and composer scrollbar gutters stay reserved, and the thumbs fade after `ScrollbarDelay`. Pinned windows retain their dragged position.
- **States**: skeleton lines until the first text arrives; streamed translations show cumulative text with a quiet “生成中” label in the title strip. Copy, speech, and naming formats become available only after successful completion. Interrupted translations retain their text with an incomplete notice and retry action. Red text plus retry for errors; empty composer hides the cards; focus rings use the accent.

## Screenshot overlay

- Native MyGo `ui`, with one full-display overlay per usable display snapshot. `SnipVeil` covers the frozen desktop preview during selection.
- The crosshair cursor accompanies a selection outlined with `SnipBorder` and tinted with `SnipFill`. The rounded size badge uses `AccentLight` and `SnipLabelText`, explicitly labels DIPs, and stays within the screen.
- Selection borders and size labels use the same colors in light and dark appearance; no instruction pill is shown.
- Minimum region is 8×8 DIPs. Esc, right-click and pointer-capture loss cancel; gestures do not continue across displays.
- Image Translation keeps the screenshot overlay open after selection. Dragging a handle or moving the crop restarts recognition on release. The persistent toolbar contains language menus, original/translation/compare, text and image copy, open in bubble, pin, save and cancel. Recognition and translation status replace the view switch without moving the actions. Only failures offer retry.
- Compare favors vertical placement for wide crops and horizontal placement for tall ones. Preserve the selection anchor when space permits and fit both previews together otherwise. Hold Space for the original. Copy follows the selected view and defaults to translation in Compare. Pin and Save always use the translated image. A pin is an ordinary static image.
- Retain OCR line and fragment positions independently of translated text. Erase only the original fragments. Infer a common type size for nearby peers, keep centered buttons and right-aligned columns anchored, and share clear space between adjacent labels before shrinking them. Bound text by visible controls and artwork, including artwork beside shorter paragraph lines.
- In divided tables, use repeated column edges across alternating row colors. Use the lower median OCR height in each column to cap oversized text. Preserve centered controls and keep smaller cells at their original size so long translations can still fit.
- Anchor standalone body paragraphs at the top and estimate their type size from the distance between source lines. When a multiline translation leaves large gaps, increase type size and line spacing within the original area. Preserve row centers in lists wherever the text fits, keeping markers outside the text column. Keep sentences flowing within a paragraph, favor CJK punctuation near the right margin for wrapping and balance unusually short last lines.
- Consecutive list items and aligned single rows on a clean background share a font size and wrap within their combined area. Adjacent multiline paragraphs retain their own top edges and line spacing. Wrap list text under the first word when the marker and indentation fit. Keep headings and short controls anchored. Preserve dividers and icons between rows. Individual translations may use nearby clean space, wrap and shrink within a readability limit. Underline the original if the translation still cannot fit. Only underlined text shows a hint with its full translation after 250 ms of hover. Position hints near the underlined text and keep them transparent to input.
- A blue sweep runs only while recognition or translation is pending (1.8 s travel, 350 ms rest, 150 ms fade). Reduced motion uses a static veil. Comparison text, the sweep and window controls never enter exported pixels.

## Motion

150 ms state transitions only: hover, collapse, badge/state changes, and a subtle fade-in on newly appended translation text. Previously displayed text stays still; streaming never adds an artificial typing delay. Shimmer runs only while loading. OCR uses three muted dots beside “正在识别文字…” with a one-second opacity cycle; they stop when hidden and disappear on completion, failure or cancellation. The system’s reduced-motion preference keeps the dots static, disables reveal and shimmer animations and reduces transitions.

## macOS behavior

The menu bar uses a monochrome template silhouette with transparent padding. The app remains Accessory with no Dock icon. Selection and Screenshot Translation results use inactive presentation. Screen OCR drafts, manual input and settings request keyboard focus. Background results never activate an application or move Spaces.

Workspace changes dismiss transient sessions and hide fixed bubbles with independent work retained. Menu actions identify fixed bubbles by number and restore existing content. Permission failures explain Accessibility or screen recording and offer recovery through the system-permissions menu.

All layout dimensions above are logical units. macOS display-local capture points become physical pixels at the capture boundary; Windows resolves overlay-local DIPs through its HWND. Desktop acceptance covers work areas, menu bars, negative display coordinates, and native focus; the regression checklist is in `e2e/macos.md`.
