import {
  Star,
  Download,
  PanelsTopLeft,
  Layers,
  Keyboard,
  CircleHelp,
  BookOpen,
  History,
} from "@lucide/solid";
import { createSignal, onSettled } from "solid-js";
import mark from "../../../resources/icons/app/app-icon-windows.svg?url";
import { repo, tag } from "../release";
export default function Header() {
  const [open, setOpen] = createSignal(false);
  const [stuck, setStuck] = createSignal(false);
  let menu: HTMLDivElement;
  let toggle: HTMLButtonElement;

  onSettled(() => {
    const scroll = () => setStuck(window.scrollY > 15);
    function close(event: MouseEvent) {
      if (!event.composedPath().includes(toggle)) setOpen(false);
    }
    function leaveMenu(event: FocusEvent) {
      if (
        event.target instanceof Node &&
        !menu.contains(event.target) &&
        event.target !== toggle
      )
        setOpen(false);
    }
    const desktop = window.matchMedia("(min-width: 731px)");
    const resetMenu = () => setOpen(false);
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape" && open()) {
        setOpen(false);
        toggle.focus();
      }
    }
    scroll();
    desktop.addEventListener("change", resetMenu);
    document.addEventListener("focusin", leaveMenu);
    window.addEventListener("scroll", scroll, { passive: true });
    document.addEventListener("click", close);
    window.addEventListener("keydown", escape);
    return () => {
      desktop.removeEventListener("change", resetMenu);
      document.removeEventListener("focusin", leaveMenu);
      window.removeEventListener("scroll", scroll);
      document.removeEventListener("click", close);
      window.removeEventListener("keydown", escape);
    };
  });
  return (
    <div class={["dock", { stuck: stuck() }]}>
      <nav aria-label="主导航">
        <div class="actions">
          <a href="#" class="brand">
            <img alt="" src={mark} width="25" height="25" />
            Sotto
          </a>
          <a class="version" href={repo + "/releases/tag/" + tag}>
            {tag}
          </a>
        </div>
        <div
          class={["links", { open: open() }]}
          id="menu"
          ref={(el) => {
            menu = el;
          }}
        >
          <a href="#preview">
            <PanelsTopLeft aria-hidden="true" />
            翻译演示
          </a>
          <a href="#features">
            <Layers aria-hidden="true" />
            功能
          </a>
          <a href="#shortcuts">
            <Keyboard aria-hidden="true" />
            快捷键
          </a>
          <a href="#faq">
            <CircleHelp aria-hidden="true" />
            常见问题
          </a>
          <a href={repo + "#快捷键与上手"}>
            <BookOpen aria-hidden="true" />
            使用指南
          </a>
          <a href={repo + "/releases"}>
            <History aria-hidden="true" />
            更新日志
          </a>
        </div>
        <div class="actions">
          <a href={repo} class="star" title="在 GitHub 上为 Sotto 加星">
            <Star aria-hidden="true" />
            <span>为我 Star</span>
          </a>
          <a class="pill" href="#download-area">
            <Download />
            下载
          </a>
          <button
            id="toggle"
            aria-label={open() ? "关闭导航菜单" : "打开导航菜单"}
            aria-controls="menu"
            aria-expanded={open() ? "true" : "false"}
            ref={(el) => {
              toggle = el;
            }}
            onClick={(event) => {
              setOpen((v) => !v);
              if (event.detail === 0)
                requestAnimationFrame(() => {
                  if (open()) menu.querySelector("a")?.focus();
                });
            }}
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M3 6h18" />
              <path d="M3 12h18" />
              <path d="M3 18h18" />
            </svg>
          </button>
        </div>
      </nav>
    </div>
  );
}
