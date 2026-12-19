package settings

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
)

type serviceCredentialField struct {
	name        string
	label       string
	placeholder string
	optional    bool
	help        string
}

var serviceCredentialFields = map[string][]serviceCredentialField{
	"deepl": {{name: keys.DeeplKey, label: "API Key", placeholder: "免费版以 :fx 结尾"}},
	"deeplx": {{
		name:        keys.DeeplxToken,
		label:       "Token",
		placeholder: "无鉴权可留空",
		optional:    true,
		help:        "推荐在此填写，将加密保存在系统密钥环并作为 Bearer Token 发送",
	}},
	"openai":      {{name: keys.OpenAIKey, label: "API Key", placeholder: "sk-…"}},
	"siliconflow": {{name: keys.SiliconFlowKey, label: "API Key", placeholder: "硅基流动控制台 API Key"}},
	"zhipu":       {{name: keys.ZhipuKey, label: "API Key", placeholder: "智谱开放平台 API Key"}},
	"baidu": {
		{name: keys.BaiduAppID, label: "APP ID", placeholder: "控制台 APP ID"},
		{name: keys.BaiduKey, label: "密钥", placeholder: "控制台密钥"},
	},
	"volcengine": {
		{name: keys.VolcAccessKey, label: "Access Key ID", placeholder: "AKLT…"},
		{name: keys.VolcSecretKey, label: "Secret Access Key", placeholder: "控制台生成的密钥"},
	},
	"tencent": {
		{name: keys.TencentSecretID, label: "SecretId", placeholder: "AKID…"},
		{name: keys.TencentSecretKey, label: "SecretKey", placeholder: "控制台密钥"},
	},
	"youdao": {
		{name: keys.YoudaoAppKey, label: "应用 ID", placeholder: "控制台 appKey"},
		{name: keys.YoudaoSecret, label: "应用密钥", placeholder: "控制台密钥"},
	},
	"azure": {
		{name: keys.AzureKey, label: "订阅密钥", placeholder: "Key 1 或 Key 2"},
		{name: keys.AzureRegion, label: "区域", placeholder: "如 eastasia", optional: true, help: "全局资源请留空"},
	},
	"magpie":          nil,
	"google":          nil,
	"index-translate": nil,
	"youdaoweb":       nil,
	"dictionary":      nil,
}

var serviceNotes = map[string]string{
	"deeplx":      "接口地址会明文保存在配置文件并随设置备份，请优先使用上方独立的 Token 字段",
	"siliconflow": "需实名认证，费用及限流以平台为准",
	"zhipu":       "费用及限流以平台为准",
	"baidu":       "需开通「通用文本翻译」",
	"volcengine":  "需开通「机器翻译」并授权 Access Key",
}

const consoleCaption = "前往控制台获取凭证"

var defaultServiceSettings = config.Default().Services

// A compatible gateway issues its own keys.
func officialOpenAIEndpoint(base string) bool {
	return strings.TrimRight(strings.TrimSpace(base), "/") == config.DefaultOpenAIBaseURL
}

func savedBaseURL(saved config.ServiceSettings, svc string) string {
	if item := saved.Find(svc); item != nil {
		return item.BaseURL
	}
	return ""
}

