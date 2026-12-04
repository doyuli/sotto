# Design

## Brand

Sotto is a quiet, precise desktop utility: it stays out of the way, shows the answer immediately, and makes comparison effortless. The reusable brand system is a neutral surface ladder with a single blue signal color, system UI type, soft 12–14 DIP corners, and one speech-bubble S mark.

- **Mark**: the app icon is an ink rounded tile holding a blue speech bubble and a white S; the in-app mark repeats that bubble and S at 20 DIP. It is the only decorative brand element; do not pair it with a wordmark inside the panel. Icon colors: ink `#1B2436`, blue `#4C7DF0`, S `#F7FAFF`; the in-app mark uses the accent for the bubble and the panel color for the S.
- **Color**: the blue accent belongs to the mark, the detected-language word, and focus rings. Everything else is a neutral: panel, recessed control, card title strip, card body. Never use flags, third-party service logos, or a browser-opening icon.
- **Type**: one system sans. The reading size defaults to 14 DIP. Labels use 13 DIP and metadata uses 12 DIP. Body line height is 1.55–1.65 for Chinese.
- **Shape**: panel 14 DIP, controls and cards 12 DIP, icon buttons 6 DIP. Elevation is one soft panel shadow; nested borders are not part of the language.
- **Icons**: 2 DIP stroke, 16 DIP in controls, muted by default, stronger on hover. No emoji substitute for an icon.
- **Voice**: direct Simplified Chinese; controls name their action; errors name the problem and the recovery.

### Applying the brand

- Start from the shared panel and use each window's surface ladder to separate controls from content.
- Use the speech-bubble S as the only brand ornament. Do not add a wordmark or a second decorative icon inside app chrome.
- Give the accent one job per surface: brand mark, selected/detected state, or focus. Never tint a whole region with it.
- Use 2 DIP stroke icons at 16 DIP; never substitute emoji or third-party service marks.
- Ship light and dark from the same token names, not two hand-tuned palettes.

## Shared tokens

The bubble and settings share these tokens and use the selected app theme. The default follows the OS color scheme. The native screenshot overlay uses the fixed palette below.

| Token | Light | Dark | Used by |
|---|---|---|---|
| `--panel` | `#ffffff` | `#222325` | bubble panel and top bar, settings window |
| `--control` | `#f1f1f1` | `#2c2d2f` | language bar, active navigation, secondary buttons |
| `--pill` | `#e7e7e7` | `#3a3b3d` | detected-language and service badges, usage track |
| `--hover` | `#e9e9e9` | `#3a3b3d` | hover backgrounds |
| `--fg` | `#202020` | `#f3f4f5` | primary text |
| `--accent` | `#2f7fe8` | `#7db4ff` | brand mark, focus rings, primary actions |
| `--accent-text` | `#1a5fae` | `#7db4ff` | detected-language text, active settings navigation |

## Bubble surface

Operate. The translation bubble is a frameless 480-DIP desktop panel with a recessed composer and language bar. The result card title strip is darker than its body in both schemes.

| Token | Light | Dark | Used by |
|---|---|---|---|
| `--composer` | `#f4f4f4` | `#303132` | composer block |
| `--card-head` | `#f1f1f1` | `#2c2d2f` | card title strip |
| `--card-body` | `#f6f6f6` | `#303132` | card body |
| `--muted` | `#5f5f5f` | `#a0a3a7` | secondary text, placeholder, secondary icons |
| `--clear` | `#c9c9c9` | `#55575b` | clear button |

## Settings surface

The settings window adds a navigation rail, grouped service rows, and recessed fields. These semantic tokens map to the native settings palette; they are not CSS variables.

| Token | Light | Dark | Used by |
|---|---|---|---|
| `--sidebar` | `#fbfcfd` | `#1a1b1d` | navigation rail |
| `--card` | `#ffffff` | `#26272a` | grouped rows and drawers |
| `--card-head` | `#f8f9fb` | `#2b2c30` | service title strip |
| `--field` | `#f4f5f7` | `#1e1f22` | inputs, quota well |
| `--muted` | `#6b6b6b` | `#a0a3a7` | secondary text and placeholder |
| `--badge-ink` | `#5c5c5c` | `#b4b7bb` | order-number text |
| `--success` | `#15803d` | `#4ade80` | connection-test success text |
| `--warning` | `#b45309` | `#fbbf24` | credential status and removal warnings |
| `--primary-bg` | `#1a5fae` | accent token | primary button background |
| `--on-accent` | `#ffffff` | `#0d1b2b` | label on an accent button |

Service rows share a surface and use thin dividers. “已启用” follows translation order and exposes numbered drag handles. “可启用” lists configured services before keyless ones. “待配置” offers configuration and shows when saved credentials are incomplete. Expanding a row gives its header a distinct surface in both themes.

