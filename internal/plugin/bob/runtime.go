package bob

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"iter"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"

	"sotto/internal/plugin/spec"
	"sotto/internal/usermessage"
)

//go:embed bob.js
var bobAdapter string

var ErrExecution = usermessage.New("Bob 插件调用失败，请检查服务配置或是否使用了未支持的接口")
var tooLarge = usermessage.New("插件数据超过限制")

var adapter = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("bob.js", bobAdapter) })

// Program holds immutable scripts. Each invocation creates its own CommonJS cache.
type Program struct {
	id, version, capability string
	scripts                 map[string]*moejs.Script
}

func Compile(ctx context.Context, m spec.Manifest, names iter.Seq[string], read func(string) ([]byte, error)) (*Program, error) {
	caps := m.Capabilities.Names()
	if len(caps) != 1 {
		return nil, usermessage.New("Bob 插件须声明一项能力")
	}
	p := &Program{id: m.ID, version: m.Version, capability: caps[0], scripts: map[string]*moejs.Script{}}
	for name := range names {
		if !strings.HasSuffix(name, ".js") || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		data, err := read(name)
		if err != nil {
			return nil, err
		}
		body := string(data)
		if name == Entry {
			body += "\n;return {tts:typeof tts==='function'?tts:null,translate:typeof translate==='function'?translate:null,ocr:typeof ocr==='function'?ocr:null,supportLanguages:typeof supportLanguages==='function'?supportLanguages:null,pluginTimeoutInterval:typeof pluginTimeoutInterval==='function'?pluginTimeoutInterval:null}"
		}
		fn, err := moejs.CompileFunction(name, "module,exports,require", body, moejs.FunctionOptions{Context: ctx})
		if err != nil {
			return nil, err
		}
		p.scripts[name] = fn
	}
	return p, nil
}

func (p *Program) Load(rt *moejs.Runtime, resolve func(ref, spec string) (string, error)) (moejs.Value, error) {
	script, err := adapter()
	if err != nil {
		return moejs.Undefined(), err
	}
	init, err := rt.RunScript(script)
	if err != nil {
		return moejs.Undefined(), err
	}
	load := rt.Function("load", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		script := p.scripts[moejs.Arg(args, 0).String()]
		if script == nil {
			return moejs.Undefined(), ErrExecution
		}
		return rt.RunScript(script)
	})
	resolveName := rt.Function("resolve", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		name, err := resolve(moejs.Arg(args, 0).String(), moejs.Arg(args, 1).String())
		if err != nil {
			return moejs.Undefined(), err
		}
		if p.scripts[name] == nil {
			name += ".js"
		}
		return moejs.String(name), nil
	})
	convert := rt.Function("convert", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		op, value := moejs.Arg(args, 0).String(), moejs.Arg(args, 1).String()
		if len(value) > 16<<20 {
			return moejs.Undefined(), tooLarge
		}
		if err := rt.Realm().ChargeMemory(len(value) * 3); err != nil {
			return moejs.Undefined(), err
		}
		if op == "encode" {
			return moejs.String(base64.StdEncoding.EncodeToString([]byte(value))), nil
		}
		if op == "fromBytes" {
			var data []byte
			if json.Unmarshal([]byte(value), &data) != nil {
				return moejs.Undefined(), ErrExecution
			}
			return moejs.String(base64.StdEncoding.EncodeToString(data)), nil
		}
		if op == "concat" {
			var parts [2][]byte
			if json.Unmarshal([]byte(value), &parts) != nil {
				return moejs.Undefined(), ErrExecution
			}
			return moejs.String(base64.StdEncoding.EncodeToString(append(parts[0], parts[1]...))), nil
		}
		data, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return moejs.Undefined(), ErrExecution
		}
		if op == "decode" {
			return moejs.String(string(data)), nil
		}

		if len(data) > 1<<20 {
			return moejs.Undefined(), tooLarge
		}
		out := make([]any, len(data))
		for i, b := range data {
			out[i] = int(b)
		}
		return rt.FromGo(out)
	})
	return rt.CallFunction(init, moejs.Undefined(), load, resolveName, convert, moejs.String(p.id), moejs.String(p.version), moejs.String(p.capability))
}
