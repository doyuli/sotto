package youdaoweb

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"sotto/internal/service"
)

func TestYoudaoWebWordUsesDictionaryEndpoint(t *testing.T) {
	// A dictionary lookup must never send the word through the web translator.
	for _, tc := range []struct {
		name string
		body string
		want service.Result
	}{
		{
			name: "entry with both accents",
			body: `{"ec":{"word":{"usphone":"ˈklæsɪkl","ukphone":"ˈklæsɪkəl","ukspeech":"classical&type=1","usspeech":"classical&type=2","trs":[{"pos":"adj.","tran":"古典的"},{"tran":"经典的"}]}},"blng_sents_part":{"sentence-pair":[{"sentence":"Classical music.","sentence-eng":"<b>Classical</b> music.","sentence-translation":"古典音乐。"},{"sentence":"  "}]}}`,
			want: service.Result{Service: "youdaoweb", Text: "classical\n英 /ˈklæsɪkəl/  美 /ˈklæsɪkl/\nadj. 古典的\n经典的\n\n例句\nClassical music.\n古典音乐。", Dictionary: &service.DictionaryEntry{
				Word:        "classical",
				Definitions: []service.DictionaryDefinition{{Label: "adj.", Text: "古典的"}, {Text: "经典的"}},
				Examples:    []service.Example{{Source: "Classical music.", Translation: "古典音乐。"}},
				Pronunciations: []service.Pronunciation{
					{Accent: "英", IPA: "ˈklæsɪkəl", AudioURL: "https://dict.youdao.com/dictvoice?audio=classical&type=1"},
					{Accent: "美", IPA: "ˈklæsɪkl", AudioURL: "https://dict.youdao.com/dictvoice?audio=classical&type=2"},
				},
			}},
		},
		{
			name: "entry with only UK phonetic",
			body: `{"ec":{"word":{"ukphone":" ˈklæsɪkəl ","trs":[{"tran":"古典的"}]}}}`,
			want: service.Result{Service: "youdaoweb", Text: "classical\n英 /ˈklæsɪkəl/\n古典的", Dictionary: &service.DictionaryEntry{
				Word:        "classical",
				Definitions: []service.DictionaryDefinition{{Text: "古典的"}}, Pronunciations: []service.Pronunciation{{Accent: "英", IPA: "ˈklæsɪkəl"}},
			}},
		},
		{
			name: "entry without phonetic",
			body: `{"ec":{"word":{"trs":[{"tran":"古典的"}]}}}`,
			want: service.Result{Service: "youdaoweb", Text: "classical\n古典的", Dictionary: &service.DictionaryEntry{Word: "classical", Definitions: []service.DictionaryDefinition{{Text: "古典的"}}}},
		},
		{
			name: "entry missing",
			body: `{"meta":{"isHasSimpleDict":"0"}}`,
			want: service.Result{Service: "youdaoweb", Err: "有道词典未找到该词条"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/jsonapi_s" ||
					r.URL.Query().Get("doctype") != "json" || r.URL.Query().Get("jsonversion") != "4" {
					t.Errorf("unexpected dictionary request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				want := url.Values{"q": {"classical"}, "le": {"en"}, "client": {"web"}, "t": {"6"},
					"keyfrom": {"webdict"}, "sign": {"5537e0e0a47bb19d364384fdfb543a92"}}
				if !reflect.DeepEqual(r.PostForm, want) {
					t.Errorf("dictionary form = %v, want %v", r.PostForm, want)
				}
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			y := Provider{Client: srv.Client(), Endpoint: srv.URL, Homepage: srv.URL}
			result, err := y.Translate(t.Context(), service.Request{Text: "classical", SourceLang: "auto", TargetLang: "zh-HANS"}, service.Connection{})
			if err != nil {
				result.Service = y.Definition().ID
				result.Err = service.UserMessage(err)
			}
			if !reflect.DeepEqual(result, tc.want) {
				t.Fatalf("results = %+v, want %+v", result, tc.want)
			}
		})
	}
}
