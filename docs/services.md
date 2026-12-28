# Adding a translation or online OCR service

For an HTTP translator with an editable URL and optional token, start with [DeepLX](../internal/providers/deeplx). For a fixed cloud OCR service, see [Tencent](../internal/providers/tencent/ocr.go) and [its test](../internal/providers/tencent/ocr_test.go). Add a package with its tests, then import it and add one entry in [builtin.go](../internal/providers/builtin.go). Ordinary services need no changes to settings, keyring, backup or dispatch code.

## Where things live

```text
internal/
  service/                 Translation types, prompts, results and scoped credentials
    recognition/           Online OCR definition, request, connection, result and errors
  providers/
    builtin.go             Translations(library) and OCRProviders()
    deeplx/                provider.go and provider_test.go
    dictionary/            Offline lookup, fallback and translation results
    openai/                translate.go and vision.go, each with its own tests
    baidu/                 translate.go, ocr.go and tests, including the shared limiter
    internal/
      chat/                Messages, HTTP, response limits, activity timers and SSE
      httpx/               Short requests, URL checks, Retry-After and safe errors
      langcode/            Only codes shared by multiple protocols
      ocrwire/             Bounded POST, safe status handling and cloud geometry
      testhttp/            HTTP fixtures used only by tests
  translate/               Translation scheduling, connection assembly, progress and chunking
  dictionary/
    ecdict/                Embedded English dictionary and shared lookup index
    mdict/                 Imported dictionaries, resources and preview documents
  ocr/                     Crop encoding, probes, engine lifetime and native OCR
    pipeline/              Platform-independent line geometry and layout
```

- A **provider** defines a protocol and its capabilities. Keep definitions deterministic and cheap. Reading the catalog must never contact a gateway, open a dictionary or fetch credentials.
- An **instance** is a saved row with a stable ID. Each [config.Service](../internal/config/config.go) or [config.OCRService](../internal/config/ocr.go) owns its settings. The dispatcher checks the ID and declared provider together before selecting an implementation. Several rows may share one implementation.
- A **connection** is the effective options and provider-local credentials for one operation. The app coordinates settings and credential reads under `configWriteMu`. [Translation](../internal/translate/connection.go) resolves defaults, mode and instructions once per selected instance and reuses the snapshot across chunks. [OCR](../internal/ocr/online.go) validates the selected service before encoding and rechecks it at credential lookup. Never store a connection on a shared receiver.

Configuration and scheduling both consume the explicit lists in `providers`. That package imports implementations. Implementations depend on [service](../internal/service), [recognition](../internal/service/recognition) and small protocol helpers. Keep those dependencies one-way, including in provider tests. No provider needs an application controller, settings, key store, UI, sibling provider or registry import. Go restricts `providers/internal` to the provider tree.

## Translation walkthrough

