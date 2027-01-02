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
- 纯 Go 原生界面：全栈 `CGO_ENABLED=0` 构建，无需捆绑浏览器运行时，仅在查看导入的 MDict 词条时按需调用系统 WebView（Windows 为 WebView2）；macOS 无 Dock 图标、菜单栏常驻，简约翻译和划词工具栏保留原应用的键盘焦点。
- 无感划词，守护剪贴板：优先通过系统无障碍接口（Windows UIA / macOS AX）读取选中文字，需要模拟复制或粘贴时会尝试备份并还原剪贴板。在「设置 → 划词辅助」中开启「保护剪贴板」后，若无法备份，Sotto 会取消需要使用剪贴板的取词或替换操作。默认关闭，备份失败时剪贴板可能保留原文或译文。
- 截图 OCR 默认在本机运行，macOS 使用 Apple Vision，Windows 使用内置的 PP-OCR。若 PP-OCR 启动失败，会自动切换到 Windows OCR，也可在「设置 → 文字识别」中直接选择 Windows OCR。
- 可在「设置 → 文字识别」中添加 OpenAI 兼容视觉模型、百度 OCR、腾讯云 OCR 或火山引擎 OCR，凭证与翻译服务分开保存。
- 测试在线识别服务时仅发送内置示例图。选中服务后，截图识字、截图翻译和图片翻译会将选区图片发送给该服务，调整图片翻译选区后会重新发送，可能产生费用。
- 朗读默认使用系统语音，在「设置 → 取词与识别 → 语音合成」可调整语速、按语言指定音色，或点击「添加服务」选择微软 Azure、火山引擎（豆包语音）、有道智云、硅基流动、OpenAI 兼容接口或已安装的语音插件。
- Azure 和有道可自动匹配语言，Azure 可用资源区域和密钥获取音色。豆包使用新版 API Key 和资源 ID，硅基流动预填 CosyVoice2 模型和音色。OpenAI 兼容服务需填写 Base URL、模型和音色，Sotto 会追加 `/audio/speech` 并请求 MP3 音频。
- 在线试听仅发送内置例句，选中在线服务后，划词、气泡和历史记录中点击朗读的文本会发给该服务，可能产生费用。词典自带的发音仍使用原录音。
- 编辑已有的文字识别或语音合成服务时，更改地址会保留选中状态，凭证留空则沿用已保存的值。测试识别、获取音色和试听会直接使用草稿地址，请先核对地址和凭证。
- 如需移除已保存的凭证，点击「清除」，保存前可「撤销清除」。测试和试听会立即停用该凭证，保存后才会从系统密钥环中删除。清除选填凭证会保持选中，清除当前服务的必填凭证会切回本机识别或系统语音。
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
| AI 大模型 | OpenAI 兼容接口、硅基流动 (SiliconFlow)、智谱 AI (Zhipu) | 支持流式输出、自定义模型名和翻译指令，OpenAI 兼容接口可指定 Base URL，本机回环地址可留空 API Key |
| 专业机翻 API | DeepL (Free / Pro)、火山引擎、百度翻译、腾讯云 TMT、网易有道、微软 Azure、阿里云翻译、彩云小译、小牛翻译 | 按需填写自有密钥，稳定高速对照 |
| 自建或第三方接口 | DeepLX | 接口地址必填，Token 选填 |

### 自动翻译，按需总结

在「设置 → 翻译服务」中，新服务默认自动执行，你可以保留 Google 翻译的默认设置，把一个 AI 服务设为「总结」并关闭「自动执行」。划词后先看译文，需要摘要时再点击完整气泡里对应卡片上的「执行」。

完整模式自动跳过明确不支持当前翻译方向的服务，手动执行时会提示原因。简约模式按顺序选择可用的自动翻译服务，跳过手动执行的服务、离线词典和非翻译模式。若服务明确不支持当前翻译方向且尚未返回译文，简约模式会尝试下一家。

### AI 处理模式与提示词

支持的 AI 服务可分别选择**翻译**（默认）、**润色**、**总结**或**自定义**。润色会保留原文语言，总结默认使用原文语言，也可以在补充指令中指定输出语言。

