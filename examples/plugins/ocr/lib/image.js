export function imageMessage(image, prompt, detail) {
  const url = "data:" + image.mimeType + ";base64," + image.base64
  return {
    role: "user",
    content: [
      { type: "text", text: prompt },
      { type: "image_url", image_url: { url, detail } }
    ]
  }
}
