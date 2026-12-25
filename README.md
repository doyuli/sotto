<p align="center">
  <img src="resources/icons/app/app-icon.png" width="88" height="88" alt="Sotto logo">
</p>

<h1 align="center">Sotto</h1>

<p align="center">
  <strong>划词、截图、多引擎同屏对比——为 Windows 与 macOS 打造的轻量桌面翻译助手</strong>
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="README_EN.md">English</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Windows%2010%2B%20%7C%20macOS%2014%2B-blue" alt="Platform">
  <img src="https://img.shields.io/badge/Pure%20Go-Native%20UI-00ADD8" alt="Pure Go Native">
  <img src="https://img.shields.io/badge/Privacy-Zero%20Telemetry-success" alt="Zero Telemetry">
  <img src="https://img.shields.io/badge/License-GPL--3.0-lightgrey" alt="License">
</p>

<p align="center">
  无感划词 · 本地离线 OCR · 多引擎流式对比 · 简约无打扰浮窗 · 开发者命名转换
</p>

<p align="center">
  <img src="docs/images/modes-preview.png" width="100%" alt="Sotto 气泡模式与简约翻译模式预览">
</p>

## 核心亮点

### 1. 双重形态：深度对照，或安静阅读
- 完整气泡模式：同时查看多个服务的流式结果，也可按需执行单个服务，支持折叠、重试、固定气泡、朗读和一键用译文替换选中文本。
- 简约翻译模式：划词或截图直接在目标旁浮现纯译文浮窗，支持多个结果独立并存、自由拖拽与平滑滚动，阅读外文文档或对照数据时零干扰；输入快捷键随时仍可呼出完整气泡。

### 2. 为代码与高频读写打磨的细节
- 截图识字：框选屏幕区域即可提取文字，默认在本机识别，直接在气泡中校对、复制，全程无需调用翻译服务。
- 一键生成变量名：英文释义可直接复制为 `camelCase`、`PascalCase`、`snake_case`、`CONSTANT_CASE`、`kebab-case` 五种编程命名格式。
- 智能文本预处理：在「设置 → 文本与复制」中按需开启自动拆分驼峰/下划线标识符、剥离代码注释与 Markdown 符号、自动合并 PDF/文档断行，告别手动整理文本。
- 按原文或译文搜索本地历史，方向键选中记录，回车复制首条译文，也支持朗读和换源翻译。

### 3. 原生轻量，隐私从不妥协
- 纯 Go 原生界面：全栈 `CGO_ENABLED=0` 构建，无需捆绑浏览器运行时，仅在查看导入的 MDict 词条时按需调用系统 WebView（Windows 为 WebView2）；macOS 无 Dock 图标、菜单栏常驻，译文浮窗默认不抢占当前窗口焦点，失焦即收。
- 无感划词，守护剪贴板：优先通过系统无障碍接口（Windows UIA / macOS AX）读取选中文字，需要模拟复制或粘贴时会尝试备份并还原剪贴板。在「设置 → 划词辅助」中开启「保护剪贴板」后，若无法备份，Sotto 会取消需要使用剪贴板的取词或替换操作。默认关闭，备份失败时剪贴板可能保留原文或译文。
- 截图 OCR 默认在本机运行，macOS 使用 Apple Vision，Windows 使用内置的 PP-OCR。若 PP-OCR 启动失败，会自动切换到 Windows OCR，也可在「设置 → 文字识别」中直接选择 Windows OCR。
- 可在「设置 → 文字识别」中添加 OpenAI 兼容视觉模型、百度 OCR、腾讯云 OCR 或火山引擎 OCR，凭证与翻译服务分开保存。
- 测试在线识别服务时仅发送内置示例图。选中服务后，截图识字和截图翻译会将确认框选的图片发送给该服务，可能产生费用。修改正在使用的视觉模型地址后，Sotto 会切回本机识别，请按需重新填写凭证并选中该服务。
- 内置离线英汉词典可秒查单英文词的音标与释义，也支持在「设置 → 翻译服务 → 词典」导入本地 MDX/MDD 词典，离线展示原版排版与配套音频。
- 零遥测与系统级密钥托管：无任何埋点上报，在凭证字段中填写的密钥保存在 Windows 凭据管理器或 macOS 钥匙串中。

