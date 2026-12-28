package shared

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A retained modal may reopen after confirmation. Escape must cancel only the new prompt.
func TestConfirmDialogReopens(t *testing.T) {
	open := ui.NewSignal(true)
	confirmed, canceled := 0, 0
	tt := ui.NewTester(func() {
		ConfirmDialog(open, ConfirmDialogOptions{Title: "删除记录", ConfirmLabel: "确认删除", CancelLabel: "取消",
			OnConfirm: func() { confirmed++ }, OnCancel: func() { canceled++ }})
	}, 460, 300)
	defer tt.Close()
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if open.Peek() || confirmed != 1 || canceled != 0 {
		t.Fatal("confirm also canceled or left the dialog open")
	}
	open.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if open.Peek() || confirmed != 1 || canceled != 1 {
		t.Fatal("Escape did not cancel the new dialog")
	}
}
