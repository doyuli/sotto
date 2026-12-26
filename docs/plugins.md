# Sotto 插件

## 安装与管理

1. 打开「设置 → 插件 → 导入插件」，选择本地 `.sottoplugin` 或 `.bobplugin`。插件运行在 Sotto 内置的 MoeJS 中，无需安装 Node.js、Bun 或 npm。
2. 核对来源、标识、能力和允许访问的地址。只安装你信任的代码。插件能读取当前服务的密钥以及本次提交的原文或截图，并能将它们发送到授权地址。
3. 在「翻译服务」中配置并启用翻译，在「文字识别」中配置并选中识别服务。两者独立，安装后默认都不会自动运行。使用各页的添加入口可创建更多实例，密钥、模型、服务名称分别保存。
4. 翻译测试使用保存后的连接。识别测试使用内置样图，可以在保存前测试。翻译测试最多等待 12 秒，识别测试最多等待 20 秒，都可以点击「取消测试」。在线测试可能产生费用。

在插件页重新导入同一来源格式、同一标识的文件即可更新。更新时会预填现有联网权限，新版需要访问的其他地址会在首次使用时询问。确认更新后，新版插件可以使用原有凭证。实例与顺序保持不变，已删除字段的凭证会被清除。如果新版本不再提供某项能力，对应服务暂停使用，保留原配置和凭证，待重新导入支持该能力的版本时关联。指纹只表示文件内容相同，无法证明作者身份。更新后配置仍有效的识别服务会保持选中。移除服务只删除该实例，卸载插件会移除对应的全部实例及凭证。

普通备份包含服务配置，选中「包含服务凭证」后通过加密备份迁移密钥。代码和本机网络授权都不随备份迁移。请单独保留原始插件包。目标设备缺少匹配插件时，服务配置暂时保留，翻译跳过此服务，识别回退到本机。重新导入并确认关联即可继续使用。声明了联网地址的识别插件，如果本机未授权任何地址，恢复备份时会回退到本机识别。

## 网络权限

同一插件的所有服务共用联网权限。打开「插件 → 详情与权限」可添加或移除地址，多个地址建议用逗号加空格分隔。可以粘贴完整网址，保存时只保留协议、主机和端口。删除地址会中止该插件正在执行的任务，调整地址顺序不会中断任务。

未预先授权的地址会在首次访问时询问。弹窗只显示目标地址的协议、主机和端口，不显示路径或查询参数。来自同一插件、等待访问同一地址的请求共用一次选择。

- **允许一次**，继续当前调用，包括后续访问同一地址的轮询。
- **始终允许**，将地址保存到本机的插件权限中，继续当前调用。
- **拒绝**，阻止请求，本次运行期间同一插件再次访问此地址时不再询问。需要放行时可手动添加地址。

保存插件的模型、提示词、超时时间或 API 地址后，保留已保存的凭证和启用状态。对于能识别的地址字段（如 `apiUrl`、`apiBaseUrl`、`endpoint`），手动更改并保存后自动允许访问新地址，原地址仍可在权限页移除。保存前点击「测试识别」会用已有凭证访问修改后的地址，仅本次测试有效。恢复备份不会增加联网权限。

| 允许访问的地址 | 可请求的目标 |
| --- | --- |
| `api.example.com` | `https://api.example.com` 下的路径，不包含子域名 |
| `https://api.example.com:8443` | 仅该端口 |
| `http://localhost:1188` | 仅解析到回环地址的本机服务 |
| `http://192.168.1.20:8080` | 明确授权的内网 IP 和端口 |

协议、主机和端口必须匹配，HTTPS 的 443 端口和 HTTP 的 80 端口可以省略。不支持通配符。远程请求仅支持 HTTPS。域名不能解析到内网或回环地址，内网服务请填写 IP。HTTP 无传输加密，仅在可信网络使用。宿主直接连接，拒绝重定向。如果识别结果需要从另一个地址下载，首次访问该地址时也会询问。请勿把密钥放在 URL、普通字段、脚本或默认值中。

