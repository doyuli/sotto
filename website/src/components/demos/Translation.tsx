import Bubble from "./Bubble";
import { createSignal, Show } from "solid-js";
import { PanelTop, Type, MousePointer2 } from "@lucide/solid";
import mark from "../../../../resources/icons/app/app-icon-windows.svg?url";

const original = "The lake was still as glass.";
const results = [
  { provider: "DeepL", text: "湖面平静如镜。" },
  { provider: "OpenAI", text: "湖水像玻璃一样平静。" },
];
const modes = [
  {
    id: "bubble",
    label: "气泡模式",
    icon: PanelTop,
    caption: "对照多种译文，点击「执行」试试 AI 润色",
  },
  {
    id: "minimal",
    label: "简约模式",
    icon: Type,
    caption: "只看一条译文，读完就能接着往下看",
  },
  {
    id: "selection",
    label: "划词按钮",
    icon: MousePointer2,
    caption:
      "在「翻译行为」中开启「划词后显示翻译按钮」，选中文字后点「翻译」即可",
  },
];
export default function Translation() {
  const [mode, setMode] = createSignal(modes[0]);
  const [picked, setPicked] = createSignal(false);
  const [closed, setClosed] = createSignal(false);
  const [replacement, setReplacement] = createSignal<string>();
  function reset(next: (typeof modes)[number]) {
    setMode(next);
    setPicked(false);
    setClosed(false);
    setReplacement(undefined);
  }
  const caption = () =>
    closed()
      ? "示例气泡已关闭"
      : replacement()
        ? "示例原文已替换，实际使用时需确保原文可编辑"
        : picked()
          ? "选中文字后，点一下就能翻译，无需按快捷键"
          : mode().caption;
  return (
    <>
      <div class="controls" id="preview">
        <div class="switch" role="group" aria-label="翻译模式演示">
          {modes.map((item) => (
            <button
              class="mode"
              aria-pressed={mode().id === item.id ? "true" : "false"}
              onClick={() => reset(item)}
            >
              <item.icon />
              {item.label}
            </button>
          ))}
        </div>
      </div>
      <div class="scene">
        <div class="paper" lang="en">
          <div class="top">
            <i />
            Notes from the Lake
          </div>
          <div class="page">
            <h3>A quiet morning</h3>
            <p>I woke before the sun had risen.</p>
            <p>
              <span class="quote">
                <span
                  id="excerpt"
                  lang={
                    results.some((result) => result.text === replacement())
                      ? "zh-CN"
                      : "en"
                  }
                >
                  {replacement() ?? original}
                </span>
                <svg viewBox="0 0 26 30">
                  <path d="M3 2v24l6-6 5 10 5-3-5-9h10Z" />
                </svg>
              </span>
            </p>
            <p>
              A little white sail appeared on the horizon,
              <br />
              drifting slowly towards the pines.
            </p>
          </div>
        </div>
        <Show when={!closed() && (mode().id === "bubble" || picked())}>
          <Bubble
            original={original}
            results={results}
            replacement={replacement()}
            replace={setReplacement}
            close={() => setClosed(true)}
          />
        </Show>
        <Show when={closed()}>
          <button class="reopen" onClick={() => setClosed(false)}>
            重新打开气泡
          </button>
        </Show>
        <div class="minimal" hidden={mode().id !== "minimal"}>
          {results[0].text}
        </div>
        <button
          id="pick"
          hidden={mode().id !== "selection" || picked()}
          onClick={() => setPicked(true)}
        >
          <img src={mark} alt="" />
          翻译
        </button>
      </div>
      <div class="explain">
        <span class="caption" aria-live="polite">
          {caption()}
        </span>
        <button id="repeat" hidden={!picked()} onClick={() => reset(mode())}>
          再试一次
        </button>
        <Show when={mode().id === "selection"}>
          <p>
            用 SnipDo 或 PopClip 划词？<a href="#download-area">安装 Sotto 扩展</a>
            ，直接从工具栏翻译。
          </p>
        </Show>
      </div>
    </>
  );
}