Each service drawer has a draft for its configuration fields. “保存配置” applies the draft, “放弃更改” restores saved values, and “测试连接” uses the saved configuration when the draft is clean. Collapsing the drawer retains pending edits. Switching away from the translation services tab or closing Settings discards unsaved drafts. An explicit save already in progress continues. The collapsed row shows when it has an unsaved draft. Undoing a staged credential removal restores any replacement value already entered in the draft. Removing a required credential from an enabled service shows the effect before saving. Previously saved credentials are never displayed.

## Type and shape

- At the default reading size, the composer uses 14.5 DIP / 1.55 and cards use 14 DIP / 1.65. The reading size ranges from 12 to 24 DIP and scales the composer, results, and dictionary text together.
- The text-only overlay shares the reading size and reflows within its bounded window. Its line height scales from 23 DIP at the default size. With the bubble or overlay focused, hold Command on macOS or Ctrl on Windows. Press `+` or `=` to increase the saved size by 1 DIP, and `-` to decrease it by 1 DIP.
- Radii: bubble 14 DIP, composer/language bar/cards 12 DIP, icons 6 DIP.
- Elevation: one soft panel shadow; cards use the surface ladder instead of borders.
- Icons: 2 DIP stroke, 16 DIP in controls, muted by default, `--icon-strong` on hover.

## Components

- **Top bar**: speech-bubble S mark at the left; settings, pin, and close at the right, in that order. Pinned bubbles drag by the whole bar.
- **Composer**: textarea plus an inline row of speak, copy, detected-language badge, and clear. The textarea grows to 112 DIP, capped further at 18% of the bubble height on short work areas, then scrolls internally. The badge is hidden until a concrete language is known.
- **Language bar**: one control with source select, swap, target select. Carets are drawn; source supports automatic detection or a manual language. No flags.
- **Result cards**: deeper title strip, lighter body, collapse chevron (down expanded, left collapsed), full-height translation text with no card scrollbar, tools row with naming-style icons then speak/copy.
- **Overflow and placement.** Position the bubble and fit its first result beside the selection where there is room. Once that result is visible, keep the top edge fixed and grow toward the bottom of the work area. The bubble is capped at 760 DIPs and stays within the display's 12 DIP margins. The header stays fixed while the composer, language bar, and results scroll below it. Content and composer scrollbar gutters stay reserved, and the thumbs fade after 900 ms of scroll inactivity. Pinned windows retain their dragged position.
- **States**: skeleton lines until the first text arrives; streamed translations show cumulative text with a quiet “生成中” label in the title strip. Copy, speech, and naming formats become available only after successful completion. Interrupted translations retain their text with an incomplete notice and retry action. Red text plus retry for errors; empty composer hides the cards; focus rings use the accent.

## Screenshot overlay

- Native MyGo `ui`, with one full-display overlay per usable display snapshot. A dark `#10141c1a` veil (10% opacity) covers the frozen desktop preview during selection.
- Crosshair cursor and a 1-DIP `#4cc2ff` selection border; the selection interior has a light blue `#4cc2ff26` fill (15% opacity). The rounded size badge uses blue `#2f7fe8`, white 11-DIP text and explicitly labels DIPs; it stays within the screen.
- Selection borders and size labels use the same colors in light and dark appearance; no instruction pill is shown.
- Minimum region is 8×8 DIPs. Esc, right-click and pointer-capture loss cancel; gestures do not continue across displays. No desktop screenshot is painted in the overlay.

## Motion

150 ms state transitions only: hover, collapse, badge/state changes, and a subtle fade-in on newly appended translation text. Previously displayed text stays still; streaming never adds an artificial typing delay. Shimmer runs only while loading. OCR uses three muted dots beside “正在识别文字…” with a one-second opacity cycle; they stop when hidden and disappear on completion, failure or cancellation. The system’s reduced-motion preference keeps the dots static, disables reveal and shimmer animations and reduces transitions.

## macOS behavior

The menu bar uses a monochrome template silhouette with transparent padding. The app remains Accessory with no Dock icon. Passive selection/OCR results use inactive presentation; explicit input/settings actions request keyboard focus. Background results never activate an application or move Spaces.

Workspace changes dismiss transient sessions and hide fixed bubbles with independent work retained. Menu actions identify fixed bubbles by number and restore existing content. Permission failures explain Accessibility or screen recording and offer recovery through the system-permissions menu.

All layout dimensions above are logical units. macOS display-local capture points become physical pixels at the capture boundary; Windows resolves overlay-local DIPs through its HWND. Desktop acceptance covers work areas, menu bars, negative display coordinates, and native focus; the regression checklist is in `e2e/macos.md`.
