//go:build darwin

package selection

import "testing"

func TestMacSelectionSymbols(t *testing.T) {
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadCopy(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	if err := loadMacPaste(); err != nil {
		t.Fatal(err)
	}
}
