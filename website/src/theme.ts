import { createSignal } from "solid-js";

const STORAGE_KEY = "sotto-theme";

export type Preference = "system" | "light" | "dark";

const [preference, setPreference] = createSignal<Preference>("system");

export { preference };

function syncThemeColor() {
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", getComputedStyle(document.body).backgroundColor);
}

export function initTheme() {
  const theme = document.documentElement.dataset.theme;
  setPreference(theme === "light" || theme === "dark" ? theme : "system");
  syncThemeColor();

  const media = window.matchMedia("(prefers-color-scheme: dark)");
  const syncSystemColor = () => {
    if (preference() === "system") syncThemeColor();
  };
  media.addEventListener("change", syncSystemColor);
  return () => media.removeEventListener("change", syncSystemColor);
}

export function applyPreference(next: Preference) {
  if (next === preference()) return;

  if (next === "system") delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = next;
  setPreference(next);
  syncThemeColor();

  try {
    localStorage.setItem(STORAGE_KEY, next);
  } catch {}
}
