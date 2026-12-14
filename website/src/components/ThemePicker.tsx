import { Check, Monitor, Moon, Sun } from "@lucide/solid";
import { createSignal, For, onSettled } from "solid-js";
import { applyPreference, preference, type Preference } from "../theme";

export const MOBILE_NAV = "(max-width: 730px)";

const options: { id: Preference; label: string; icon: typeof Monitor }[] = [
  { id: "system", label: "跟随系统", icon: Monitor },
  { id: "light", label: "浅色", icon: Sun },
  { id: "dark", label: "深色", icon: Moon },
];

export default function ThemePicker() {
  const [open, setOpen] = createSignal(false);
  let container!: HTMLDivElement;
  let trigger!: HTMLButtonElement;

  function closeAndRestoreFocus() {
    setOpen(false);
    trigger.focus({ preventScroll: true });
  }

  onSettled(() => {
    const mobile = window.matchMedia(MOBILE_NAV);
    const resetMenu = () => setOpen(false);
    function closeOutside(event: Event) {
      if (event.target instanceof Node && !container.contains(event.target))
        setOpen(false);
    }
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === "Escape" && open()) closeAndRestoreFocus();
    }
    mobile.addEventListener("change", resetMenu);
    document.addEventListener("click", closeOutside);
    document.addEventListener("focusin", closeOutside);
    window.addEventListener("keydown", closeOnEscape);
    return () => {
      mobile.removeEventListener("change", resetMenu);
      document.removeEventListener("click", closeOutside);
      document.removeEventListener("focusin", closeOutside);
      window.removeEventListener("keydown", closeOnEscape);
    };
  });

  function choose(next: Preference) {
    applyPreference(next);
    closeAndRestoreFocus();
  }

  return (
    <div
      class="theme-picker"
      ref={(el) => {
        container = el;
      }}
    >
      <button
        type="button"
        class="theme-toggle"
        aria-label="配色模式"
        title="配色模式"
        aria-expanded={open() ? "true" : "false"}
        aria-controls="theme-menu"
        ref={(el) => {
          trigger = el;
        }}
        onClick={() => setOpen((value) => !value)}
      >
        <Monitor class="theme-icon theme-system" aria-hidden="true" />
        <Sun class="theme-icon theme-sun" aria-hidden="true" />
        <Moon class="theme-icon theme-moon" aria-hidden="true" />
      </button>
      <div
        class="theme-menu"
        id="theme-menu"
        role="group"
        aria-label="配色模式"
        hidden={!open()}
      >
        <For each={options}>
          {(option) => (
            <button
              type="button"
              class="theme-option"
              aria-pressed={preference() === option.id ? "true" : "false"}
              onClick={() => choose(option.id)}
            >
              <option.icon aria-hidden="true" />
              <span>{option.label}</span>
              <Check class="theme-check" aria-hidden="true" />
            </button>
          )}
        </For>
      </div>
    </div>
  );
}

export function ThemePanel() {
  return (
    <div class="theme-row">
      <span class="theme-row-label" id="theme-panel-label">
        配色模式
      </span>
      <div
        class="theme-choices"
        role="group"
        aria-labelledby="theme-panel-label"
      >
        <For each={options}>
          {(option) => (
            <button
              type="button"
              class="theme-choice"
              aria-pressed={preference() === option.id ? "true" : "false"}
              onClick={() => applyPreference(option.id)}
            >
              <option.icon aria-hidden="true" />
              <span>{option.label}</span>
            </button>
          )}
        </For>
      </div>
    </div>
  );
}
