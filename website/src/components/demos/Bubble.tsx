import { createSignal, onSettled, Show } from "solid-js";
import {
  ArrowRightLeft,
  Check,
  ChevronDown,
  Play,
  Square,
  Undo2,
} from "@lucide/solid";
import mark from "../../../../resources/icons/app/app-icon-windows.svg?url";
import "../../styles/bubble.css";

type BubbleProps = {
  original: string;
  results: { provider: string; text: string }[];
  replacement?: string;
  replace: (text?: string) => void;
  close: () => void;
};

function CopyButton(props: { label: string; text: string }) {
  const [state, setState] = createSignal<"idle" | "done" | "error">("idle");
  let timer: number;
  onSettled(() => () => window.clearTimeout(timer));
  async function copy() {
    try {
      await navigator.clipboard.writeText(props.text);
      setState("done");
    } catch {
      setState("error");
    }
    window.clearTimeout(timer);
    timer = window.setTimeout(() => setState("idle"), 1600);
  }
  return (
    <button title={props.label} aria-label={props.label} onClick={copy}>
      <Show when={state() !== "done"} fallback={<Check />}>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="9" y="9" width="12" height="12" rx="2.5" />
          <path d="M5.5 15A2.5 2.5 0 0 1 3 12.5v-7A2.5 2.5 0 0 1 5.5 3h7A2.5 2.5 0 0 1 15 5.5" />
        </svg>
      </Show>
      <span role="status" class="bubble-message">
        {state() === "done"
          ? "已复制"
          : state() === "error"
            ? "请手动复制"
            : ""}
      </span>
    </button>
  );
}

// The demo only reads its preset sentences using a local system voice.
function SpeechButton(props: { text: string; lang: string }) {
  const [playing, setPlaying] = createSignal(false);
  const [message, setMessage] = createSignal("");
  let timeout: number;
  function stop() {
    if (playing()) window.speechSynthesis.cancel();
    setPlaying(false);
  }
  onSettled(() => () => {
    stop();
    window.clearTimeout(timeout);
  });
  function unavailable() {
    setPlaying(false);
    setMessage("当前浏览器没有可用的本地语音");
    window.clearTimeout(timeout);
    timeout = window.setTimeout(() => setMessage(""), 2000);
  }
  function speak() {
    if (playing()) return stop();
    const synth = window.speechSynthesis;
    const voice = synth
      ?.getVoices()
      .find((v) => v.localService && v.lang.startsWith(props.lang));
    if (!voice) return unavailable();
    const speech = new SpeechSynthesisUtterance(props.text);
    speech.voice = voice;
    speech.lang = voice.lang;
    speech.onend = () => setPlaying(false);
    speech.onerror = (e) => {
      if (e.error === "canceled" || e.error === "interrupted")
        setPlaying(false);
      else unavailable();
    };
    synth.cancel();
    setPlaying(true);
    synth.speak(speech);
  }
  const label = () => (playing() ? "停止朗读" : "朗读");
  return (
    <button title={label()} aria-label={label()} onClick={speak}>
      <Show
        when={playing()}
        fallback={
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M12 4 6.5 8.5H4A1 1 0 0 0 3 9.5v5a1 1 0 0 0 1 1h2.5L12 20Z M17 8a6 6 0 0 1 0 8" />
          </svg>
        }
      >
        <Square />
      </Show>
      <span role="status" class="bubble-message">
        {message()}
      </span>
    </button>
  );
}

function Result(props: {
  provider: string;
  text: string;
  english?: boolean;
  demo: BubbleProps;
}) {
  const [expanded, setExpanded] = createSignal(true);
  const undo = () => props.demo.replacement === props.text;
  const label = () => (undo() ? "恢复原文" : "替换原文");
  return (
    <div class="result">
      <button
        class="result-title"
        aria-expanded={expanded() ? "true" : "false"}
        onClick={() => setExpanded((v) => !v)}
      >
        {props.provider}
        <ChevronDown />
      </button>
      <Show when={expanded()}>
        <div class="result-body">
          <div lang={props.english ? "en" : "zh-CN"}>{props.text}</div>
          <div class="bubble-tools">
            <SpeechButton
              text={props.text}
              lang={props.english ? "en" : "zh"}
            />
            <CopyButton
              label={"复制 " + props.provider + " 示例"}
              text={props.text}
            />
            <button
              aria-label={label() + "（" + props.provider + "）"}
              title={label()}
              onClick={() =>
                props.demo.replace(undo() ? undefined : props.text)
              }
            >
              <Show
                when={undo()}
                fallback={
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <path d="M12 3.5h6A2.5 2.5 0 0 1 20.5 6v12a2.5 2.5 0 0 1-2.5 2.5h-6M2.5 12H14m-4.5-4.5L14 12l-4.5 4.5" />
                  </svg>
                }
              >
                <Undo2 />
              </Show>
            </button>
          </div>
        </div>
      </Show>
    </div>
  );
}
export default function Bubble(props: BubbleProps) {
  const [pinned, setPinned] = createSignal(false);
  const [polished, setPolished] = createSignal(false);
  const [cleared, setCleared] = createSignal(false);
  let panel!: HTMLDivElement;

  onSettled(() => {
    function clickOutside(event: MouseEvent) {
      if (
        !pinned() &&
        event.target instanceof Element &&
        event.target.closest(".paper") &&
        !panel.contains(event.target)
      )
        props.close();
    }
    document.addEventListener("click", clickOutside);
    return () => document.removeEventListener("click", clickOutside);
  });
  return (
    <div
      class="popup"
      ref={(el) => {
        panel = el;
      }}
      role="group"
      aria-label="翻译气泡示例"
      onKeyDown={(event) => {
        if (event.key === "Escape") props.close();
      }}
    >
      <div class="bubble-head">
        <img src={mark} alt="Sotto" draggable={false} />
        <div class="bubble-tools">
          <button
            aria-label="钉住"
            title={pinned() ? "取消钉住" : "钉住后点击文稿不隐藏"}
            aria-pressed={pinned() ? "true" : "false"}
            onClick={() => setPinned((v) => !v)}
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M12 17v5M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V6h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1z" />
            </svg>
          </button>
        </div>
      </div>
      <Show
        when={!cleared()}
        fallback={
          <button class="restore" onClick={() => setCleared(false)}>
            恢复示例原文
          </button>
        }
      >
        <div class="source" lang="en">
          {props.original}
        </div>
        <div class="composer">
          <div class="language">
            自动 · <b>英语</b>
            <ChevronDown />
          </div>
          <ArrowRightLeft />
          <div class="language">
            中文（简体）
            <ChevronDown />
          </div>
          <div class="bubble-tools">
            <SpeechButton text={props.original} lang="en" />
            <CopyButton text={props.original} label="复制原文" />
            <button
              aria-label="清空"
              title="清空"
              onClick={() => setCleared(true)}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M5 5l14 14M19 5 5 19" />
              </svg>
            </button>
          </div>
        </div>
        <div class="results">
          {props.results.map((result) => (
            <Result {...result} demo={props} />
          ))}
          <Show
            when={polished()}
            fallback={
              <div class="manual">
                <span>AI</span> · 润色
                <button
                  class="run"
                  aria-label="执行 AI 润色"
                  onClick={() => setPolished(true)}
                >
                  <Play />
                  执行
                </button>
              </div>
            }
          >
            <Result
              provider="AI · 润色"
              text="The lake lay as still as glass."
              english
              demo={props}
            />
          </Show>
        </div>
      </Show>
    </div>
  );
}
