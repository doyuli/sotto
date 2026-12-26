import {
  Star,
  Download,
  PanelsTopLeft,
  Layers,
  Keyboard,
  CircleHelp,
  BookOpen,
  Puzzle,
  History,
} from "@lucide/solid";
import { createSignal, onSettled } from "solid-js";
import mark from "../../../resources/icons/app/app-icon-windows.svg?url";
import { repo, tag } from "../release";
import ThemePicker, { MOBILE_NAV, ThemePanel } from "./ThemePicker";

const links = [
  { href: "#preview", label: "翻译演示", icon: PanelsTopLeft },
  { href: "#features", label: "功能", icon: Layers },
  { href: "#shortcuts", label: "快捷键", icon: Keyboard },
  { href: "#faq", label: "常见问题", icon: CircleHelp },
  { href: repo + "#快捷键与上手", label: "使用指南", icon: BookOpen },
  { href: repo + "/blob/main/docs/plugins.md", label: "插件", icon: Puzzle },
  { href: repo + "/releases", label: "更新日志", icon: History },
];

export default function Header() {
  const [open, setOpen] = createSignal(false);
  const [stuck, setStuck] = createSignal(false);
  let menu: HTMLDivElement;
  let toggle: HTMLButtonElement;

  onSettled(() => {
    const scroll = () => setStuck(window.scrollY > 15);
    function close(event: MouseEvent) {
      if (event.composedPath().includes(toggle)) return;
      if (
        event.target instanceof Element &&
        event.target.closest(".theme-row")
      )
        return;
      setOpen(false);
    }
    function leaveMenu(event: FocusEvent) {
      if (
        event.target instanceof Node &&
        !menu.contains(event.target) &&
        event.target !== toggle
      )
        setOpen(false);
    }
    const mobile = window.matchMedia(MOBILE_NAV);
    const resetMenu = () => setOpen(false);
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape" && open()) {
        setOpen(false);
        toggle.focus();
      }
    }
    scroll();
    mobile.addEventListener("change", resetMenu);
    document.addEventListener("focusin", leaveMenu);
    window.addEventListener("scroll", scroll, { passive: true });
    document.addEventListener("click", close);
    window.addEventListener("keydown", escape);
    return () => {
      mobile.removeEventListener("change", resetMenu);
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
          {links.map(({ href, label, icon: Icon }) => (
            <a href={href}>
              <Icon aria-hidden="true" />
              {label}
            </a>
          ))}
          <ThemePanel />
        </div>
        <div class="actions">
          <a href={repo} class="star" title="在 GitHub 上为 Sotto 加星">
            <Star aria-hidden="true" />
            <span>为我 Star</span>
          </a>
          <ThemePicker />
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
