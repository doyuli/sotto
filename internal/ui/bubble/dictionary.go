package bubble

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

func (v *bubbleView) renderDictionary(p bubblePalette, service string, entry *translate.DictionaryEntry, ready bool) {
	scale := shared.BodyFontScale(v.settings.Appearance.BodyFontSize)
	ui.Text(entry.Word).Style(s.FontSize(16*scale), s.FontWeight(s.Bold), s.TextColor(p.fg), s.SelectionColor(p.selection)).Selectable()
	ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		hasAudio := false
		for _, pron := range entry.Pronunciations {
			ui.Row().Key(pron.Accent).Style(s.Align(s.Center), s.Gap(2)).Children(func() {
				label := pron.Transcription()
				if label == "" {
					label = pron.Accent
				}
				ui.Text(label).Style(s.FontSize(12*scale), s.TextColor(p.muted), s.SelectionColor(p.selection)).Selectable()
				if pron.AudioURL != "" {
					hasAudio = true
					label := "播放发音"
					if pron.Accent != "" {
						label = "播放" + pron.Accent + "音"
					}
					v.renderPlaybackButton(p, "audio:"+service+":"+pron.Accent, label, label, ready, func(_ func(bool), done func(error)) func() {
						if v.actions.playAudio == nil {
							return nil
						}
						return v.actions.playAudio(pron.AudioURL, done)
					})
				}
			})
		}
		if !hasAudio {
			v.renderSpeakButton(p, "word:"+service, "朗读单词", "朗读单词", entry.Word, "en", ready)
		}
	})
	var spans []ui.Span
	for i, d := range entry.Definitions {
		if i > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		if d.Label != "" {
			spans = append(spans, ui.Span{Text: d.Label + "  ", Style: s.Of(s.FontSize(12*scale), s.TextColor(p.muted))})
		}
		spans = append(spans, ui.Span{Text: d.Text})
	}
	ui.Spans(spans).Style(s.FontSize(config.DefaultBodyFontSize*scale), s.LineHeight(design.BubbleResultLineHeight), s.TextColor(p.fg), s.SelectionColor(p.selection)).Selectable()
	if len(entry.Examples) > 0 {
		ui.Text("例句").Style(s.FontSize(12*scale), s.TextColor(p.muted))
		for _, ex := range entry.Examples {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(ex.Source).Style(s.FontSize(config.DefaultBodyFontSize*scale), s.TextColor(p.fg), s.SelectionColor(p.selection)).Selectable()
				if ex.Translation != "" {
					ui.Text(ex.Translation).Style(s.FontSize(13*scale), s.TextColor(p.muted), s.SelectionColor(p.selection)).Selectable()
				}
			})
		}
	}
}
