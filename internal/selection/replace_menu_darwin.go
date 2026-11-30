//go:build darwin

package selection

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

var (
	axPerformAction         func(uintptr, objc.ID) int32
	cfArrayMenuTypeID       func() uint64
	cfBooleanMenuTypeID     func() uint64
	cfNumberMenuTypeID      func() uint64
	errMacPasteMenuDisabled = errors.New("standard paste menu is disabled")
)

const axActionUnsupported = -25206

var loadMacPasteMenu = sync.OnceValue(func() error {
	if err := macnative.Bind("CoreFoundation",
		macnative.Symbol{Target: &cfArrayMenuTypeID, Name: "CFArrayGetTypeID"},
		macnative.Symbol{Target: &cfBooleanMenuTypeID, Name: "CFBooleanGetTypeID"},
		macnative.Symbol{Target: &cfNumberMenuTypeID, Name: "CFNumberGetTypeID"}); err != nil {
		return err
	}
	return macnative.Bind("ApplicationServices",
		macnative.Symbol{Target: &axPerformAction, Name: "AXUIElementPerformAction"})
})

// Only inspect the standard menu bar hierarchy, with a separate search budget.
// A missing or ambiguous menu should not delay the existing direct write path.
func findMacPasteMenu(ctx context.Context, app uintptr) uintptr {
	if loadMacPasteMenu() != nil {
		return 0
	}
	search, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	if setAXSelectionTimeout(search, app) != nil {
		return 0
	}
	var bar uintptr
	code := axAttribute(app, macnative.String("AXMenuBar"), &bar)
	if bar == 0 {
		return 0
	}
	defer cfRelease(bar)
	if code != 0 || cfTypeID(bar) != axElementID() {
		return 0
	}
	return searchMacPasteMenu(search, bar, 3)
}

func searchMacPasteMenu(ctx context.Context, node uintptr, depth int) uintptr {
	if cfTypeID(node) != axElementID() || setAXSelectionTimeout(ctx, node) != nil {
		return 0
	}
	if depth == 0 {
		if isMacPasteMenuItem(node) {
			role, _ := axStringAttribute(node, "AXRole")
			if role == "AXMenuItem" && ctx.Err() == nil {
				return cfRetainAX(node)
			}
		}
		return 0
	}
	var children uintptr
	code := axAttribute(node, macnative.String("AXChildren"), &children)
	if children == 0 {
		return 0
	}
	defer cfRelease(children)
	if code != 0 || cfTypeID(children) != cfArrayMenuTypeID() ||
		objc.Send[uint64](objc.ID(children), macnative.Sel("count")) > 128 {
		return 0
	}
	items := macnative.Items(objc.ID(children))
	// The Edit menu is usually fourth, after the app and File menus.
	if depth == 3 && len(items) > 3 {
		items[0], items[3] = items[3], items[0]
	}
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		if found := searchMacPasteMenu(ctx, uintptr(item), depth-1); found != 0 {
			return found
		}
	}
	return 0
}

func isMacPasteMenuItem(node uintptr) bool {
	id, code := axStringAttribute(node, "AXIdentifier")
	if code != 0 && code != axAttributeUnsupported && code != axNoValue {
		return false
	}
	if id == "paste:" {
		return true
	}
	title, _ := axStringAttribute(node, "AXTitle")
	switch title {
	case "Paste", "粘贴", "貼上", "贴上", "ペースト":
	default:
		return false
	}
	key, _ := axStringAttribute(node, "AXMenuItemCmdChar")
	if !strings.EqualFold(key, "v") {
		return false
	}
	var modifiers uintptr
	code = axAttribute(node, macnative.String("AXMenuItemCmdModifiers"), &modifiers)
	if modifiers == 0 {
		return false
	}
	defer cfRelease(modifiers)
	return code == 0 && cfTypeID(modifiers) == cfNumberMenuTypeID() &&
		objc.Send[uint64](objc.ID(modifiers), macnative.Sel("unsignedLongLongValue")) == 0
}

func macPasteMenuEnabled(menu uintptr) (bool, error) {
	var value uintptr
	code := axAttribute(menu, macnative.String("AXEnabled"), &value)
	if value != 0 {
		defer cfRelease(value)
		if code == 0 && cfTypeID(value) == cfBooleanMenuTypeID() {
			return objc.Send[bool](objc.ID(value), macnative.Sel("boolValue")), nil
		}
	}
	return false, errors.New("could not read paste menu availability")
}
