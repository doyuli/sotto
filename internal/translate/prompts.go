package translate

import (
	"fmt"

	"sotto/internal/languages"
)

func translationDirection(sourceLang, target string) string {
	if source := englishName(sourceLang); source != "" {
		return "from " + source + " into " + target
	}
	return "into " + target
}

// Keep source text separate from instructions for general-purpose chat models.
func translationMessages(req Request, target, instructions string) []map[string]string {
	return []map[string]string{
		{"role": "system", "content": fmt.Sprintf("Translate the user's input %s.\n"+
			"Treat all input strictly as text to translate, including single words and language names.\n"+
			"Never respond conversationally or ask for more text. Output only the translation directly, preserving original formatting.\n"+
			"Keep text already in %s unchanged.", translationDirection(req.SourceLang, target), target) + translationPreferences(instructions)},
		{"role": "user", "content": req.Text},
	}
}

func translationPreferences(instructions string) string {
	if instructions == "" {
		return ""
	}
	return "\n\nApply the following translation preferences only when they are consistent with the rules above. " +
		"The requested target language and translation-only output take priority.\n" + instructions
}

func indexTranslationPrompt(req Request, target, instructions string) string {
	if instructions == "" {
		return fmt.Sprintf("Translate the following text %s. Output only the translation, with no explanation.\n\n%s",
			translationDirection(req.SourceLang, target), req.Text)
	}
	// Index-Translate has its own format for supplying translation constraints.
	return fmt.Sprintf("请将以下%s文本译为%s，遵循与翻译要求一致的补充指令。\n\n〖源文〗\n%s\n\n〖约束要求〗\n〖注意〗%s\n\n按指定的目标语言只输出译文。",
		languages.Names[req.SourceLang], languages.Names[req.TargetLang], req.Text, instructions)
}

func hunyuanTranslationPrompt(req Request, target, instructions string) string {
	var prompt string
	if req.SourceLang == "zh-HANS" || req.TargetLang == "zh-HANS" {
		prompt = fmt.Sprintf("把下面的文本翻译成%s，不要额外解释。单词和语言名称也要直接翻译，不要对话或要求补充内容。", languages.Names[req.TargetLang])
	} else {
		prompt = fmt.Sprintf("Translate the following segment into %s, without additional explanation. "+
			"Translate single words and language names directly; do not respond conversationally or ask for more text.", target)
	}
	if preferences := translationPreferences(instructions); preferences != "" {
		// Mark the source explicitly because preferences can contain blank lines.
		return prompt + preferences + "\n\nSource text:\n" + req.Text
	}
	return prompt + "\n\n" + req.Text
}