<p align="center">
  <img src="docs/images/dictionary-history-preview.png" width="100%" alt="Sotto 词典查词与本地翻译历史预览">
</p>

## 翻译引擎与能力

可在「设置」中一键开关任意引擎、拖拽排序卡片，或配置自定义大模型接口：

| 分类 | 支持服务 | 亮点说明 |
| :--- | :--- | :--- |
| 无需单独填写密钥 | 离线词典、有道查词与翻译、Bilibili (Index)、Google 翻译、Magpie | 离线词典（内置 + 导入 MDX/MDD）免网可查，在线查词支持英/美音发音与双语例句；使用 Magpie 前请先启动本机网关 |
| AI 大模型 | OpenAI 兼容接口、硅基流动 (SiliconFlow)、智谱 AI (Zhipu) | 支持流式输出、自定义模型名和翻译指令，OpenAI 兼容接口可指定 Base URL |
| 专业机翻 API | DeepL (Free / Pro)、火山引擎、百度翻译、腾讯云 TMT、网易有道、微软 Azure | 按需填写自有密钥，稳定高速对照 |
| 自建或第三方接口 | DeepLX | 接口地址必填，Token 选填 |

### 自动翻译，按需总结

在「设置 → 翻译服务」中，新服务默认自动执行，你可以保留 Google 翻译的默认设置，把一个 AI 服务设为「总结」并关闭「自动执行」。划词后先看译文，需要摘要时再点击完整气泡里对应卡片上的「执行」。

简约模式只使用第一个可用的自动翻译服务，跳过手动执行的服务、离线词典和非翻译模式。

### AI 处理模式与提示词

支持的 AI 服务可分别选择**翻译**（默认）、**润色**、**总结**或**自定义**。润色会保留原文语言，总结默认使用原文语言，也可以在补充指令中指定输出语言。

自定义模式可使用内置模板，也可以直接写提示词，例如 `将以下内容从 {{source}} 翻译成 {{target}}，保留代码块：{{text}}`。

`{{source}}` 代表源语言（自动检测时为 `auto`），`{{target}}` 代表目标语言，`{{text}}` 代表原文。省略 `{{text}}` 时，Sotto 会将原文作为单独的用户消息发送。

> 润色、总结和自定义模式会发送完整原文。提示词会随设置备份，请勿写入密钥。

## 快捷键与上手

每个全局快捷键都可以在「设置 → 快捷键」中单独设置或清除，「翻译并替换」「截图识字」「截图」和「贴图」默认未绑定，也可以从托盘启动截图，再点击截图工具栏的「贴图」。

| 功能 | Windows 默认 | macOS 默认 | 作用 |
| :--- | :--- | :--- | :--- |
| 翻译面板 | `Ctrl + Alt + A` | `⌥ Option + A` | 呼出 / 关闭输入气泡，`Enter` 翻译、`Shift + Enter` 换行 |
| 截图 | 未绑定 | 未绑定 | 框选或单击窗口，标注后复制、保存 PNG、贴图、识字或翻译 |
| 贴图 | 未绑定 | 未绑定 | 框选后贴出当前截图，平时贴出剪贴板图片 |
| 截图翻译 | `Ctrl + Alt + S` | `⌥ Option + S` | 框选屏幕任意区域，识别文字并即时翻译 |
| 划词翻译 | `Ctrl + Alt + D` | `⌥ Option + D` | 直接读取当前选中的文本，在光标旁弹出结果 |
| 翻译并替换 | 未绑定 | 未绑定 | 在可编辑区域选中文字，按下快捷键即可用译文直接替换原文 |
| 截图识字 | 未绑定 | 未绑定 | 框选后按 `Enter` 复制并关闭气泡，点击「复制原文」则保留气泡 |
| 简约翻译模式 | `Ctrl + Alt + F` | `⌥ Option + F` | 在“完整气泡”与“纯译文浮窗”间切换后续划词/截图的呈现形态 |
| 翻译历史 | `Ctrl + Alt + H` | `⌥ Option + H` | 打开 / 关闭「翻译历史」，支持检索、复制和换源翻译 |

