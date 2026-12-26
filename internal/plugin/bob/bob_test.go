package bob_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"sotto/internal/plugin"
)

// Exercise the public import path, including ZIP validation and format selection.
func install(t *testing.T, files map[string]string, network string) plugin.Binding {
	t.Helper()
	name := filepath.Join(t.TempDir(), "sample.bobplugin")
	var archive bytes.Buffer
	fs := fstest.MapFS{}
	for path, content := range files {
		fs[path] = &fstest.MapFile{Data: []byte(content)}
	}
	w := zip.NewWriter(&archive)
	if err := w.AddFS(fs); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := plugin.Read(name, "0.4.5")
	if err != nil {
		t.Fatal(err)
	}
	plugin.Publish(p.Prefix(), p, network)
	t.Cleanup(plugin.Close)
	return p.Bind("")
}

func TestBobCompatibility(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			io.WriteString(w, "世")
			w.(http.Flusher).Flush()
			io.WriteString(w, "界")
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	b := install(t, map[string]string{
		"info.json": `{"name":"Demo","identifier":"sample","category":"translate","version":"1.0","options":[{"identifier":"token","type":"text","title":"Token"}]}`,
		"main.js": `const lib=require("./lib/a");function translate(q,complete){
 if(q.to!=="zh-Hans"||$option.token!=="ok"||lib!==require("./lib/a"))throw Error()
 $http.request({url:q.text,handler:async resp=>{
 if(!resp.data.ok)throw Error()
 let out=lib.start
 await $http.streamRequest({url:q.text+"/stream",streamHandler(s){out+=s.rawData.toUTF8();q.onStream({result:{toParagraphs:[out]}})}})
 complete({result:{content:{text:out},from:"zh-Hans"}})
 q.onCompletion({result:{toParagraphs:["ignored"]}})
 }})
 }`,
		"lib/a.js": `module.exports=require("../start.js")`,
		"start.js": `exports.start=$data.fromByteArray([65]).toUTF8()`,
	}, server.URL)
	var latest string
	r, err := b.Run(t.Context(), "translate", map[string]any{"text": server.URL, "to": "zh-HANS"}, map[string]string{"token": "ok"}, func(text string) { latest = text })
	if err != nil || r.Text != "A世界" || latest != r.Text || r.DetectedLang != "zh-HANS" {
		t.Fatal(r, err, latest)
	}
	o := install(t, map[string]string{
		"info.json": `{"name":"Demo","identifier":"ocr","category":"ocr","version":"1"}`,
		"main.js":   `exports.ocr=q=>$timer.schedule({interval:0,handler:()=>q.onCompletion({result:{regionInfos:[{paragraphInfos:[{texts:[{text:q.image.toUTF8(),boundingBox:{points:[{x:.1,y:.1},{x:1,y:.1},{x:1,y:1},{x:.1,y:1}]}}]}]}]}})})`,
	}, "")
	r, err = o.Run(t.Context(), "ocr", map[string]any{"image": map[string]any{"base64": "YWJj", "width": 100, "height": 20}}, nil, nil)
	if err != nil || len(r.Lines) != 1 || r.Lines[0].Text != "abc" || !slices.Equal(r.Lines[0].Box, []float64{10, 2, 100, 2, 100, 20, 10, 20}) {
		t.Fatal(r, err)
	}
}
