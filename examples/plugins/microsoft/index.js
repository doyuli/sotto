const origin = "https://cn.bing.com"
const headers = { "User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15" }

function language(code) {
  if (code === "auto") return "auto-detect"
  return code === "zh-HANS" ? "zh-Hans" : code
}

async function session(http) {
  const page = await http.get(origin + "/translator", { headers })
  if (page.status !== 200) throw Error()
  const ig = /IG:\s*"([A-Za-z0-9]+)"/.exec(page.text)?.[1]
  const iid = /data-iid\s*=\s*"([A-Za-z0-9_-]+\.[0-9]+)"/.exec(page.text)?.[1]
  const params = /params_AbusePreventionHelper\s*=\s*(\[[^\]]+\])/.exec(page.text)?.[1]
  if (!ig || !iid || !params) throw Error()
  const [key, token] = JSON.parse(params)
  if (!key || !token) throw Error()
  return {
    url: origin + "/ttranslatev3?isVertical=1&IG=" + ig + "&IID=" + iid,
    key: String(key), token
  }
}

// Sotto's chunks can exceed Bing's 1000-character limit.
function split(text) {
  const chars = Array.from(text)
  const parts = []
  let start = 0
  while (chars.length - start > 1000) {
    let end = start + 1000
    while (end > start + 500 && !/[\s。！？.!?]/.test(chars[end - 1])) end--
    if (end === start + 500) end = start + 1000
    parts.push(chars.slice(start, end).join(""))
    start = end
  }
  parts.push(chars.slice(start).join(""))
  return parts
}

export async function translate({ text, from, to }, { http }) {
  let auth = await session(http)
  let detectedLang = ""
  let result = ""
  for (const part of split(text)) {
    if (!part.trim()) {
      result += part
      continue
    }
    const form = { text: part.trim(), fromLang: language(from), to: language(to) }
    for (let attempt = 0; ; attempt++) {
      const { status, data } = await http.post(auth.url, {
        headers,
        form: { ...form, tryFetchingGenderDebiasedTranslations: "true", key: auth.key, token: auth.token }
      })
      // Bing also reports expired sessions inside successful HTTP responses.
      if (attempt === 0 && (status === 205 || data?.statusCode === 205)) {
        auth = await session(http)
        continue
      }
      const translated = data?.[0]?.translations?.[0]?.text
      if (status !== 200 || typeof translated !== "string" || !translated.trim()) throw Error()
      result += part.replace(form.text, () => translated)
      const code = data[0].detectedLanguage?.language
      if (!detectedLang && code) detectedLang = code === "zh-Hans" ? "zh-HANS" : code
      break
    }
  }
  return { text: result, detectedLang }
}
