import Bubble, { CopyButton, SpeechButton } from "./Bubble";
import { createSignal, Show } from "solid-js";
import { PanelTop, Type, MousePointer2, Undo2 } from "@lucide/solid";

const original = "The lake was still as glass.";
const samplePaste = "The lake reflected the sky.";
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
    label: "划词辅助",
    icon: MousePointer2,
    caption:
      "选中文字后，试试翻译、翻译并替换、朗读、复制或粘贴。可在「翻译行为」中开启工具栏并调整顺序。",
  },
];

function SelectionToolbar(props: {
  translate: () => void;
  replace: (text: string) => void;
}) {
  return (
    <div
      class="selection-toolbar"
      role="group"
      aria-label="划词工具栏"
      lang="zh-CN"
    >
      <button aria-label="翻译" onClick={props.translate}>
        <span class="selection-mark" aria-hidden="true" />
      </button>
      <button
        aria-label="翻译并替换"
        onClick={() => props.replace(results[0].text)}
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M2 13 7 2l5 11M4 9h6M15 6h1a6 6 0 0 1 0 12H4m4-4-4 4 4 4" />
        </svg>
      </button>
      <SpeechButton text={original} lang="en" toolbar />
      <CopyButton text={original} label="复制" toolbar />
      <button aria-label="粘贴" onClick={() => props.replace(samplePaste)}>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M8 5H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-3M10 2h4a2 2 0 0 1 0 4h-4a2 2 0 0 1 0-4z" />
        </svg>
      </button>
    </div>
  );
}

export default function Translation() {
  const [mode, setMode] = createSignal(modes[0]);
  const [picked, setPicked] = createSignal(false);
  const [closed, setClosed] = createSignal(false);
  const [replacement, setReplacement] = createSignal<string>();
  const showToolbar = () =>
    mode().id === "selection" && !picked() && !replacement();
  function reset(next: (typeof modes)[number]) {
    setMode(next);
    setPicked(false);
    setClosed(false);
    setReplacement(undefined);
  }
  function caption() {
    if (closed()) return "示例气泡已关闭";
    if (replacement() === samplePaste)
      return "已粘贴示例句子，网页不会读取你的剪贴板";
    if (replacement()) return "示例原文已替换，实际使用时需确保原文可编辑";
    if (picked()) return "选中文字后，点一下就能翻译，无需按快捷键";
    return mode().caption;
  }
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
            <div class="selection-line">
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
              <Show when={showToolbar()}>
                <SelectionToolbar
                  translate={() => setPicked(true)}
                  replace={setReplacement}
                />
              </Show>
            </div>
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
        <div class="demo-actions">
          <Show when={closed()}>
            <button onClick={() => setClosed(false)}>
              <PanelTop aria-hidden="true" />
              重新打开气泡
            </button>
          </Show>
          <Show when={mode().id === "selection" && !showToolbar()}>
            <button class="demo-undo" onClick={() => reset(mode())}>
              <Undo2 aria-hidden="true" />
              撤回操作
            </button>
          </Show>
        </div>
        <div class="minimal" hidden={mode().id !== "minimal"}>
          {results[0].text}
        </div>
      </div>
      <div class="explain">
        <span class="caption" aria-live="polite">
          {caption()}
        </span>
        <Show when={mode().id === "selection"}>
          <p>
            用 SnipDo 或 PopClip 划词？
            <a href="#download-area">安装 Sotto 扩展</a>
            ，直接从工具栏翻译。
          </p>
        </Show>
      </div>
    </>
  );
}
