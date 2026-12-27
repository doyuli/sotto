package spec

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

// A nil pointer means the plugin does not provide this capability.
type Capabilities struct {
	Translate *TranslateCapability `json:"translate,omitzero"`
	OCR       *OCRCapability       `json:"ocr,omitzero"`
	TTS       *TTSCapability       `json:"tts,omitzero"`
}

type TranslateCapability struct{}
type OCRCapability struct{}
type TTSCapability struct {
	MaxChars int `json:"maxChars"`
}

func (c Capabilities) Names() []string {
	names := make([]string, 0, 3)
	if c.Translate != nil {
		names = append(names, "translate")
	}
	if c.OCR != nil {
		names = append(names, "ocr")
	}
	if c.TTS != nil {
		names = append(names, "tts")
	}
	return names
}

func (m Manifest) Has(name string) bool {
	return slices.Contains(m.Capabilities.Names(), name)
}

// Bob categories and both manifest forms start with the same defaults.
func SingleCapability(name string) (Capabilities, error) {
	var c Capabilities
	_, err := c.declare(name)
	return c, err
}

func (c *Capabilities) declare(name string) (any, error) {
	if slices.Contains(c.Names(), name) {
		return nil, usermessage.New("插件能力不能重复声明")
	}
	switch name {
	case "translate":
		c.Translate = &TranslateCapability{}
		return c.Translate, nil
	case "ocr":
		c.OCR = &OCRCapability{}
		return c.OCR, nil
	case "tts":
		c.TTS = &TTSCapability{MaxChars: synthesis.MaxChars}
		return c.TTS, nil
	default:
		return nil, usermessage.New(fmt.Sprintf("无法识别插件能力 %.64q，仅支持 translate、ocr 和 tts", name))
	}
}

// Both forms contain a sequence of names. Only object keys are followed
// by options, decoded on the same stream to preserve strict field checks.
func (c *Capabilities) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	start, err := d.ReadToken()
	if err != nil {
		return err
	}
	kind := start.Kind()
	if kind != '[' && kind != '{' {
		return usermessage.New("capabilities 须为数组或对象")
	}
	var next Capabilities
	for d.PeekKind() == '"' {
		token, err := d.ReadToken()
		if err != nil {
			return err
		}
		options, err := next.declare(token.String())
		if err != nil {
			return err
		}
		if kind == '{' {
			if d.PeekKind() != '{' {
				return usermessage.New("每项插件能力的配置须为对象，无需配置时请填写 {}")
			}
			if err := json.UnmarshalDecode(d, options, json.RejectUnknownMembers(true)); err != nil {
				return err
			}
		}
	}
	end, err := d.ReadToken()
	if err != nil {
		return err
	}
	if end.Kind() != ']' && end.Kind() != '}' {
		return usermessage.New("capabilities 数组只能包含能力名称")
	}
	if tts := next.TTS; tts != nil && (tts.MaxChars < 1 || tts.MaxChars > synthesis.MaxChars) {
		return usermessage.New(fmt.Sprintf("capabilities.tts.maxChars 须为 1 至 %d 的整数", synthesis.MaxChars))
	}
	*c = next
	return nil
}
