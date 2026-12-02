package bubble

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/mdict"
	"sotto/internal/translate"
)

func TestMDictCardsOpenOneBookAndCopyThatBook(t *testing.T) {
	// Listing additional matches must not allocate a second WebView until
	// the user opens another card, and each copy action belongs to its book.
	cfg := testBubbleConfig()
	cfg.Services.Enabled = []string{"dictionary"}
	cfg.Services.Order = cfg.Services.Enabled
	var opened []string
	v := newBubbleView(1, cfg, bubbleViewActions{newMDictView: func(url string) (*mygo.WebView, error) {
		opened = append(opened, url)
		return nil, errors.New("no native WebView in the tester")
	}})
	v.applyState(BubbleState{ID: 1, Generation: 1, ShowID: 1, SessionID: "word", ReqID: "r", Text: "水", Trigger: "selection", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 600)
	if len(opened) != 0 {
		t.Fatal("created dictionary WebView without a match")
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "r", Service: "dictionary", Text: "水\nwater\nみず", MDict: &translate.MDictResult{
		Hits: []translate.MDictHit{{ID: "oxford", Title: "牛津高阶 · 汉英反查", Word: "水", Text: "水\nwater"}, {ID: "japanese", Title: "日汉双解学习词典", Word: "水", Text: "水\nみず"}},
	}})
	tt.Frame()
	if len(opened) != 1 || opened[0] != mdict.EntryURL("oxford", "水") {
		t.Fatalf("opened = %v", opened)
	}
	if err := tt.Click("折叠 日汉双解学习词典"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 2 || opened[1] != mdict.EntryURL("japanese", "水") {
		t.Fatalf("opened = %v", opened)
	}
	if _, ok := tt.Find("复制 牛津高阶 · 汉英反查 词条"); ok {
		t.Fatal("previous book remained expanded")
	}
	if err := tt.Click("复制 日汉双解学习词典 词条"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); !strings.Contains(got, "みず") || strings.Contains(got, "water") {
		t.Fatalf("copy = %q", got)
	}
}
