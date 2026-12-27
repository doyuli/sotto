package bubble

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

func (v *bubbleView) renderDictionary(c *ui.Context, p bubblePalette, service string, entry *translate.DictionaryEntry, ready bool) {
	scale := shared.BodyFontScale(v.settings.Appearance.BodyFontSize)
	ui.Text(c, entry.Word).FontSize(16 * scale).Bold().TextColor(p.fg).Selectable().SelectionColor(p.selection)
	ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
		hasAudio := false
		for _, pron := range entry.Pronunciations {
			ui.Row(c.Key(pron.Accent)).AlignItems(ui.Center).Gap(2).Children(func() {
				label := pron.Transcription()
				if label == "" {
					label = pron.Accent
				}
				ui.Text(c, label).FontSize(12 * scale).TextColor(p.muted).Selectable().SelectionColor(p.selection)
				if pron.AudioURL != "" {
					hasAudio = true
					label := "播放发音"
					if pron.Accent != "" {
						label = "播放" + pron.Accent + "音"
					}
					v.renderPlaybackButton(c.Key("play"), p, "audio:"+service+":"+pron.Accent, label, label, ready, func(_ func(bool), done func(error)) func() {
						if v.actions.playAudio == nil {
							return nil
						}
						return v.actions.playAudio(pron.AudioURL, done)
					})
				}
			})
		}
		if !hasAudio {
			v.renderSpeakButton(c.Key("speak"), p, "word:"+service, "朗读单词", "朗读单词", entry.Word, "en", ready)
		}
	})
	var spans []ui.Span
	for i, d := range entry.Definitions {
		if i > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		if d.Label != "" {
			spans = append(spans, ui.Span{Text: d.Label + "  ", Size: 12 * scale, Color: p.muted})
		}
		spans = append(spans, ui.Span{Text: d.Text})
	}
	ui.RichText(c, spans...).FontSize(config.DefaultBodyFontSize * scale).LineHeight(design.BubbleResultLineHeight).TextColor(p.fg).Selectable().SelectionColor(p.selection)
	if len(entry.Examples) > 0 {
		ui.Text(c, "例句").FontSize(12 * scale).TextColor(p.muted)
		for _, ex := range entry.Examples {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, ex.Source).FontSize(config.DefaultBodyFontSize * scale).TextColor(p.fg).Selectable().SelectionColor(p.selection)
				if ex.Translation != "" {
					ui.Text(c, ex.Translation).FontSize(13 * scale).TextColor(p.muted).Selectable().SelectionColor(p.selection)
				}
			})
		}
	}
}
