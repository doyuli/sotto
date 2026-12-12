package settings

import (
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
}

var serviceCredentialFields = map[string][]serviceCredentialField{
	"deepl":       {{name: keys.DeeplKey, label: "API Key", placeholder: "免费版以 :fx 结尾"}},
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
		{name: keys.AzureRegion, label: "区域", placeholder: "如 eastasia"},
	},
	"magpie":          nil,
	"google":          nil,
	"index-translate": nil,
	"youdaoweb":       nil,
	"dictionary":      nil,
}

var serviceNotes = map[string]string{
	"siliconflow": "需实名认证，费用及限流以平台为准",
	"zhipu":       "费用及限流以平台为准",
	"baidu":       "需开通「通用文本翻译」",
	"volcengine":  "需开通「机器翻译」并授权 Access Key",
}

var defaultServiceSettings = config.Default().Services

// A compatible gateway issues its own keys. Only link to OpenAI for the default endpoint.
func hasServiceConsole(services config.ServiceSettings, svc string, draft serviceDraft) bool {
	if !config.IsOpenAICompatibleID(svc) {
		return true
	}
	base := ""
	if opts := services.OpenAIOptionsFor(svc); opts != nil {
		base = opts.BaseURL
	}
	if draft.baseURL != nil {
		base = strings.TrimSpace(*draft.baseURL)
	}
	return base == "" || strings.TrimRight(base, "/") == defaultServiceSettings.Find("openai").BaseURL
}

func (v *View) renderConnectionFields(c *ui.Context, p settingsPalette, svc string, saved config.ServiceSettings, draft serviceDraft, stored []string, magpie magpieStatus, locked bool) {
	if config.IsOpenAICompatibleID(svc) {
		nameValue, baseValue := "", ""
		if opts := saved.OpenAIOptionsFor(svc); opts != nil {
			nameValue, baseValue = opts.Name, opts.BaseURL
		}
		if draft.name != nil {
			nameValue = *draft.name
		}
		namePlaceholder := "OpenAI 兼容"
		if svc == "openai" {
			namePlaceholder = "OpenAI"
		}
		v.renderServiceField(c.Key("name"), p, svc, serviceEditorField{
			label: "服务名称", help: "显示在左侧列表、译文卡片与历史记录中",
			placeholder: namePlaceholder, value: nameValue,
		}, locked, func(value string) { v.editServiceName(svc, value) })

		if draft.baseURL != nil {
			baseValue = *draft.baseURL
		}
		v.renderServiceField(c.Key("baseURL"), p, svc, serviceEditorField{
			label: "Base URL", help: "OpenAI 兼容接口地址，如 https://api.openai.com/v1",
			placeholder: defaultServiceSettings.Find("openai").BaseURL, value: baseValue,
		}, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}

	if svc == "magpie" {
		v.renderMagpieOptions(c.Key("magpie"), p, saved.MagpieOptions(), draft, magpie, locked)
	} else if model := saved.Model(svc); config.IsOpenAICompatibleID(svc) || model != nil {
		value := ""
		if model != nil {
			value = *model
		}
		if draft.model != nil {
			value = *draft.model
		}
		placeholder := defaultServiceSettings.Find("openai").Model
		if def := defaultServiceSettings.Model(svc); def != nil {
			placeholder = *def
		}
		v.renderServiceField(c.Key("model"), p, svc, serviceEditorField{
			label: "模型", help: "留空恢复默认模型",
			placeholder: placeholder, value: value,
		}, locked, func(value string) { v.editServiceModel(svc, value) })
	}

	for i, field := range credentialFieldsFor(svc) {
		isStored := slices.Contains(stored, field.name)
		edit := draft.credentials[field.name]
		value := edit.value
		help := ""
		if field.name == keys.AzureRegion {
			help = "可选，全局资源留空"
		} else if isStored {
			help = "凭证已加密保存在系统密钥环中"
		}
		placeholder := field.placeholder
		if isStored {
			placeholder = "已保存，留空保留"
		}
		if edit.remove {
			placeholder = "保存后清除"
			value = ""
		}
		v.renderServiceField(c.Key(field.name), p, svc, serviceEditorField{
			credential: field.name, label: field.label, help: help, placeholder: placeholder, value: value,
			stored: isStored, remove: edit.remove, console: i == 0 && hasServiceConsole(saved, svc, draft),
		}, locked, func(value string) { v.editServiceCredential(svc, field.name, value) })
	}

	if note, ok := serviceNotes[svc]; ok {
		ui.Text(c, note).FontSize(12).TextColor(p.muted)
	}
}

type serviceEditorField struct {
	credential, label, help, placeholder, value string
	stored, remove, console                     bool
}

func (v *View) renderServiceField(c *ui.Context, p settingsPalette, svc string, field serviceEditorField, locked bool, onChange func(string)) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, field.label).FontSize(13).FontWeight(500).TextColor(p.fg)
			if field.console {
				ui.Spacer(c)
				target := svc
				if config.IsOpenAICompatibleID(svc) {
					target = "openai"
				}
				const caption = "前往控制台获取凭证"
				link := ui.ButtonBase(c.Key("console")).Label(caption).Cursor(ui.CursorPointer).
					OnClick(func() { v.openKeyPageAsync(target) })
				link.Children(func() {
					text := ui.Text(c, caption).FontSize(12).FontWeight(500).TextColor(p.accentText).SingleLine()
					if link.Hovered() {
						text.Underline()
					}
				})
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			input := settingsTextInput(c.Key("input"), &field.value).
				Label("编辑" + field.label).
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
