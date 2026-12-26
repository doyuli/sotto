export async function translate({ text, from, to }, ctx) {
  const { endpoint, apiKey, model, stream } = ctx.settings
  const source = from === "auto" ? "the detected language" : from
  const options = {
    headers: apiKey ? { Authorization: "Bearer " + apiKey } : {},
    json: {
      model,
      stream,
      messages: [
        { role: "system", content: "Translate from " + source + " to " + to + ". Return only the translation." },
        { role: "user", content: text }
      ]
    }
  }

  if (stream) {
    await ctx.http.sse(endpoint, options, event => {
      if (event.error) throw Error()
      const delta = event.choices?.[0]?.delta?.content
      if (delta) ctx.emit(delta)
    })
    return
  }

  const response = await ctx.http.post(endpoint, options)
  if (response.status !== 200) throw Error()
  return response.data.choices[0].message.content
}