## 从两个文件开始

把以下两个文件放在同一目录中。这个离线示例只翻译一个词，可用来验证安装和调用流程。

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

`index.js`

```js
export async function translate({ text, to }) {
  if (to === "zh-HANS" && /^hello[! ]*$/i.test(text)) return "你好"
  return text
}
```

在文件所在目录运行 `zip hello.sottoplugin manifest.json index.js`，也可选中文件压缩为 ZIP，再修改扩展名。打开压缩包应直接看到两个文件。避免把外层目录一起打包。

### 可运行的在线示例

[翻译示例](../examples/plugins/translate) 支持普通请求和 SSE，[OCR 示例](../examples/plugins/ocr) 演示静态模块和视觉输入。两者使用 Chat Completions 请求格式。可按需调整接口地址、授权域名、模型和 API Key，识别模型须支持图片。示例默认连接 OpenAI，修改接口地址后保存即可使用其他兼容服务。

在仓库根目录执行以下命令，Windows 也可使用系统 ZIP 工具。

```sh
(cd examples/plugins/translate && zip ../translate.sottoplugin manifest.json index.js)
(cd examples/plugins/ocr && zip -r ../ocr.sottoplugin manifest.json index.js lib/)
```

## API 版本 1

| manifest 字段 | 含义 |
| --- | --- |
| `id` | 必填，使用稳定的反向域名标识，最长 128 个字符，字母或数字开头，可包含点、短横线、下划线 |
| `name`、`version` | 必填，显示名称和插件版本，建议使用三段版本号 |
| `apiVersion` | 必填，数字 1 |
| `capabilities` | 必填，数组，支持 `translate`、`ocr` 或两者，须导出同名函数 |
| `minSottoVersion` | 可选，最低应用版本，比较三段数字，无法确定版本的开发构建跳过比较 |
| `author`、`description` | 可选，展示给安装者 |
| `permissions.network` | 可选，安装时建议授权的地址数组，用户可修改 |
| `settings` | 可选，当前服务的字段对象 |

字段按键名排序，凭证单独排列。键以英文字母开头，最长 64 个字符，可包含数字、点、短横线和下划线。每个字段填写 `type`、`label`，可补充 `required`、`placeholder`、`description` 和 `default`。普通文本用 `text`，多行用 `multiline`，开关用 `boolean`，下拉框用 `select` 和 `options: [{ "label": "默认", "value": "standard" }]`。开关默认值为布尔值，其他值为字符串。密钥用 `secret`，禁止设置非空默认值，保存到系统钥匙串。

只从 `index.js` 开始加载。支持 `import { helper } from "./lib/helper.js"`、包内 `../` 和再导出，须写明 .js 扩展名。无动态导入、原生 CommonJS、远程模块、Node.js、文件、进程、屏幕和剪贴板接口。禁用动态代码。每次调用拥有独立运行时，跨分块或实例共享的只有已编译代码。

可选导出 `validate(ctx)`，返回 false 或抛出异常表示测试失败。没有此函数时，测试连接会发送内置样例。可选导出 `languages()`，返回支持的语言代码数组，自动检测源语言时仅检查目标语言。

### 翻译

`translate({ text, from, to, detectedFrom, detectedTo }, ctx)` 可直接返回字符串，或返回 `{ text, detectedLang }`。语言使用 [Sotto 代码](../internal/languages/languages.go)，例如 `zh-HANS`、`en`。自动源语言为 `auto`，能通过文字系统判断时提供 `detectedFrom`，否则保留 `auto`。目标已由宿主解析。长文本按现有规则分块，每次只提供当前块。

流式服务调用 `ctx.emit(delta)` 提交**新增文字**，宿主合并为累计译文。正常结束可省略返回值，显式返回值会作为最终全文。失败时抛出异常，已发布的部分译文保留为未完成状态。

```js
export async function translate({ text }, ctx) {
  await ctx.http.sse(ctx.settings.endpoint, { json: { text } }, event => {
    if (event.delta) ctx.emit(event.delta)
  })
}
```

### 识别

