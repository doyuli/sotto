import { imageMessage } from "./lib/image.js"

export async function ocr({ image }, ctx) {
  const { endpoint, apiKey, model, prompt, detail } = ctx.settings
  const response = await ctx.http.post(endpoint, {
    headers: apiKey ? { Authorization: "Bearer " + apiKey } : {},
    json: { model, messages: [imageMessage(image, prompt, detail)] }
  })
  if (response.status !== 200) throw Error()
  return response.data.choices[0].message.content
}
