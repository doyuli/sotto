package selection

import (
	"context"
	"strings"
)

func isWPSWriter(appID, controlClass string) bool {
	return strings.EqualFold(appID, "wps.exe") && controlClass == "_WwG"
}

func (policy selectionPolicy) forDocumentControl(appID, controlClass string) selectionPolicy {
	if policy == documentViewer && isWPSWriter(appID, controlClass) {
		return nativeReaderOnly
	}
	return policy
}

func readWPSRange(ctx context.Context, property func(string) any) (Selection, error) {
	const wdSelectionNormal = int32(2)
	var start int32
	text, err := readAccessibleRange(ctx, func() (int32, int32, bool) {
		if property("Type") != wdSelectionNormal {
			return 0, 0, false
		}
		from, hasStart := property("Start").(int32)
		to, hasEnd := property("End").(int32)
		return from, to, hasStart && hasEnd
	}, func(from, _ int32) string {
		start = from
		text, _ := property("Text").(string)
		return text
	})
	if err != nil || text == "" {
		return Selection{}, err
	}
	return Selection{Text: text, Via: "wps", rangeStart: start}, nil
}