- 可将截图和贴图分别绑定到 `F1` 和 `F3`。截图时按 `C` 复制光标处的十六进制颜色，框选后用方向键逐像素移动选区或选中的标注，按住 `Shift` 再按方向键调整右边或下边。选择工具可移动标注，按 `Delete` 删除，按 `Ctrl/Cmd + Z` 撤销。
- 按 `Ctrl/Cmd + A` 选中当前屏幕，按住空格暂时隐藏工具栏。画好图形或确认文字后，可直接拖动其他标注或双击文字进行编辑。选中标注时，工具栏会高亮对应工具并显示当前样式，单击空白处恢复「选择」。画笔、马赛克和模糊支持连续绘制。
- 选中图形后可调整颜色和粗细，直接拖动轮廓可移动位置，拖动方形控制点可调整矩形和椭圆的大小，或移动直线和箭头的端点。按住 `Shift` 拖动角点可调整为正方形或正圆，拖动端点可锁定角度。
- 选择「文字」后，单击选区直接输入，可随时调整颜色和字号。按 `Shift + Enter` 换行，按 `Enter` 确认，按 `Esc` 放弃本次编辑。直接拖动已有文字可调整位置，双击可重新编辑。
- 选择「马赛克」或「模糊」后，单击点涂或按住鼠标拖动涂抹，圆形光标显示笔刷大小，每一笔都可单独撤销、移动或删除。
- 双击选区空白处或按 `Enter` 复制图片，按 `Ctrl/Cmd + S` 保存，右键或 `Esc` 取消。普通截图在本地处理，选择「识字」或「翻译」后才会将标注后的选区交给当前 OCR 引擎。
- 拖动贴图可移动位置，滚轮或 `+` / `-` 缩放，双击或按 `0` 恢复初始大小，按住 `Ctrl` 或 `⌘` 滚动微调不透明度。右键菜单可查看当前不透明度、选择预设值、调整大小、复制或保存原图。开启鼠标穿透后，在托盘菜单中点击「关闭鼠标穿透」即可恢复所有贴图的鼠标操作。
- 翻译并替换时请先选中文字。等待期间切窗、输入或重新划词会取消写回；无法确认原选区时，可从结果浮窗复制译文。仅显示划词工具栏不会模拟复制，原生接口读不到选区时会在点击需要文字的操作后再尝试取词。
- 划词辅助：在「设置 → 划词辅助」中开启「划词后显示工具栏」，可拖动调整操作顺序。默认启用翻译和翻译并替换，还可开启朗读、复制和粘贴。复制和粘贴使用原应用的快捷键，明确只读的选区会隐藏替换和粘贴操作，部分编辑器无法确认可编辑性时仍会显示。可按应用排除或仅在指定应用中启用工具栏，也可右键工具栏停用当前应用的自动划词，手动快捷键仍然可用。
- 气泡窗口：失焦自动收起，点击右上角图钉可钉住常驻；按 `Esc` 关闭。
- 简约浮窗：按住任意位置拖拽，长文内部滚动，按 `Esc` 或鼠标右键关闭，也可在设置中开启失焦自动隐藏。

### SnipDo / PopClip 划词翻译

