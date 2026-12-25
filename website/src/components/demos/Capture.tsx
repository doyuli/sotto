import { createSignal, Show } from "solid-js";

const original = "Last ferry at sunset";
const modes = [
  { id: "translate", label: "截图翻译", result: "末班渡轮在日落时出发。" },
  { id: "ocr", label: "截图识字", result: original },
  { id: "pin", label: "截图贴图", result: "把截图置顶，对照原文安排行程" },
];

function PinDemo() {
  return (
    <div class="itinerary">
      <strong>湖畔行程</strong>
      <div class="stop">
        <span>10:00</span> 逛集市
      </div>
      <div class="stop">
        <span>14:30</span> 骑单车
      </div>
      <div class="stop">
        <span>日落前</span> 到码头等末班渡轮
      </div>
      <div class="pinned-crop" lang="en">
        Last ferry at{" "}
        <span class="circled">
          sunset
          <svg aria-hidden="true" viewBox="0 0 92 48">
            <path d="M77 9C58 -1 6 6 4 26S80 50 88 24C92 10 67 3 40 8" />
          </svg>
        </span>
      </div>
    </div>
  );
}

export default function Capture() {
  const [mode, setMode] = createSignal(modes[0]);
  return (
    <section id="capture" class="chapter">
      <div class="intro">
        <small>截图翻译 · 识字 · 贴图</small>
        <h2>框起来，翻译或留下来</h2>
        <p>
          图片里的外文、视频里的字幕，框选就能翻译或提取原文。文字识别默认在本机完成。
        </p>
        <p>
          从托盘菜单打开「截图」，可以圈出重点、打马赛克，也可以把截图贴在屏幕上，随时对照。
        </p>
      </div>
      <div class="scan">
        <Show
          when={mode().id === "pin"}
          fallback={
            <div class="poster">
              <div class="frame" lang="en">
                {original}
              </div>
            </div>
          }
        >
          <PinDemo />
        </Show>
        <div class="switch" role="group" aria-label="截图示例">
          {modes.map((item) => (
            <button
              aria-pressed={mode().id === item.id ? "true" : "false"}
              onClick={() => setMode(item)}
            >
              {item.label}
            </button>
          ))}
        </div>
        <output aria-live="polite">{mode().result}</output>
      </div>
    </section>
  );
}