func (v *View) renderConnectionFields(c *ui.Context, p settingsPalette, svc string, saved config.ServiceSettings, draft serviceDraft, stored []string, magpie magpieStatus, locked bool) {
	console := svc
	if svc == "deeplx" {
		console = ""
		baseValue := draftValue(draft.baseURL, savedBaseURL(saved, svc))
		v.renderServiceField(c.Key("baseURL"), p, svc, serviceEditorField{
			label: "接口地址", help: "留空路径时默认补全 /translate；建议将密钥填在下方 Token 中",
			placeholder: "http://127.0.0.1:1188/translate", value: baseValue,
		}, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}
	if config.IsOpenAICompatibleID(svc) {
		nameValue, baseValue := "", ""
		opts := saved.OpenAIOptionsFor(svc)
		if opts != nil {
			nameValue, baseValue = opts.Name, opts.BaseURL
		}
		nameValue = draftValue(draft.name, nameValue)
		builtIn := svc == "openai"
		namePlaceholder := "OpenAI 兼容"
		baseHelp := "请填写服务商提供的 OpenAI 兼容接口地址"
		if builtIn {
			namePlaceholder = "OpenAI"
			baseHelp = "留空使用 " + config.DefaultOpenAIBaseURL
		}
		v.renderServiceField(c.Key("name"), p, svc, serviceEditorField{
			label: "服务名称", optional: true, help: "显示在左侧列表、译文卡片与历史记录中",
			placeholder: namePlaceholder, value: nameValue,
		}, locked, func(value string) { v.editServiceName(svc, value) })

		baseValue = draftValue(draft.baseURL, baseValue)
		console = ""
		if strings.TrimSpace(baseValue) == "" || officialOpenAIEndpoint(baseValue) {
			console = "openai"
		}
		base := serviceEditorField{
			label: "Base URL", optional: builtIn, help: baseHelp,
			placeholder: config.DefaultOpenAIBaseURL, value: baseValue,
		}
		if opts == nil && (draft.magpie || len(draft.credentials) == 0) {
			v.magpieLink(&base, magpie, draft.magpie, func() { v.fillMagpieService(svc, magpie.gateway) })
		}
		v.renderServiceField(c.Key("baseURL"), p, svc, base, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}

	if svc == "magpie" {
		v.renderMagpieOptions(c.Key("magpie"), p, saved.MagpieOptions(), draft, magpie, locked)
	} else if config.IsOpenAICompatibleID(svc) || saved.Model(svc) != nil {
		field := serviceEditorField{label: "模型", value: draftValue(draft.model, saved.ModelName(svc))}
		if draft.magpie {
			field.placeholder = "请输入模型 ID"
			field.models = magpie.modelsFor(draftValue(draft.baseURL, ""))
		} else {
			field.optional, field.help = true, "留空恢复默认模型"
			field.placeholder = cmp.Or(defaultServiceSettings.ModelName(svc), config.DefaultOpenAIModel)
		}
		v.renderServiceField(c.Key("model"), p, svc, field, locked, func(value string) { v.editServiceModel(svc, value) })
	}

	for i, spec := range credentialFieldsFor(svc) {
		edit := draft.credentials[spec.name]
		field := serviceEditorField{
			credential: spec.name, label: spec.label, optional: spec.optional,
			help: spec.help, placeholder: spec.placeholder, value: edit.value,
			stored: slices.Contains(stored, spec.name), remove: edit.remove,
		}
		if field.stored {
			field.placeholder = "已保存，留空保留"
			if field.help == "" {
				field.help = "凭证已加密保存在系统密钥环中"
			}
		}
		if field.remove {
			field.placeholder, field.value = "保存后清除", ""
		}
		if i == 0 && console != "" {
			field.link = consoleCaption
			field.onLink = func() { v.openKeyPageAsync(v.actions.OpenKeyPage, console) }
		}
		v.renderServiceField(c.Key(spec.name), p, svc, field, locked, func(value string) {
			v.editServiceCredential(svc, spec.name, value)
		})
	}

	if svc == "deepl" {
		baseValue := draftValue(draft.baseURL, savedBaseURL(saved, svc))
		v.renderServiceField(c.Key("baseURL"), p, svc, serviceEditorField{
			label: "Base URL", optional: true, help: "留空使用 DeepL 官方接口，支持填写代理域名或完整接口地址",
			placeholder: "https://api-free.deepl.com", value: baseValue,
		}, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}

	if note, ok := serviceNotes[svc]; ok {
		ui.Text(c, note).FontSize(12).TextColor(p.muted)
	}
}

type serviceEditorField struct {
	inlineHint                                  string
	models                                      []string
	credential, label, help, placeholder, value string
	link                                        string
	onLink                                      func()
	optional, stored, remove                    bool
}

func renderServiceFieldLabel(c *ui.Context, p settingsPalette, label string, optional bool) ui.Element {
	var hint ui.Element
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(p.fg).SingleLine().Ellipsis("…")
		if optional {
			hint = ui.Text(c, "选填").FontSize(12).TextColor(p.muted).SingleLine()
		}
	})
	return hint
}

func (v *View) renderServiceField(c *ui.Context, p settingsPalette, svc string, field serviceEditorField, locked bool, onChange func(string)) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		var hint ui.Element
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Children(func() {
			hint = renderServiceFieldLabel(c, p, field.label, field.optional)
			if field.inlineHint != "" || field.onLink != nil {
				ui.Spacer(c)
			}
			if field.inlineHint != "" {
				ui.Text(c, field.inlineHint).FontSize(11.5).TextColor(p.muted).Margin(0, 8, 0, 0)
			}
			if field.onLink != nil {
				link := ui.ButtonBase(c.Key(field.link)).Label(field.link).Cursor(ui.CursorPointer).
					Disabled(locked).OnClick(field.onLink)
				link.Children(func() {
					text := ui.Text(c, field.link).FontSize(12).FontWeight(500).TextColor(p.accentText).SingleLine()
					if link.Hovered() {
						text.Underline()
					}
				})
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if len(field.models) > 0 {
				renderModelInput(c.Key("model-input"), p, field, locked, onChange)
				return
			}
			input := settingsTextInput(c.Key("input"), &field.value).
				Label("编辑" + field.label).DescribedBy(hint).
				Placeholder(field.placeholder).
				PlaceholderColor(p.placeholder).
				Disabled(locked).
				Grow(1).
				MinWidth(0)
			if field.credential != "" {
				input.Password()
			}
			if input.Changed() && !locked {
				onChange(field.value)
			}
			if field.stored {
				action := "清除"
				if field.remove {
					action = "撤销清除"
				}
				p.button(c.Key("remove"), action, locked, func() {
					v.toggleCredentialRemoval(svc, field.credential)
				}).Label(action + field.label)
			}
		})
		if field.help != "" {
			ui.Text(c, field.help).FontSize(11.5).TextColor(p.muted).SingleLine().Ellipsis("…")
		}
	})
}
