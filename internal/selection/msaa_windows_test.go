//go:build windows

package selection

import (
	"testing"

	"github.com/go-ole/go-ole"
)

func TestMSAAObjectSelection(t *testing.T) {
	// Empty selections must leave copy available. A file or collection
	// must not be treated as a text range, even in a custom viewer.
	for _, tc := range []struct {
		kind   ole.VT
		value  int64
		object bool
	}{
		{ole.VT_EMPTY, 0, false},
		{ole.VT_I4, 0, true}, // CHILDID_SELF
		{ole.VT_I4, 3, true},
		{ole.VT_DISPATCH, 0, false},
		{ole.VT_DISPATCH, 1, true},
		{ole.VT_UNKNOWN, 1, true},
	} {
		if got := msaaObjectSelection(ole.NewVariant(tc.kind, tc.value)); got != tc.object {
			t.Errorf("selection %v/%d classified as object=%t", tc.kind, tc.value, got)
		}
	}
}

func TestAccessibleObjectFromWindowSymbol(t *testing.T) {
	if err := procAccessibleObjectFromWindow.Find(); err != nil {
		t.Fatal(err)
	}
}
