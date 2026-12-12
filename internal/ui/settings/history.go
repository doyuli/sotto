package settings

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

type historyConfirmation struct {
	next  config.HistorySettings
	count int64
	clear bool
}

func retentionLabel(days int) string {
	if days == 0 {
		return "不限"
	}
	return fmt.Sprintf("%d 天", days)
}

func (v *View) renderHistorySettings(c *ui.Context, p settingsPalette, cfg config.HistorySettings) {
	if v.actions.SaveHistory == nil {
		return
	}
	v.mu.Lock()
	busy := v.historyBusy
	v.mu.Unlock()

	renderSettingsSection(c, p, "翻译历史", "", func() {
		renderSwitchRow(c, p, "记录翻译历史", "原文和译文保存在本机，关闭后仍可查看已有记录", "切换记录翻译历史", cfg.Enabled, true, busy, func(enabled bool) {
			next := cfg
			next.Enabled = enabled
			v.saveHistory(next, 0)
		})
		renderSettingRow(c, p, "保留期限", "从每条原文最近一次翻译起算，过期记录自动删除", true, func() {
			renderSelect(c, p, cfg.RetentionDays, []int{7, 14, 30, 0}, retentionLabel, selectOptions{label: "选择历史保留期限", popup: "历史保留期限选项", width: 100, disabled: busy}, func(days int) {
				next := cfg
				next.RetentionDays = days
				v.saveHistory(next, 0)
			})
		})
		renderSettingRow(c, p, "清空历史", "删除所有已保存的原文和译文", false, func() {
			p.button(c, "清空历史", busy || v.actions.ClearHistory == nil, func() {
				v.mu.Lock()
				v.historyPrompt = &historyConfirmation{clear: true}
				v.mu.Unlock()
			}).Label("清空翻译历史")
		})
	})
}

func (v *View) renderHistoryConfirmation(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	prompt := v.historyPrompt
	v.mu.Unlock()
	if prompt == nil {
		return
	}
	open := true
	cancel := func() {
		v.mu.Lock()
		if v.historyPrompt == prompt {
			v.historyPrompt = nil
		}
		v.mu.Unlock()
	}
	title, message, commit := "缩短保留期限？", fmt.Sprintf("将删除 %d 条原文记录及其译文，且无法恢复", prompt.count), "确认更改"
	if prompt.clear {
		title, message, commit = "清空翻译历史？", "所有原文和译文都将删除，且无法恢复", "确认清空"
	}
	shared.ConfirmDialog(c.Key("history-confirmation"), &open, shared.ConfirmDialogOptions{
		Title:        title,
		Message:      message,
		CancelLabel:  "取消",
		ConfirmLabel: commit,
		Colors: shared.ConfirmDialogColors{
			Dark:   p.dark,
			Panel:  p.panel,
			Border: p.border,
			Text:   p.fg,
			Muted:  p.muted,
		},
		OnCancel: cancel,
		OnConfirm: func() {
			cancel()
			if prompt.clear {
				v.runHistoryChange(config.HistorySettings{}, v.actions.ClearHistory, true)
			} else {
				v.saveHistory(prompt.next, prompt.count)
			}
		},
	})
}

func (v *View) saveHistory(next config.HistorySettings, approved int64) {
	v.runHistoryChange(next, func() error { return v.actions.SaveHistory(next, approved) }, false)
}

func (v *View) runHistoryChange(next config.HistorySettings, action func() error, clearHistory bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.historyBusy {
		return
	}
	v.historyBusy = true
	v.pendingWrites++
	generation := v.windowGeneration
	v.enqueueTaskLocked(func() {
		err := action()
		v.mu.Lock()
		v.historyBusy = false
		v.pendingWrites--
		if v.pendingWrites == 0 && !v.disposed && v.actions.GetSettings != nil {
			v.setSettingsLocked(v.actions.GetSettings())
		} else if !clearHistory {
			if v.actions.GetSettings != nil {
				v.settings.History = v.actions.GetSettings().History
			} else if err == nil {
				v.settings.History = next
			}
		}
		if !v.disposed && generation == v.windowGeneration {
			var confirmation *history.Confirmation
			switch {
			case errors.As(err, &confirmation) && v.activeTab == TabGeneral:
				v.historyPrompt = &historyConfirmation{next: next, count: confirmation.Count}
			case errors.As(err, &confirmation):
				// The preferences were left before the deletion could be confirmed.
			case err != nil && clearHistory:
				v.pendingToast = usermessage.Format("清空翻译历史失败", err)
			case err != nil:
				v.pendingToast = usermessage.Format("保存历史设置失败", err)
			case clearHistory:
				v.pendingToast = "已清空翻译历史"
			}
		}
		disposed := v.disposed
		v.mu.Unlock()
		if !disposed {
			v.invalidate()
		}
	})
}