Create `internal/providers/<name>/provider.go`. Use a stable ID and a Chinese display label where appropriate. This is [DeepLX's definition](../internal/providers/deeplx/provider.go) with form hints omitted.

```go
var languageCodes = service.LanguageCodes{
    Source: langcode.DeepLBase("auto"),
}

func (Provider) Definition() service.ServiceDefinition {
    return service.ServiceDefinition{
        ID: "deeplx", Name: "DeepLX", Languages: &languageCodes,
        Address: service.AddressField{
            Label: "接口地址", Required: true, Resolve: resolveEndpoint,
        },
        Credentials: service.CredentialFields{
            {Name: "token", Label: "Token", Optional: true},
        },
    }
}
```

1. Implement `Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error)`. Use `req.Text`, `req.SourceLang` and `req.TargetLang`. The dispatcher chooses the cleaned chunk or full original text before calling the provider. Retry selection, preprocessing errors and the original document remain in `translate.Request`.
2. Put the resolver beside the implementation. DeepLX calls `resolveEndpoint(conn.BaseURL)` for the same validation as the editor. It uses `httpx.ParseURL` for scheme and host checks and supplies `/translate` on an empty or root path. Keep custom proxy paths and escaped segments intact. URLs are ordinary settings data. Warn users when a legacy URL can include credentials and prefer a separate secret field.
3. Use `http.NewRequestWithContext`, close response bodies, and bound reads. [httpx](../internal/providers/internal/httpx/http.go) provides `Client`, `ReadResponse` (1 MiB), `StatusError`, `CodeError` and cancelable `WaitRetry`. The provider chooses retryable statuses and the attempt limit. Read `conn.Credentials["token"]` and omit the authorization header when empty. Avoid raw response bodies, request URLs and secrets in user-visible errors.
4. Return `service.Result{Text: text, DetectedLang: code}` and an error when appropriate. Use app language codes for detected language. Unknown detections map to the empty string. The dispatcher assigns the instance ID and task mode. Implement [StreamingTranslator](../internal/service/translation.go) only for streaming, with synchronous cumulative updates and a final result that retains accepted text on failure.
5. Register the value, for example `deeplx.Provider{}`, in `providers.Translations`. Position determines fresh-install order. Set `EnabledByDefault` only when intended. Existing installations keep their order and append missing built-ins disabled. Leave the frozen v1 migration list unchanged.

Put a local HTTP test in the same package. This example runs in `package deeplx` with `io`, `net/http`, `net/http/httptest`, `testing` and `sotto/internal/service`.

```go
func TestTokenAndPath(t *testing.T) {
    server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/translate" || r.Header.Get("Authorization") != "Bearer fixture" {
            t.Error("unexpected route or authorization")
        }
        io.WriteString(w, `{"code":200,"data":"你好","source_lang":"EN"}`)
    }))
    defer server.Close()

    conn := service.Connection{
        ServiceOptions: service.ServiceOptions{BaseURL: server.URL},
        Credentials: service.Credentials{"token": "fixture"},
    }
    req := service.Request{Text: "hello", SourceLang: "auto", TargetLang: "zh-HANS"}
    got, err := (Provider{Client: server.Client()}).Translate(t.Context(), req, conn)
    if err != nil || got.Text != "你好" || got.DetectedLang != "en" {
        t.Fatalf("got %+v, err %v", got, err)
    }
}
```

See [provider_test.go](../internal/providers/deeplx/provider_test.go) for the no-token path, query compatibility, authentication errors and retries.

### Multiple instances and prompts

The built-in row uses `ID`. The protocol ID defaults to that ID unless `Provider` overrides it. [OpenAI](../internal/providers/openai/translate.go) uses `openai`, `openai-compatible` and `InstancePrefix: "openai-"`. Supply a unique prefix, `InstanceName`, `InstanceHint` and `InstanceHelp`. Avoid overlaps with other IDs and prefixes, including the reserved `ocr-` namespace. The editor calls `config.NewInstanceID`. A new instance must supply its own editable address. Only the built-in inherits a default URL.

Each row can have its own name, model, credentials, prompts, enabled flag and manual policy. Declare `Defaults`, `Model`, `Instructions` and `Modes` as supported. Use `ModeFilter` for model-dependent restrictions. Translation inherits global preferences only when its local instruction is empty. Other modes use their own instructions. Retries and minimal mode select one instance.

### Shared protocols

- [Chat](../internal/providers/internal/chat) serves OpenAI, SiliconFlow, Zhipu, Index Translate and Magpie. Call `chat.Prepare(req, conn, label, nil)`, optionally set `prompt.MapError` and `prompt.TrimQuotes`, then call `prompt.Complete(ctx, client, endpoint, key, payload, stream, emit)`. The payload supplies the model and vendor options. Chat expands variables once, adds messages and stream flags, handles JSON fallback, SSE, cancellation, idle deadlines and size limits. A business error mapper receives code and type, returns a safe error or nil for HTTP fallback, and never sees the user's display name as a protocol selector.
- [Index Translate](../internal/providers/indextranslate/provider.go) and [SiliconFlow](../internal/providers/siliconflow/provider.go) supply their own single-message format. Model reasoning controls belong to each provider. The editor and chat share [built-in templates](../internal/service/prompt.go).
- For fixed protocols, declare [LanguageCodes](../internal/service/languages.go) on `ServiceDefinition.Languages`. List accepted app codes in `Source`, including `"auto"` if supported (map it to `""` to omit the field). Set `Target` only when its codes or coverage differ. Use `AllowPair` for restrictions between mapped languages, as in [Caiyun](../internal/providers/caiyun/provider.go). Leave `Languages` nil for models without a fixed list.
- The [request plan](../internal/translate/plan.go) calls `CanTranslate` before reading credentials. Use the same `Languages.Resolve` when encoding the request. Reject unmapped explicit sources instead of switching them to automatic detection. Return `service.ErrUnsupportedDirection` for unsupported pairs or explicit server rejections. Missing text, account errors and connectivity failures do not establish a direction rejection.
- [languages](../internal/languages) defines app codes and names. Keep provider-specific maps beside the protocol. [langcode](../internal/providers/internal/langcode/languages.go) shares the non-regional codes for DeepL sources and both sides of DeepLX, plus the two Youdao protocols' mappings. DeepL uses regional targets and omits the automatic source field. DeepLX sends `"auto"` explicitly. Each service owns its reverse map unless the two protocols agree.
- Keep state at its intended lifetime. `baidu.New()` shares the process-wide budget. YoudaoWeb uses `ForRun` to share a session only across one job's sequential chunks. Magpie resolves the local gateway once for that job.
- The [dictionary provider](../internal/providers/dictionary) searches the imported [MDict library](../internal/dictionary/mdict) and falls back to [ECDICT](../internal/dictionary/ecdict) for eligible English lookups. OCR uses the same ECDICT index to check words split across lines, even when dictionary translation is disabled.

### Local Magpie gateway

The built-in [Magpie translator](../internal/providers/magpie/provider.go) discovers the gateway and selects a model. Minimal mode checks availability before selecting its only result. Long translations reuse the resolved gateway across chunks. Connection tests exercise the streaming path. Keep these scheduling decisions explicit in [connection.go](../internal/translate/connection.go) and [stream.go](../internal/translate/stream.go).

Settings share [discovery state](../internal/ui/settings/magpie.go) across the window. The [setup shortcut](../internal/ui/settings/magpie_fill.go) fills a new OpenAI-compatible translator or vision draft with the local URL, model and client ID. The saved instance uses its own OpenAI-compatible provider and saved endpoint. Editing the draft URL detaches it from discovery and clears the prefilled ID. Other services need no Magpie-specific declaration.

## Online OCR walkthrough

Create `ocr.go` in the vendor package, or create a new package for a new service. Return a [recognition.Provider](../internal/service/recognition/recognition.go) pairing the definition and one function. This is the [Baidu constructor](../internal/providers/baidu/ocr.go) without console and summary metadata.

```go
func OCR() recognition.Provider {
    return recognition.Provider{
        Definition: recognition.Definition{
            Provider: OCRID, Name: "百度 OCR", ImageLimit: baiduLimit,
            Credentials: service.CredentialFields{
                {Name: recognition.OCRAccess, Label: "API Key"},
                {Name: recognition.OCRSecret, Label: "Secret Key"},
            },
        },
        Recognize: baiduOCR,
    }
}
```

1. Implement `baiduOCR(ctx context.Context, req recognition.Request, conn recognition.Connection) (recognition.Result, error)` or its equivalent. Read the final base64 PNG from `req.PNG`. The connection probe supplies a bundled sample. No provider captures the screen or chooses an engine.
2. Use `ocrwire.Post` with `conn.Client` to preserve the timeout, redirect policy and bounded JSON response. Supply a signing callback when needed. Tencent and Volcengine use [cloudsign](../internal/cloudsign) for both domains with different actions and credentials. Map operation-specific `ocrwire.Status` values locally and return fixed errors. Check the escaped form size as well as the encoded `ImageLimit` when required.
3. Use `result.AddLine` for text with geometry and optional confidence. A missing box keeps all lines in provider order. Use `Text` and `PreserveLayout` for formatted vision output. Test with a fake transport as in [Baidu OCR](../internal/providers/baidu/ocr_test.go).
4. Add `baidu.OCR()` or the new constructor to `providers.OCRProviders`. Fixed services use one `ocr-<provider>` ID. [OpenAI vision](../internal/providers/openai/vision.go) uses generated IDs, an editable model, a prompt, a default URL and `LocalOptional` for a key optional only on loopback. Online OCR has its own destinations, identity checks, selection and credential namespace.

## Speech synthesis

[Speech accounts](../internal/config/speech.go) have independent `tts-` IDs and credential fields. The [dispatcher](../internal/app/speech.go) checks the active account before the first clip and reads its credentials once per utterance. Changing the engine, synthesis settings or credentials cancels the affected request and its prefetch. [Voice defaults](../internal/config/speech_catalog.go) apply after explicit language and default overrides. Azure and Youdao select a voice per language. SiliconFlow uses the OpenAI speech protocol. Doubao decodes the V3 JSON stream through the success event before playback. Speech HTTP requests reject redirects. Plugins use their own authorized request path for both synthesis and audio downloads.

## Credentials, compatibility and recovery

- [CredentialField](../internal/service/credentials.go) is required by default. For an optional field see [Azure](../internal/providers/azure/provider.go) and its `region` header. Declare the field, read its local name and test both values. No key constant or backup branch is required.
- Keep the stable keyring name `<instance ID>-<field>`. `Service.Definition` returns local names. `config.TranslationDefinition(id)` binds them to keyring names. Use `config.TranslationDefinitionAt(id, baseURL)` for draft fields so a loopback OpenAI-compatible address makes the API key optional. OCR uses `OCRService.CredentialName`. Never rename fields without migration or choose ambiguous suffixes on repeatable providers. Ordinary credentials belong only in the system keyring.
- The common lifecycle supplies forms, save, enable, delete or reset, credential enumeration, conflict detection, backup, recovery and rollback. A template may be unconfigured. A restored account with missing credentials remains editable. New OCR and speech accounts require complete settings and credentials. When editing an existing account, validate every required field except the credentials explicitly marked for removal. Allow removal alone even if a restored account has incomplete settings. Enabling requires a usable account. Probes can target disabled services. A new account must not inherit detached keys.
- For OCR and speech, a blank input retains the saved value. **清除** excludes that field from draft probes, voice lists and previews immediately. **撤销清除** restores the prior draft. Only saving deletes the key. Removing a required key from the selected service switches to local OCR or system speech and keeps the account editable. Removing an optional key preserves selection.
- Settings-only exports omit keyring entries. They include URLs and prompts, so never put credentials in either. Exporting keyring values requires encryption. See [Backup and restore decisions](#backup-and-restore-decisions) for merge rules.
- Portable backups require usable destinations for configured services. An untouched built-in template can omit a required URL. The local undo snapshot can preserve a missing required address with no fallback, or a vision draft without a model or address. This lets a restore repair an incomplete account. Both formats validate service identities, explicit addresses and prompt modes.
- Unknown services retain only safe identity and name data. Discard opaque JSON, skip credential enumeration and exclude unsupported rows from execution and missing-credential prompts. New option types, identity rules, native engines, lifecycle policies or special operations such as DeepL usage and Magpie discovery may require explicit changes to storage, validation, scheduling and UI.
- For local JavaScript providers, see the [plugin guide](plugins.md). The host binds the archive digest to a local network grant and creates a separate MoeJS runtime per call. Only install trusted packages, since these runtimes share the app process.

## Backup and restore decisions

A file restore applies only [selected sections present in the backup](../internal/config/backup_sections.go). Imported preferences take precedence. Open at login and history settings stay local. When the file includes hotkeys, **保留本机快捷键** defaults to off on the same platform and on across platforms.

### Which account wins?

[Merge translation and online OCR lists](../internal/app/backup_services.go) by service instance ID within each list. Keep backup order even when the local account wins, then append local-only entries in their original order.

Check each side independently using its own settings and credentials. A [translator](../internal/config/services.go) must be supported and pass endpoint validation. An [OCR account](../internal/config/ocr.go) must pass service validation, including any required model. Both need nonblank values for every [required credential](../internal/service/credentials.go). Optional fields, activation and live connection tests do not determine completeness. A settings-only backup can therefore contain a complete account if the service requires no credentials.

For built-in translation services with account settings, handle untouched templates first. A backup template without credentials or without a valid destination leaves the local entry alone. If absent locally, it stays a template. A local template without credentials counts as absent when importing an account.

| Local account | Backup account | Decision |
| --- | --- | --- |
| Absent | Present | Add the backup account, even if incomplete |
| Present | Absent | Keep local |
| Same settings and credentials | Same account | No conflict. Apply a translation enable/disable change automatically if that is the only change |
| Complete | Incomplete | Keep local automatically |
| Incomplete | Complete | Replace local automatically |
| Complete | Complete, different | Ask |
| Incomplete | Incomplete, different | Ask |

If the installed package does not match the saved fingerprint or lacks the required capability, restore reports the account as missing its plugin. This also applies when the package is absent. Treat these accounts as incomplete for the merge table above. Keep the translator's enabled preference but skip execution, and fall back to local OCR and system speech. Relinking checks active accounts against the incoming package's configuration and required credentials before publishing it.

An imported incomplete translator stays disabled. Supported incomplete accounts remain editable. Even a model change or an optional credential difference can trigger a conflict when both sides have equal completeness.

The [conflict dialog](../internal/app/backup.go) lists names and applies one choice to all conflicts. **保留本机** keeps those local accounts, **覆盖服务** takes those backup accounts, and **取消恢复** cancels the entire restore. Automatic decisions stand for either of the first two choices. If local settings or credentials change while the dialog is open, restart the restore.

Keep the endpoint, model, prompts and credentials together. When adding or replacing an account, clear every credential the backup omits, including optional fields and leftover keys for a previously removed ID. This prevents sending a local key to an imported address.

### OCR destination and undo

The sending preview shows destinations. Manual OCR and speech edits retain selection and reuse saved credentials for blank fields on the same account, including draft probes and previews. Backup restores still compare destinations. A backup can explicitly select a complete online account. If the local account wins for that ID and its provider or address differs, keep the previous engine selection. A service list alone cannot redirect an active online engine. Fall back to the local default if a list-only restore changes its destination or the selected online account is incomplete.

Before writing changes, [save an encrypted local snapshot](../internal/app/backup.go). Abort if credentials cannot be read or the snapshot cannot be saved. A no-op leaves the previous snapshot intact. **还原自动备份** restores all backed-up sections and credentials from the latest snapshot without merging. It removes services added since the snapshot and clears their keys, restoring any previously detached credentials recorded there. Open at login and history settings still stay local.

See the [restore regression tests](../internal/app/backup_test.go) and [desktop checklist](../e2e/README.md#settings-backup-and-restore).

## Test ownership

- Keep service-specific HTTP payloads, session setup and model behavior beside the implementation. Construct a request and a scoped connection directly. See [YoudaoWeb sessions](../internal/providers/youdaoweb/session_test.go) and [vision requests](../internal/providers/openai/vision_test.go).
- Check common template expansion and SSE parsing in [chat](../internal/providers/internal/chat). A chat adapter can run [CheckChatPrompts](../internal/providers/internal/testhttp/prompt.go) from its own package. Use the standard message checks or supply a [model-specific assertion](../internal/providers/siliconflow/prompt_test.go). No dispatcher test list needs updating.
- Use fake translators for [dispatch and chunking](../internal/translate/translate_test.go) and [stream progress](../internal/translate/stream_test.go). Check instance isolation and effective instructions in [connection tests](../internal/translate/connection_test.go). Reserve [integration tests](../internal/translate/integration_test.go) for behavior that needs the real chain, such as canceling the HTTP request or sharing Magpie discovery across chunks. Magpie discovery is an explicit dispatcher exception.
- Keep [crop timing and layout](../internal/ocr/online_test.go) and engine selection in OCR. Test migration, credential storage, backup, stale results and UI in the modules responsible for them.

## Verification

```sh
CGO_ENABLED=0 go test ./internal/providers/deeplx -count=1
CGO_ENABLED=0 go test ./internal/providers/baidu -run 'TestCloudOCR' -count=1
CGO_ENABLED=0 go test ./internal/providers/internal/chat -count=1
CGO_ENABLED=0 go test ./internal/translate ./internal/ocr ./internal/dictionary/... -count=1
CGO_ENABLED=0 go test ./internal/config ./internal/keys ./internal/app -run 'Backup|Restore|Undo|Credential' -count=1
CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=0 bunx mygo vet .
```

For manual checks, use the [service setup checklist](../e2e/README.md#service-setup-and-repair) and [backup and restore checklist](../e2e/README.md#settings-backup-and-restore). Follow [project checks](../AGENTS.md) and [desktop verification](../e2e/README.md) with the required opt-ins and disposable accounts.