自定义模式可使用内置模板，也可以直接写提示词，例如 `将以下内容从 {{source}} 翻译成 {{target}}，保留代码块：{{text}}`。

`{{source}}` 代表源语言（自动检测时为 `auto`），`{{target}}` 代表目标语言，`{{text}}` 代表原文。省略 `{{text}}` 时，Sotto 会将原文作为单独的用户消息发送。

> 润色、总结和自定义模式会发送完整原文。提示词会随设置备份，请勿写入密钥。

## 插件

在「设置 → 插件」导入本地 `.sottoplugin` 或兼容的 `.bobplugin`，确认网络地址后，在「翻译服务」「文字识别」或「语音合成」中配置并启用。请只安装可信插件，插件可以读取交给它的文本、截图和服务凭证。备份会保留服务配置，插件包和本机授权需要单独处理。

参阅[插件安装与开发指南](docs/plugins.md)，了解网络权限和 [Bob 插件兼容范围](docs/plugins.md#bob-兼容范围)。

## 快捷键与上手

在「设置 → 快捷键」中可单独修改或清除全局快捷键。

| 功能 | Windows 默认 | macOS 默认 | 作用 |
| :--- | :--- | :--- | :--- |
| 翻译面板 | `Ctrl + Alt + A` | `⌥ Option + A` | 呼出 / 关闭输入气泡，`Enter` 翻译、`Shift + Enter` 换行 |
| 截图翻译 | `Ctrl + Alt + S` | `⌥ Option + S` | 框选屏幕任意区域，识别文字并即时翻译 |
| 划词翻译 | `Ctrl + Alt + D` | `⌥ Option + D` | 直接读取当前选中的文本，在光标旁弹出结果 |
| 图片翻译 | 未绑定 | 未绑定 | 在截图原位置显示译文，支持对照、复制和保存 |
| 翻译并替换 | 未绑定 | 未绑定 | 在可编辑区域选中文字，按下快捷键即可用译文直接替换原文 |
| 简约翻译模式 | `Ctrl + Alt + F` | `⌥ Option + F` | 在“完整气泡”与“纯译文浮窗”间切换后续划词/截图的呈现形态 |
| 翻译历史 | `Ctrl + Alt + H` | `⌥ Option + H` | 打开 / 关闭「翻译历史」，支持检索、复制和换源翻译 |
| 截图 | 未绑定 | 未绑定 | 截取区域或窗口，可标注、复制、保存或贴图 |
| 贴图 | 未绑定 | 未绑定 | 截图时将选区置顶，平时将剪贴板中的图片置顶 |
| 截图识字 | 未绑定 | 未绑定 | 框选区域提取文字，不自动翻译，可复制原文或按 `Enter` 翻译 |

在完整气泡中按 `Ctrl + Enter`（Windows）或 `⌘ + Enter`（macOS），即可按服务顺序复制第一条已完成的译文，复制成功后气泡自动关闭。快捷键会跳过词典、润色、总结和自定义提示词的结果。修改原文后，请先按 `Enter` 重新翻译。

用快捷键划词翻译或截图翻译时，完整气泡会接收键盘操作，按 `Esc` 可直接关闭。通过划词工具栏、PopClip 或 SnipDo 翻译时，键盘焦点留在原应用。

在截图识字的原文框中，按 `Ctrl/Cmd + C` 复制选中文字，未选中时复制全部原文。提交翻译前，按 `Ctrl/Cmd + Enter` 复制全部原文并关闭气泡，提交后同一快捷键复制译文。

### 截图与贴图

从托盘菜单选择「截图」，拖动框选区域，或单击选中窗口。每次截图限一块屏幕。

- 选中工具后可以连续标注，再次点击高亮的工具即可退出，之后拖动选区内的空白处可以移动选区。
- 拖动**标注**可移动位置，拖动控制点可调整图形，双击文字可重新编辑。「马赛克」支持细、中、粗三档画笔，每一笔都能单独撤销。
- 按 `Enter` **复制**图片，按 `Ctrl/Cmd + S` **保存**为 PNG，按 `Esc` 取消截图。
- 点击工具栏的「**贴图**」将选区置顶。拖动贴图调整位置，用滚轮缩放，双击恢复原大小。右键可调节不透明度或开启鼠标穿透。要恢复所有贴图的鼠标操作，在托盘菜单中选择「关闭鼠标穿透」。
- 点击截图工具栏的「**图片翻译**」，即可在选区内查看译文。按住 `空格` 查看原图，点击「对照」同时查看原图和译图。贴图和保存始终使用译图。

普通截图在本地处理，只有选择「识字」「翻译」或「图片翻译」时，才会将标注后的选区交给当前 OCR 引擎。

### 划词与翻译浮窗

- 翻译并替换时请先选中文字。等待期间切窗、输入或重新划词会取消写回；无法确认原选区时，可从结果浮窗复制译文。仅显示划词工具栏不会模拟复制，原生接口读不到选区时会在点击需要文字的操作后再尝试取词。
- 划词辅助：在「设置 → 划词辅助」中开启「划词后显示工具栏」，可拖动调整操作顺序。默认启用翻译和翻译并替换，还可开启朗读、复制和粘贴。复制和粘贴使用原应用的快捷键，明确只读的选区会隐藏替换和粘贴操作，部分编辑器无法确认可编辑性时仍会显示。可按应用排除或仅在指定应用中启用工具栏，也可右键工具栏停用当前应用的自动划词，手动快捷键仍然可用。
- 气泡窗口：失焦自动收起，点击右上角图钉可钉住常驻；按 `Esc` 关闭。
- 简约浮窗：按住任意位置拖拽，长文内部滚动，按 `Esc` 或鼠标右键关闭，也可在设置中开启失焦自动隐藏。

### SnipDo / PopClip 划词翻译

1. 从 [发布页](https://github.com/doyuli/sotto/releases/latest) 下载 SnipDo（Windows）的 `Sotto.pbar` 或 PopClip（macOS）的 `Sotto.popclipextz`，双击安装并启用。
2. 选中文字，点击工具栏中的 **Sotto**，应用会自动启动并按当前设置显示气泡或简约浮窗。扩展不支持替换原文。

若工具栏重叠，可在「设置 → 划词辅助」中关闭「划词后显示工具栏」。

## 设置备份与恢复

在「设置 → 通用 → 设置备份」中，可选择要备份或恢复的应用偏好、翻译服务、文字识别和语音合成设置。

备份默认不含系统密钥环中的凭证，勾选「包含服务凭证」后需设置密码加密整个文件。**接口地址和提示词会随设置保存**，写在其中的密钥会出现在本机配置和未加密的备份中，分享前请检查。

恢复时，应用偏好以备份为准，服务按 ID 合并，优先保留配置完整的一方。遇到冲突时，可选择保留本机服务或一并覆盖服务配置和凭证。选择覆盖时，Sotto 会清除该服务在备份中缺少的本机凭证。恢复后可在「翻译服务」的「待配置」分组中补全缺失的凭证。

在 Windows 和 macOS 之间恢复语音合成设置时，Sotto 会保留本机系统音色，在线音色随对应服务一起恢复。若所选服务缺少必要凭证或插件，朗读会切回系统语音。

Sotto 仅在本机保留最近一次恢复前的加密备份，选择「还原自动备份」会一并还原应用偏好、翻译服务、文字识别、语音合成设置及相关凭证，覆盖此后的更改。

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
2. 划词翻译需要「辅助功能 (Accessibility)」权限，截图需要「屏幕录制 (Screen Recording)」权限。

</details>

## 本地开发与构建

用 JavaScript 接入翻译、OCR 或语音合成服务，无需编译 Sotto。可以按[插件开发指南](docs/plugins.md#开发第一个插件)打包第一个离线插件，也可以从[流式翻译示例](examples/plugins/translate)、[OCR 示例](examples/plugins/ocr) 或 [ElevenLabs 语音示例](examples/plugins/elevenlabs) 开始改写。

向 Sotto 添加内置服务，请参阅 [Provider 开发指南](docs/services.md)，了解如何声明配置和凭证、注册服务及编写测试。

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