1. 从 [发布页](https://github.com/doyuli/sotto/releases/latest) 下载 SnipDo（Windows）的 `Sotto.pbar` 或 PopClip（macOS）的 `Sotto.popclipextz`，双击安装并启用。
2. 选中文字，点击工具栏中的 **Sotto**，应用会自动启动并按当前设置显示气泡或简约浮窗。扩展不支持替换原文。

若工具栏重叠，可在「设置 → 划词辅助」中关闭「划词后显示工具栏」。

## 设置备份与恢复

在「设置 → 通用 → 设置备份」中，可选择要备份或恢复的应用偏好、翻译服务和文字识别设置。

备份默认不含系统密钥环中的凭证，勾选「包含服务凭证」后需设置密码加密整个文件。**接口地址和提示词会随设置保存**，写在其中的密钥会出现在本机配置和未加密的备份中，分享前请检查。

恢复时，应用偏好以备份为准，服务按 ID 合并，优先保留配置完整的一方。遇到冲突时，可选择保留本机服务或一并覆盖服务配置和凭证。选择覆盖时，Sotto 会清除该服务在备份中缺少的本机凭证。恢复后可在「翻译服务」的「待配置」分组中补全缺失的凭证。

Sotto 仅在本机保留最近一次恢复前的加密备份，选择「还原自动备份」会一并还原应用偏好、翻译服务、文字识别设置及相关凭证，覆盖此后的更改。

## 下载与安装

前往 [GitHub Releases](https://github.com/doyuli/sotto/releases/latest) 下载对应安装包：

| 系统 | 架构 | 安装包 |
| :--- | :--- | :--- |
| Windows 10 / 11 | x64 (`x86_64`) | `sotto-setup-<version>-amd64.exe` |
| Windows 10 / 11 | ARM64 (`arm64`) | `sotto-setup-<version>-arm64.exe` |
| macOS 14+ | Apple Silicon (`arm64`) | `sotto-<version>-arm64.dmg` |

<details>
<summary>macOS 首次启动指引（权限与安全性放行）</summary>

1. 安全性放行：当前 macOS 安装包采用 ad-hoc 签名，若拖入 `Applications` 后首次打开时被拦截，请前往「系统设置 → 隐私与安全性」点击“仍要打开”（详见 [Apple 官方说明](https://support.apple.com/zh-cn/102445)）。
2. 系统权限：划词翻译需要「辅助功能 (Accessibility)」权限；截图 OCR 需要「屏幕录制 (Screen Recording)」权限。

</details>

## 本地开发与构建

新增翻译或在线 OCR 服务，请参阅 [Provider 开发指南](docs/services.md)，了解如何声明配置和凭证、注册服务及编写测试。

需要 [Go](https://go.dev/) >= 1.27.3 与 [Bun](https://bun.sh/)：

```bash
bun install                 # 安装 MyGo CLI 工具链
bun run dev                 # 启动热重载桌面开发环境
CGO_ENABLED=0 go test ./... # 运行单元测试与 UI 回归用例
bunx mygo vet .             # 检查 MyGo 原生组件与生命周期规范
```

<details>
<summary>发布构建与端到端测试</summary>

```bash
bun run build:win   # 构建 Windows x64 / arm64 可执行文件、OCR 资源与 NSIS 安装包
bun run build:mac   # 构建 Apple Silicon .app 与 DMG（需在 macOS 下运行）
bun run build:extensions  # 打包两个划词扩展到 build/extensions（需要 sh 和 zip）
```

- 单独构建 Windows 单架构可使用 `bun run build:win:x64` 或 `bun run build:win:arm64`（附加 `-skip-installer` 可跳过安装包生成）；macOS 本地验证可用 `bun run build:mac -skip-dmg -skip-notarize`。
- 平台原生探针与桌面端到端验收请参阅 [e2e/README.md](e2e/README.md)。
- 其他工具可用 `--translate-stdin` 调用 Sotto，写入 UTF-8 文本（最多 18,000 个字符）后关闭标准输入，无需等待进程退出。

</details>

---

## 致谢

- [Easydict](https://github.com/tisfeng/Easydict)：为 Sotto 的设计交互与多服务对比体验提供了灵感与范式。
- [Mygo](https://mygo.egoist.dev/)：提供了轻量优雅的 Go 桌面 UI 应用框架支持。
- [LINUX DO](https://linux.do/)：社区为 Sotto 提供了支持。

---

## 开源许可

GPL-3.0-only，详见 [LICENSE](LICENSE)。
