((load, resolveName, convert, identifier, version, capability) => {
  const cache = new Map()
  function requireModule(name) {
    if (cache.has(name)) return cache.get(name).exports
    const module = { exports: {} }
    cache.set(name, module)
    const globals = load(name)(module, module.exports, spec => requireModule(resolveName(name, spec)))
    if (name === "main.js") {
      for (const key of Object.keys(globals || {})) {
        if (globals[key] && !module.exports[key]) module.exports[key] = globals[key]
      }
    }
    return module.exports
  }

  class Data {
    constructor(base64) { this.base64 = base64 }
    toBase64() { return this.base64 }
    toUTF8() { return convert("decode", this.base64) }
    toByteArray() { return convert("bytes", this.base64) }
    get length() { return this.base64.length / 4 * 3 - (this.base64.endsWith("==") ? 2 : this.base64.endsWith("=") ? 1 : 0) }
    appendData(data) { this.base64 = convert("concat", JSON.stringify([this.base64, data.toBase64()])) }
  }
  const noop = () => {}
  const bobLang = code => code === "zh-HANS" ? "zh-Hans" : code
  const appLang = code => code === "zh-Hans" ? "zh-HANS" : code
  const translation = r => ({
    text: r.content?.text?.trim() ? r.content.text : r.toParagraphs?.join("\n"),
    detectedLang: appLang(r.from)
  })
  function recognition(r, image) {
    const items = r.texts || (r.regionInfos || [r]).flatMap(region =>
      (region.paragraphInfos || []).flatMap(p => p.texts || []))
    return {lines: items.map(line => {
      const points = line.boundingBox?.points
      const box = points?.length === 4 ? points.flatMap(p => [p.x * image.width, p.y * image.height]) : undefined
      return {text: typeof line === "string" ? line : line.text, box}
    })}
  }
  return (input, ctx) => new Promise((resolve, reject) => {
    let done = false
    function complete(answer) {
      if (done) return
      done = true
      if (answer?.error?.type === "unsupportedLanguage") return reject("unsupportedLanguage")
      if (!answer?.result || answer.error) return reject(Error())
      try {
        if (capability === "tts") return resolve({type: answer.result.type, value: answer.result.value})
        resolve(input.image ? recognition(answer.result, input.image) : translation(answer.result))
      } catch (e) { reject(e) }
    }
    function request(o, stream) {
      const opt = {headers: o.header || {}, timeout: o.timeout}
      if (o.body instanceof Data) opt.base64 = o.body.toBase64()
      else if (typeof o.body === "string") opt.body = o.body
      else if (o.body) {
        if (Object.values(opt.headers).some(v => /x-www-form-urlencoded/i.test(v))) opt.form = o.body
        else opt.json = o.body
      }
      const chunk = (text, raw) => o.streamHandler?.({text, rawData: new Data(raw)})
      opt.method = (o.method || "GET").toUpperCase()
      const p = ctx.http.request(o.url, opt, stream ? chunk : undefined).then(res => {
        const answer = {response: {statusCode: res.status, headers: res.headers}}
        if (!stream) Object.assign(answer, {data: res.data, rawData: new Data(res.base64)})
        return answer
      })
      if (!o.handler) return p
      p.then(o.handler, error => o.handler({error})).catch(reject)
    }
    Object.assign(globalThis, {
      $option: ctx.settings, $info: {identifier, version}, $env: {},
      $log: {info: noop, error: noop, warn: noop, debug: noop},
      $http: {request: o => request(o, false), streamRequest: o => request(o, true)},
      $data: {
        fromBase64: s => new Data(s),
        fromUTF8: s => new Data(convert("encode", s)),
        fromByteArray: a => new Data(convert("fromBytes", JSON.stringify(Array.from(a))))
      },
      $timer: {
        schedule: o => (o.repeats ? setInterval : setTimeout)(o.handler, o.interval * 1000),
        invalidate: t => { clearTimeout(t); clearInterval(t) }
      }
    })
    const api = requireModule("main.js")
    if ((capability === "ocr" || capability === "tts") && typeof api.pluginTimeoutInterval === "function") {
      ctx.batchTimeout(api.pluginTimeoutInterval())
    }
    const query = {
      lang: bobLang(input.lang), text: input.text, originalText: input.text, image: input.image && new Data(input.image.base64),
      from: bobLang(input.from || "auto"), to: bobLang(input.to),
      detectFrom: bobLang(input.detectedFrom || input.from || "auto"), detectTo: bobLang(input.to),
      cancelSignal: { get canceled() { return ctx.signal.aborted } },
      onCompletion: complete,
      onStream(answer) {
        if (!done && answer?.result) {
          const text = translation(answer.result).text
          if (text) ctx.emit(text)
        }
      }
    }
    const languages = api.supportLanguages?.()
    const lang = capability === "tts" ? query.lang : query.to
    if (lang && languages?.length && !languages.includes(lang)) throw "unsupportedLanguage"
    Promise.resolve(api[capability](query, complete)).catch(reject)
  })
})
