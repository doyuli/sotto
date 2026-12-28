# Sotto 插件安装与开发指南

插件可以为 Sotto 添加文本翻译、截图文字识别（OCR）和语音合成（TTS）中的一项或多项服务。Sotto 内置 MoeJS，运行插件无需安装 Node.js、Bun 或 npm，开发 JavaScript 插件也无需编译 Sotto。

- **使用插件** · [安装与管理](#安装与管理) · [网络权限](#网络权限) · [Bob 兼容范围](#bob-兼容范围)
- **编写插件** · [开发第一个插件](#开发第一个插件) · [接入在线服务](#接入在线服务) · [API 版本 1](#api-版本-1) · [测试与排错](#测试与排错)
- **查接口** · [清单与配置](#清单与配置) · [翻译](#翻译) · [识别](#识别) · [语音合成](#语音合成) · [HTTP 与流式请求](#http-与流式请求) · [运行限制](#运行限制)

## 安装与管理

**只安装和更新来自可信来源的插件。** 插件可以读取交给它的原文或选区图片、当前服务的配置和凭证，并将这些内容发送到获准访问的地址。文件指纹用于核对内容，无法证明作者身份。

1. 打开「设置 → 插件 → 导入插件」，选择本地 `.sottoplugin` 或[兼容的 `.bobplugin`](#bob-兼容范围) 文件。
2. 核对插件标识、能力和建议访问的地址。想等到实际联网时再决定，可以关闭「允许访问以下地址」。
3. 安装后，每种能力各有一个服务，默认都不会自动运行。在「翻译服务」中配置并启用翻译，在「文字识别」和「语音合成」中分别配置并选择相应服务。需要使用不同的模型或账号时，可在对应页面添加更多实例，各自保存服务名称、配置和凭证。
4. 翻译请先保存配置，再点「测试连接」。识别可在保存前点「测试识别」，语音可在音色列表中或填入音色 ID 后点击播放图标试听。测试可取消，调用在线接口可能产生费用。详见[测试的实际行为](#测试与排错)。

### 更新、卸载与迁移

- **更新** · 重新导入相同格式、相同 `id` 的包，核对后点击「更新并关联」。更新时预填现有联网权限，包括手动授予的 `*`，首次访问未授权的地址时会询问。新版会沿用已有实例、顺序和仍适用的凭证，已删除字段的凭证会被清除。配置和必填凭证齐全的识别和语音服务保持选中。
- **能力变更** · 如果新版移除了某项能力，对应服务暂停使用，原配置和凭证保留。插件仍列在「已安装」中，名称下方会显示待恢复的服务数量。点击「重新导入」，选择支持相应能力的版本即可再次关联。
- **移除** · 移除一个服务只删除该实例。在插件的「详情与权限」中卸载插件会删除它的全部实例及凭证。
- **迁移** · 普通备份包含服务配置，勾选「包含服务凭证」后可通过加密备份迁移密钥。插件包和本机网络授权不随备份迁移，请另存原包。目标设备缺少匹配插件时，恢复结果会提示有多少个服务需要重新导入插件。翻译保留启用设置，暂时跳过这些服务，识别和语音回退到本机。
- **恢复服务** · 在「插件」页找到对应插件，缺少安装包的插件列在「待恢复」中，已安装其他版本的插件列在「已安装」中。点击「重新导入」并确认关联后，原先启用的翻译服务会在配置和必填凭证齐全时恢复运行，否则需补全配置后再启用。如果识别或语音插件声明了联网地址，但本机没有授权任何地址，恢复备份时也会回退到相应的本机服务。

## 网络权限

同一插件的所有服务共用联网权限，最多可设置 32 条规则。到「设置 → 插件 → 详情与权限」可添加或移除地址，用逗号加空格或换行分隔。这里可以粘贴完整网址，保存时只保留协议、主机和端口。缩小授权范围会中止该插件正在执行的任务，调整地址顺序不会中断任务。

在「允许访问的地址」中可以混填具体地址和通配符，例如 `api.example.com, *.cdn.example.com`。**仅对完全信任的插件**，可在列表末尾追加 `, *`，允许访问所有符合下方连接规则的地址，包括本机和内网地址。删除 `*` 并保存后，列表里的其他规则仍然有效，清空整个列表则恢复逐个询问。

首次访问未授权的地址时，弹窗会显示目标的协议、主机和端口，隐藏路径和查询参数。同一插件同时等待访问同一地址的请求共用一次选择。

| 选择 | 生效范围 |
| --- | --- |
| 允许一次 | 当前调用，包括后续访问该地址的轮询。长文的下一分块属于新调用 |
| 始终允许 | 保存到本机，该插件的所有服务均可继续访问此地址 |
| 拒绝 | 拦截请求，本次运行期间同一插件访问该地址时不再自动询问。可在翻译气泡中点击「重新授权」，或在「详情与权限」中手动添加地址 |

| 授权地址 | 允许的目标 |
| --- | --- |
| `api.example.com` | `https://api.example.com` 下的所有路径，不含子域名 |
| `*.example.com` | HTTPS 默认端口下的各级子域名，如 `api.example.com` 和 `a.b.example.com`，不含 `example.com` 本身 |
| `*.example.com:8443` | 各级子域名的 HTTPS 8443 端口 |
| `https://api.example.com:8443` | 仅该协议、主机和端口 |
| `http://localhost:1188` | 仅解析到回环地址的本机服务 |
| `http://192.168.1.20:8080` | 指定的内网 IP 和端口 |

HTTPS 的 443 端口和 HTTP 的 80 端口可以省略。公网仅支持 HTTPS，内网服务请填写 IP，普通域名解析到内网或回环地址时无法连接。HTTP 没有传输加密，仅在可信网络使用。Sotto 直接连接并拒绝重定向。如果识别结果需要从另一个地址下载，访问该地址也需要授权。

**自定义接口只需在服务中填写一次。** 保存配置不会改变联网权限，测试或使用时按实际请求地址询问。修改翻译、识别或语音插件的选项时，已有凭证和启用状态会保留，请在测试或试听前核对目标地址。即使尚未保存识别配置，「测试识别」时选择「始终允许」也会立即保存该地址的授权。恢复备份不会增加联网权限。

识别和语音插件的凭证可以逐项清除。点击「清除」后，测试和试听会立即停用该凭证，保存前可点击「撤销清除」。清除当前服务的必填凭证并保存后，会切回本机识别或系统语音。

## 开发第一个插件

这个离线插件只翻译一句问候语，适合先验证打包、导入、语言选择和结果显示。新建空目录，将下面两个文件按 UTF-8 保存到该目录。

### 1. 声明能力

`manifest.json`

```json
{
  "id": "example.hello",
  "name": "问候语",
  "version": "1.0.0",
  "apiVersion": 1,
  "capabilities": ["translate"]
}
```

### 2. 实现入口

`index.js`

```js
export function languages() {
  return ["en", "zh-HANS"]
}

export function translate({ text, to }) {
  if (to === "zh-HANS" && /^hello world[! ]*$/i.test(text.trim())) {
    return "你好，世界！"
  }
  return text
}
```

`capabilities` 中的每项能力都需要一个同名的具名导出。这个示例对其他输入原样返回，方便确认插件实际收到的文字。

### 3. 打包

在这两个文件所在的目录运行命令。`.sottoplugin` 是改了扩展名的 ZIP，打开后应直接看到 `manifest.json` 和 `index.js`，不要把外层目录一起压进去。

macOS

```sh
zip hello.sottoplugin manifest.json index.js
```

Windows PowerShell

```powershell
Compress-Archive -Path manifest.json,index.js -DestinationPath hello.zip -Force
Move-Item -Path hello.zip -Destination hello.sottoplugin -Force
```

### 4. 确认结果

1. 导入 `hello.sottoplugin`，到「设置 → 翻译服务」找到「问候语」，点击「测试连接」。示例没有导出 `validate`，测试会调用 `translate`。
2. 启用「问候语」，打开完整翻译气泡，选择英语到中文（简体），输入 `Hello world` 并回车。「问候语」卡片应显示 `你好，世界！`。如果关闭了自动执行，点击卡片上的「执行」。
3. 修改返回值，重新打包并导入，确认更新后再次翻译。Sotto 使用导入时的副本，直接修改工作目录中的脚本不会生效。

## 接入在线服务

可以直接打包下面的示例，也可以参考源码[适配自己的接口](#适配自己的接口)。

| 示例 | 接口与配置 | 如何验证 |
| --- | --- | --- |
| [对话翻译](../examples/plugins/translate) | 使用 Chat Completions 接口，可在「翻译服务」中配置模型和流式输出，详见[配置项](../examples/plugins/translate/manifest.json) | 关闭「流式输出」，确认能收到完整译文。再开启流式输出，翻译同一句话，确认译文逐步显示且没有重复 |
| [图片识字（OCR）](../examples/plugins/ocr) | 使用 Chat Completions 接口，选择支持图片输入的模型。[图片模块](../examples/plugins/ocr/lib/image.js)负责组装图片和识别指令 | 点击「测试识别」验证内置样图，再选中该服务，框选两行文字，检查换行和阅读顺序 |
| [微软翻译](../examples/plugins/microsoft) | [插件](../examples/plugins/microsoft/index.js)从必应翻译网页获取临时凭据，无需填写 API Key | 允许访问 `cn.bing.com`，点击「测试连接」，再用一段长文检查译文是否完整 |

对话翻译和图片识字默认将原文或图片发送给 OpenAI。如果使用其他兼容 Chat Completions 的服务，请在测试前更改接口地址，核对模型、密钥和费用。

### 打包示例

在仓库根目录运行所选示例对应的命令，生成的 `.sottoplugin` 文件位于 `examples/plugins/`。

```sh
(cd examples/plugins/translate && zip ../translate.sottoplugin manifest.json index.js)
(cd examples/plugins/ocr && zip -r ../ocr.sottoplugin manifest.json index.js lib/)
(cd examples/plugins/microsoft && zip ../microsoft.sottoplugin manifest.json index.js)
```

在 Windows 上，进入对应的示例目录，按[打包步骤](#3-打包)使用 PowerShell。打包图片识字插件时，将 `-Path` 设为 `manifest.json,index.js,lib`，以便包含图片模块。

打包后，到「设置 → 插件 → 导入插件」选择生成的文件，按表中的方法验证。

### 适配自己的接口

以本机翻译服务为例，插件向 `http://localhost:8080/translate` 发送 POST 请求，提交 `{"text":"Hello","from":"auto","to":"zh-HANS"}`，服务返回 `{"translation":"你好"}`。

在 `manifest.json` 中，`permissions.network` 只需声明 `http://localhost:8080`，`settings.endpoint.default` 则填写包含 `/translate` 路径的完整网址。分发前请为插件设置唯一且稳定的 `id`，避免覆盖其他插件。

```json
{
  "id": "example.local.translate",
  "name": "本机翻译",
  "version": "1.0.0",
  "apiVersion": 1,
  "capabilities": ["translate"],
  "permissions": { "network": ["http://localhost:8080"] },
  "settings": {
    "endpoint": {
      "type": "text",
      "label": "接口地址",
      "default": "http://localhost:8080/translate",
      "required": true
    },
    "apiKey": {
      "type": "secret",
      "label": "API Key",
      "placeholder": "本机免认证服务可留空"
    }
  }
}
```

在 `index.js` 中，从 `ctx.settings` 读取当前实例的接口地址和密钥。下面的代码仅在填写了密钥时发送 Bearer 凭据，收到响应后检查状态码，并从 `translation` 字段取出译文。接入其他服务时，按接口文档调整鉴权方式、请求参数和响应解析逻辑。

```js
export async function translate({ text, from, to }, ctx) {
  const { endpoint, apiKey } = ctx.settings
  const response = await ctx.http.post(endpoint, {
    headers: apiKey ? { Authorization: "Bearer " + apiKey } : {},
    json: { text, from, to },
    timeout: 10
  })
  if (response.status !== 200) throw Error()
  const result = response.data?.translation
  if (typeof result !== "string" || !result.trim()) throw Error()
  return result
}
```

## API 版本 1

### 清单与配置

`manifest.json` 的字段名区分大小写，未定义的字段会导致导入失败。例如，API 版本写作 `apiVersion`，联网地址写在 `permissions` 对象的 `network` 数组中。插件来源由文件格式确定，请勿在清单中填写 `source`。

| `manifest.json` 字段 | 必填 | 约束和用途 |
| --- | --- | --- |
| `id` | 是 | 稳定的插件标识，建议使用反向域名。以英文字母或数字开头，只含英文字母、数字、点、短横线和下划线，最长 128 个字符 |
| `name` | 是 | 非空显示名称，UTF-8 编码不超过 160 字节 |
| `version` | 是 | 插件版本字符串，字符规则同 `id`，建议使用 `1.0.0` 这样的三段版本号 |
| `apiVersion` | 是 | 数字 `1` |
| `capabilities` | 是 | 用数组或对象[声明能力](#声明能力)，至少一项，每项都须在 `index.js` 中具名导出 |
| `minSottoVersion` | 否 | 最低应用版本，比较三段数字。无法确定当前版本的开发构建跳过比较 |
| `author`、`description` | 否 | 展示给安装者的作者和说明 |
| `permissions.network` | 否 | 最多 32 项，每项一个[授权地址](#网络权限)，不含接口路径、查询参数或片段。仅支持具体地址，通配符只能由用户在「详情与权限」中添加。由用户填写接口地址的插件可省略此项 |
| `settings` | 否 | 最多 64 个字段，按键名排序，凭证单独排列。多能力插件共用字段定义，各个服务的值独立保存 |

#### 声明能力

`capabilities` 支持 `translate`、`ocr` 和 `tts`，每项能力只能声明一次。使用默认配置时，可以简写为名称数组，例如 `["translate", "tts"]`，等价于 `{"translate": {}, "tts": {}}`。

需要为某项能力指定参数时，整个 `capabilities` 改用对象写法。下面的清单片段声明了翻译和语音合成，翻译使用默认配置，语音合成每段最多 150 个字符。

```json
{
  "capabilities": {
    "translate": {},
    "tts": { "maxChars": 150 }
  }
}
```

`translate` 和 `ocr` 目前只接受空对象，`tts` 可设置[分段长度](#语音合成)。不提供的能力直接省略。数组中只能填写名称，对象中每项的值必须是配置对象，不能使用 `true` 或 `null`。

#### 设置字段

`settings` 的字段键以英文字母开头，最长 64 个字符，其余字符可用英文字母、数字、点、短横线和下划线，不能用 `constructor` 和 `prototype`。每个字段须填写 `type` 和 `label`，可补充 `required`、`placeholder`、`description` 和 `default`。通过 `ctx.settings` 按键读取，含点或短横线的键使用方括号，例如 `ctx.settings["model.name"]`。

| `type` | JavaScript 值 | 默认值与选项 |
| --- | --- | --- |
| `text` | 字符串 | 单行文本，默认 `""` |
| `multiline` | 字符串 | 多行文本，例如提示词，默认 `""` |
| `boolean` | 布尔值 | 默认 `false`，不要写成字符串 `"false"` |
| `select` | 字符串 | 提供 1 至 200 个选项，例如 `"options": [{"label":"标准","value":"standard"}]`，读到的是 `value`。默认选中第一项，指定的默认值须在选项中 |
| `secret` | 字符串 | 通过系统凭据管理器或钥匙串保存，禁止设置非空默认值。未填写的可选凭证为 `""` |

- 将必填字段标为 `"required": true`。密钥请显式使用 `secret`。Sotto 会将键名或标签匹配到常见密钥名称的文本字段转为凭证并清空默认值。普通字段会进入设置备份，请勿将凭证写进脚本、网址、提示词或默认值。
- 更新时尽量保持键名和类型稳定。重命名密钥相当于删除旧字段再新增字段，用户需要重新填写。修改下拉选项时请保留仍需兼容的 `value`。

### 模块与调用

Sotto 从根目录 `index.js` 加载静态 ES 模块，支持相对导入和再导出，例如 `import { imageMessage } from "./lib/image.js"`。路径可以包含 `../`，但不能离开包目录，须写明 `.js` 扩展名并匹配文件名大小写。

每次调用使用独立的 JavaScript 运行时。模块变量不会跨实例或分块保留，需要的异步操作应在入口返回前 `await` 完成。入口结束或任务取消时，宿主会停止未完成的请求和脚本。`ctx.signal.aborted` 可读取取消状态。

原生 Sotto 插件不支持动态导入、CommonJS、远程模块、动态代码执行或 Node.js API，也不提供文件、进程、屏幕或剪贴板接口。网络请求使用 [`ctx.http`](#http-与流式请求)。脚本与应用共享进程，资源限制不提供操作系统级隔离。

### 翻译

`translate(input, ctx)` 可同步返回或返回 Promise。`input` 包含以下字段。

| 字段 | 含义 |
| --- | --- |
| `text` | 当前原文。长文本由宿主依次分块调用，插件只处理这一块 |
| `from` | 用户指定的源语言，自动检测时为 `"auto"` |
| `to` | 宿主已解析的目标语言 |
| `detectedFrom` | 指定源语言时等于 `from`，自动时提供按文字系统推测的语言，无法判断时仍为 `"auto"` |
| `detectedTo` | 与 `to` 相同 |

语言使用 [Sotto 语言代码](../internal/languages/languages.go)，例如简体中文为 `zh-HANS`，英文为 `en`。如果上游要求 `zh-CN`，请在构造请求时转换，返回时映射回 Sotto 代码。

- **完整译文** · 返回非空字符串或 `{ text: "你好", detectedLang: "en" }`。`detectedLang` 是服务检测到的源语言，无法确定时可以省略，未知代码会被忽略。
- **限制语种** · 可选导出 `languages()`，返回支持的语言代码数组。调用翻译前，宿主检查显式源语言和目标语言是否都在数组中，自动源语言只检查目标语言。该数组无法表达单向限制。
- **流式译文** · 每次 `ctx.emit(delta)` 只传递新增字符串。例如依次提交 `"你"` 和 `"好"`，气泡会显示 `"你好"`。正常结束时可省略返回值，显式返回译文会替换累计结果。出错时抛出异常，已发布的部分译文保留为未完成状态。

如果上面的本机接口改用 SSE，每个事件发送 `data: {"delta":"你"}` 这样的增量，可以将 `index.js` 替换为下面的实现。

```js
export async function translate({ text, from, to }, ctx) {
  const { endpoint, apiKey } = ctx.settings
  await ctx.http.sse(endpoint, {
    headers: apiKey ? { Authorization: "Bearer " + apiKey } : {},
    json: { text, from, to, stream: true }
  }, event => {
    if (event.error) throw Error()
    if (event.delta) ctx.emit(event.delta)
  })
}
```

### 识别

`ocr({ image }, ctx)` 收到最终选区或内置样图。`image.base64` 是不含前缀的 PNG Base64 字符串，`image.mimeType` 为 `"image/png"`，`image.width` 和 `image.height` 是物理像素尺寸。

- 若接口已经提供排好版的文字，直接返回字符串，保留空格和换行。视觉模型要求数据 URL 时，使用 `"data:" + image.mimeType + ";base64," + image.base64`。
- 若接口返回文字位置，返回 `{ lines: [...] }`。矩形为 `[左, 上, 右, 下]`，四边形为左上、右上、右下、左下四组 x、y，展开为八个数。原点为选区左上角，单位为物理像素。归一化坐标需分别乘以宽、高。若有非空行缺少有效坐标，Sotto 按返回顺序保留各行。
- OCR 不支持 `ctx.emit`，请一次返回完整结果。

下面的 `index.js` 示例适用于接收原始 PNG、返回 `{"lines":[{"text":"Hello","box":[10,20,90,48]}]}` 的服务。沿用本机接口示例的配置，把 `id` 换成 `example.local.ocr`，`name` 改为「本机识字」，`capabilities` 改为 `["ocr"]`，`settings.endpoint.default` 改为实际 OCR 网址并核对授权地址。

```js
export async function ocr({ image }, ctx) {
  const { endpoint, apiKey } = ctx.settings
  const headers = { "Content-Type": image.mimeType }
  if (apiKey) headers.Authorization = "Bearer " + apiKey
  const response = await ctx.http.post(endpoint, {
    headers,
    base64: image.base64
  })
  if (response.status !== 200 || !Array.isArray(response.data?.lines)) throw Error()
  return { lines: response.data.lines }
}
```

### 语音合成

在清单中声明 `"capabilities": ["tts"]`，导出 `tts({ text, lang, voice, rate }, ctx)`。宿主负责分段、预取、播放和取消。编辑时试听使用当前草稿，直接调用合成入口，不调用 `validate`，失败时也不会回退到系统语音。

在语言行试听时，宿主使用该语言的内置例句。试听默认音色时，宿主优先使用音色标注的语言，没有对应例句时使用设置页的「试听语言」，初始为中文。

| 字段 | 含义 |
| --- | --- |
| `text` | 当前分段的纯文本，最多 400 个 Unicode 码点 |
| `lang` | Sotto 语言代码，例如 `zh-HANS`、`en`，无法判断时可能为 `auto` |
| `voice` | 按语言指定的音色 ID 或默认音色，未设置时为空字符串，插件可自行匹配 |
| `rate` | 0.5 至 2 的语速倍数，1 为正常速度，请按上游范围转换 |

宿主在调用 `tts` 前完成分段，默认每段最多 400 个字符。上游限制更短时，可在[声明能力](#声明能力)时设置 `capabilities.tts.maxChars`，取值为 1 至 400 的整数，按 Unicode 码点计数。

每次返回一个完整的 MP3 片段，可直接返回或通过 Promise 返回。返回 `{ type: "base64", value: response.base64, format: "mp3" }` 时，`value` 不带数据网址前缀。也可返回 `{ type: "url", value: audioURL }`，宿主通过插件的网络权限发起 GET 请求，下载地址须单独授权，不会附带原请求的认证头，也不跟随重定向。需要认证的下载请在插件内通过 `ctx.http` 完成后返回 Base64。

可选导出 `languages()` 限制支持的语言。可选导出 `voices(ctx)` 供用户点「获取音色」时读取列表，返回形如 `[{ id: "alice", name: "Alice", lang: "en" }]` 的数组，`lang` 可省略。音色列表最多 2000 项，结构化结果上限为 1 MiB。

[ElevenLabs 示例](../examples/plugins/elevenlabs) 展示了音色查询和二进制响应。将目录中的 `manifest.json` 和 `index.js` 打包为 `.sottoplugin`，导入后在「语音合成」中编辑 ElevenLabs，填写 API Key 后点击「获取音色」，在列表中点击播放图标即可试听。示例读取账号音色列表的第一页，也可直接输入音色 ID。语速会限制在服务支持的 [0.7 至 1.2 倍](https://elevenlabs.io/docs/help-center/product/core-capabilities/text-to-speech/can-i-change-the-pace-of-the-voice)。

### HTTP 与流式请求

所有方法都返回 Promise。普通请求需要自行检查状态码，网络错误、权限被拒和重定向会导致请求失败。

| 调用 | 方法 | 成功返回 |
| --- | --- | --- |
| `ctx.http.get(url, options)` | GET | 普通响应 |
| `ctx.http.post(url, options)` | POST | 普通响应 |
| `ctx.http.request(url, options)` | `options.method` 取 `"GET"` 或 `"POST"`，默认 GET | 普通响应 |
| `ctx.http.sse(url, options, onEvent)` | 默认 POST，也可指定 GET | 流结束后返回 `status` 和 `headers` |

`options.headers` 为字符串键值对，`options.timeout` 为单个请求的超时秒数，仍受整次调用的时间限制。发送请求体时从以下字段中选择一种。

| 字段 | 传入值 | 实际发送 |
| --- | --- | --- |
| `json` | 可序列化的值 | JSON，自动设置 `application/json` |
| `body` | 字符串 | 文本，按接口要求设置 `Content-Type` |
| `form` | 字符串键值对 | `application/x-www-form-urlencoded` |
| `base64` | 不带前缀的 Base64 字符串 | 解码后的二进制数据，请自行设置媒体类型 |

普通响应包含 `status`（数字）、`headers`、`text`（正文）、`base64`（原始响应的 Base64）和 `data`（优先解析为 JSON，失败时为文本）。例如返回 401 时，请检查 `status` 后再读取业务字段。

SSE 按空行分隔事件，同一事件的多行 `data:` 以换行符拼接。`onEvent` 同步接收解析后的 JSON 值或文本，空数据和 `[DONE]` 会被忽略。回调抛出异常会中止请求，宿主不会等待回调返回的 Promise。HTTP 状态码达到 400 时请求失败，错误正文不会送入回调。

### 运行限制

| 范围 | 限制 |
| --- | --- |
| 插件包 | ZIP 最多 8 MiB，展开后合计 16 MiB，最多 256 项。单文件 4 MiB，单个脚本 2 MiB，清单 128 KiB。禁止符号链接及忽略大小写后重复的路径 |
| 编译与执行 | 编译预算 3 秒，同时最多运行 4 个脚本，每个运行时的 JS 内存预算为 96 MiB |
| HTTP | 每次调用最多 64 个请求，同时最多 4 个。请求数据累计最多 32 MiB，单次响应最多 4 MiB，含整个 SSE 流 |
| 输出 | 译文最多 256 KiB，每次调用最多提交 8192 次更新。识别结果的 `lines` 数组最多 2000 项，结构化结果解码上限 1 MiB |
| 翻译 | 每块最多等 20 秒收到首个译文，开始输出后连续 15 秒没有新译文就停止。空白和重复的 Bob 全文快照不重置计时。同一服务翻译整篇最多 300 秒，包含所有分块与授权等待 |
| 语音 | 每段仅支持 MP3，解码后最多 4 MiB，超时规则同识别 |
| 识别 | 默认 30 秒。较长的 HTTP `timeout` 或 Bob `pluginTimeoutInterval()` 可把整次识别延长至最多 120 秒，从调用开始算，轮询不会重新计时 |
| 测试 | 翻译 12 秒，识别 20 秒，均可点击「取消测试」 |
| 等待授权 | 暂停首个译文、流式停顿、识别和测试的计时，每次调用累计最多等待授权 2 分钟 |

## 测试与排错

### 测试按钮调用什么

没有导出 `validate` 时，「测试连接」使用已保存配置，调用 `translate` 翻译 `Hello world`（`en` → `zh-HANS`）。「测试识别」可使用当前草稿，调用 `ocr` 处理[内置样图](../internal/ocr/testdata/probe.png)。测试只要求有可用结果，请另行检查译文、识别精度和排版。

若服务有专用的鉴权或健康检查接口，可以导出 `validate(ctx)`。例如，假设接口在翻译网址后追加 `/health` 即可检查凭证，成功返回 200。

```js
export async function validate(ctx) {
  const { endpoint, apiKey } = ctx.settings
  const response = await ctx.http.get(endpoint + "/health", {
    headers: apiKey ? { Authorization: "Bearer " + apiKey } : {}
  })
  return response.status === 200
}
```

导出后，两种测试都会优先调用 `validate(ctx)`，跳过内置样例、`languages()` 和实际服务入口。显式返回 `false` 或抛出异常表示失败。两种能力共用这个钩子，参数中没有测试类型。若要分别验证翻译和图片输入，可以省略这个导出。

### 常见问题

| 现象 | 检查方法 |
| --- | --- |
| 导入提示根目录缺少文件 | 查看 ZIP 第一层，确认文件名、大小写和扩展名，排除 `index.js.txt`、外层目录或误用 Bob 格式 |
| 编译失败 | 确认每项能力都具名导出，静态导入使用包内相对路径并写全 `.js`，没有引用 npm 包 |
| 安装后气泡没有结果 | 检查服务是否启用、是否需要手动执行、`languages()` 是否包含当前语种。只支持特定方向的服务也要检查固定测试样例是否适用 |
| 无权访问或网络请求失败 | 对照实际请求核对协议、主机和端口，检查是否跳转或使用了第二个下载域名。拒绝过的地址可在「详情与权限」中手动添加 |
| 测试通过，实际调用失败 | 检查 `validate` 是否只验证了连通性，确认所选模型支持请求类型，用无敏感内容的样本检查上游状态码和响应结构 |
| 流式文字重复、为空或中途停止 | 核对 SSE 分隔符和增量字段，确保 `await` 整个请求、只提交增量、结束时没有返回最后一小段覆盖全文 |
| OCR 行序异常 | 检查坐标是否相对选区、是否从归一化值换算为像素，以及每行的四个边界是否在图片范围内 |

`ctx.log()` 不输出日志，脚本异常只展示宿主的安全提示。调试时可先返回固定文字，再用本机模拟接口核对请求与响应。不要把原文、图片、凭证或完整错误响应输出到译文中。

### 发布前验证

1. 用新安装的包检查默认值和缺少凭证时的行为，再用旧版本更新，确认实例、设置和凭证按预期保留。
2. 用非敏感样本实际翻译或识字。流式服务要检查分块、取消、超时和错误响应，联网服务要检查拒绝授权后能否通过手动添加地址恢复。
3. 从干净的目录创建新 ZIP，避免旧包残留已删除的文件。只分发必要文件，排除开发密钥、测试图片和日志。附上插件能力、目标地址、发送的数据、所需凭证及可能产生的费用。

若在 Sotto 仓库中修改配套示例，可用以下命令运行[示例测试](../internal/plugin/plugin_test.go)。它通过本地模拟服务覆盖普通翻译、流式翻译、图片和语音请求，无需真实密钥。

```sh
CGO_ENABLED=0 go test ./internal/plugin -run '^Test(Examples|ElevenLabsExample)$'
```

## Bob 兼容范围

可直接导入部分翻译、文字识别或语音合成类 `.bobplugin`，根目录须包含 `info.json` 和 `main.js`。支持 `translate`、`ocr` 和 `tts` 类别，转换文本、密码和菜单设置。安装时不会根据默认配置授权，首次联网时会显示实际请求地址并询问。

- **模块与设置** · 支持全局函数、`module.exports`、`exports`、包内相对路径 `require`、`supportLanguages()` 和 `$option`。简体中文映射为 `zh-Hans`。
- **请求** · 支持 [Bob HTTP 接口](https://bobtranslate.com/plugin/api/http) 常用的 Promise 和 handler 形式、流式文本与 `rawData`、常见 `$data` 转换和拼接、基础定时器。
- **结果** · 支持 `completion`、`query.onCompletion` 和 `query.onStream`，只接收一次完成回调。Bob 流式回调提交累计全文，移植为 Sotto 插件时要改为提交增量。翻译优先取 `content.text`，再取 `toParagraphs`。识别支持 `texts` 和 `regionInfos` 中的段落、行及归一化坐标。
- **语音** · [Bob 语音入口](https://bobtranslate.com/plugin/quickstart/tts) 接收 `query.text` 和 `query.lang`，通过 `completion({ result: { type, value } })` 返回 MP3 的 Base64 或 URL。音色和语速由 Bob 插件自身的选项决定。
- **限制** · Sotto 使用固定样例测试 Bob 插件。依赖文件、浏览器、WebSocket、内置第三方库、专属 UI、非 MP3 音频、思考过程、纯词典结果、超长轮询或完整 Markdown 的插件可能无法使用。具体可对照[兼容层实现](../internal/plugin/bob/bob.js)。
