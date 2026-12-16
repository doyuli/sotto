import { createSignal } from "solid-js";
export default function Capture() {
  const [textOnly, setTextOnly] = createSignal(false);
  return (
    <section class="chapter">
      <div class="intro">
        <small>截图翻译 · 默认本机识别</small>
        <h2>选不中的字，框起来读</h2>
        <p>
          图片里的外文、视频里的字幕，框选后就能翻译。只想提取原文时，用「截图识字」，按回车即可复制。
        </p>
        <p>也可以接入云端 OCR 或自己的 AI 视觉模型。</p>
      </div>
      <div class="scan">
        <div class="poster">
          <div class="frame" lang="en">
            Last ferry at sunset
          </div>
        </div>
        <div class="switch" role="group" aria-label="截图结果示例">
          <button
            aria-pressed={!textOnly() ? "true" : "false"}
            onClick={() => setTextOnly(false)}
          >
            截图翻译
          </button>
          <button
            aria-pressed={textOnly() ? "true" : "false"}
            onClick={() => setTextOnly(true)}
          >
            截图识字
          </button>
        </div>
        <output aria-live="polite">
          {textOnly() ? "Last ferry at sunset" : "末班渡轮在日落时出发。"}
        </output>
      </div>
    </section>
  );
}
