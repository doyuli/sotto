package selection

import (
	"context"
	"strings"
)

func isWPSWriter(appID string, class func() string) bool {
	return strings.EqualFold(appID, "wps.exe") && class() == "_WwG"
}

// A Word-compatible Selection can expose text at a caret or for an object.
// Verify the range type and offsets on both sides of the text read.
func readWordRange(ctx context.Context, property func(string) any) (Selection, error) {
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
	return Selection{Text: text, Via: "nativeom", rangeStart: start}, nil
}
