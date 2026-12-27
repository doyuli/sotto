const origin = "https://api.elevenlabs.io"

export async function voices(ctx) {
  const response = await ctx.http.get(origin + "/v2/voices", {
    headers: { "xi-api-key": ctx.settings.apiKey }
  })
  if (response.status !== 200) throw Error()
  return response.data.voices.map(v => ({ id: v.voice_id, name: v.name }))
}

export async function tts({ text, voice, rate }, ctx) {
  const id = voice || "JBFqnCBsd6RMkjVDRZzb"
  const response = await ctx.http.post(origin + "/v1/text-to-speech/" + encodeURIComponent(id) + "?output_format=mp3_44100_128", {
    headers: { "xi-api-key": ctx.settings.apiKey },
    json: {
      text,
      model_id: ctx.settings.model,
      voice_settings: { speed: Math.min(1.2, Math.max(0.7, rate)) }
    }
  })
  if (response.status !== 200) throw Error()
  return { type: "base64", value: response.base64, format: "mp3" }
}
