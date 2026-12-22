package platform

// SelectionToolbar is one presentation of a reusable, nonactivating window.
// Windows handles mouse presses outside MyGo to preserve the editor's focus.
type SelectionToolbar struct {
	Actions []string
	Click   func(int)
}

func (t SelectionToolbar) index(x, width int) int {
	if x < 0 || x >= width || len(t.Actions) == 0 {
		return -1
	}
	return x * len(t.Actions) / width
}

// Bind on mouse-down so a later release or queued callback cannot pick up
// the handler from another presentation, even when both have the same width.
func (t SelectionToolbar) bind(index int) func() {
	if index < 0 || index >= len(t.Actions) || t.Click == nil {
		return nil
	}
	return func() { t.Click(index) }
}