`ocr({ image }, ctx)` 收到最终选区或内置样图，包含 `base64`、`mimeType`（image/png）、`width`、`height`。返回字符串，或返回 `{ lines: [{ text: "示例", box: [10, 20, 90, 48] }] }`。坐标以选区左上角为原点，单位为物理像素。矩形为左、上、右、下，四边形为左上、右上、右下、左下四组 x、y，共八个数值。任一行缺少有效坐标时保留全部行的返回顺序。

### 宿主接口与限制

- `ctx.settings` 只包含当前实例声明的字段。缺少的可选密钥为空字符串。
- `await ctx.http.get(url, options)`、`post(url, options)` 和 `request(url, { method, ...options })` 支持 GET、POST。选项包含 `headers`、`timeout`（秒）和一种请求体，分别为 `json`、`body`（文本）、`form`（字符串键值对）或 `base64`（二进制）。响应包含 `status`、`headers`、`text`、`base64` 和 `data`，data 优先解析 JSON，失败时返回文本。普通请求请自行检查状态码。
- `await ctx.http.sse(url, options, onEvent)` 默认 POST，同步回调收到每个事件的 JSON 值或文本，忽略 `[DONE]`。HTTP 状态码为 400 及以上时，宿主拒绝请求结果，错误正文不会送入回调。回调抛出异常会中止本次请求。取消会中止网络和脚本，`ctx.signal.aborted` 表示取消状态。为避免泄露请求内容，`ctx.log()` 不输出日志，异常只展示宿主的安全提示。
- 翻译每段最多等 20 秒收到首个译文。开始流式输出后，连续 15 秒没有新译文就停止，保留已收到的内容。空白和重复的 Bob 全文快照不会重新计时。同一服务翻译整篇文章最多用 300 秒，包含所有分段和授权等待。
- 识别默认最多 30 秒。插件通过 HTTP 的 `timeout` 或 Bob 的 `pluginTimeoutInterval()` 请求更长时间时，整次识别最多延长到 120 秒，轮询不会重新计时。插件设置的更短 HTTP 超时仍对单次请求生效。
- 等待联网授权时暂停首个译文、流式停顿、识别和测试的计时，每次调用累计最多等待授权 2 分钟。
- ZIP 上限 8 MiB，展开后合计 16 MiB，最多 256 项，单个文件 4 MiB，脚本 2 MiB，描述文件 128 KiB。编译预算 3 秒。HTTP 响应最多 4 MiB，每次执行最多 64 个请求，同时最多 4 个。翻译结果最多 256 KiB。
- 同时运行最多 4 个脚本，每个运行时的 JS 内存预算为 96 MiB。脚本与应用共享进程，资源预算无法提供操作系统级隔离。

## Bob 兼容范围

直接导入 .bobplugin，根目录须包含 info.json 与 main.js。支持 translate 和 ocr 类别，转换文本、密码和菜单设置。安装时会从常见 API 地址字段提取默认地址，例如 DeepLX 的 `http://localhost:1188`，可以关闭「允许访问以下地址」改为首次访问时询问。未提供默认地址的插件首次联网时也会询问。授权本机地址只对指定的协议、主机和端口生效。

- 支持全局函数、`module.exports`、`exports`、包内相对路径 `require`、`supportLanguages()`、`$option`、`completion`、`query.onCompletion`、`query.onStream`。流式回调按累计全文处理，完成只接收一次。简体中文映射为 `zh-Hans`。
- 支持 [Bob HTTP 接口](https://bobtranslate.com/plugin/api/http) 常用 Promise 和 handler 形式、流式文本与 rawData、常见 `$data` 转换和拼接、基础定时器。翻译优先取 content.text，再取 toParagraphs。识别支持 texts 和 regionInfos 中的段落、行及归一化坐标。
- 不提供完整 Bob 环境。依赖文件、浏览器、WebSocket、内置第三方库、专属 UI、TTS、思考过程、纯词典结果、超长轮询或完整 Markdown 的插件可能不可用。连接测试使用 Sotto 的固定探针。
