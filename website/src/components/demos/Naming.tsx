import { createSignal, onSettled, Show } from "solid-js";
import { Check, Copy } from "@lucide/solid";
const names = [
  "userPreferences",
  "UserPreferences",
  "user_preferences",
  "USER_PREFERENCES",
  "user-preferences",
];
export default function Naming() {
  const [copied, setCopied] = createSignal<string>();
  let timer: number;
  onSettled(() => () => window.clearTimeout(timer));
  async function copy(name: string) {
    try {
      await navigator.clipboard.writeText(name);
      setCopied(name);
    } catch {
      setCopied("");
    }
    window.clearTimeout(timer);
    timer = window.setTimeout(() => setCopied(undefined), 2400);
  }
  return (
    <section class="chapter reverse">
      <div class="intro">
        <small>代码命名</small>
        <h2>译完，直接用作变量名</h2>
        <p>
          把「用户偏好设置」译成英文后，可从五种命名格式中任选一种复制。读代码时，Sotto
          也能把驼峰或下划线命名的变量拆成单词再翻译。
        </p>
      </div>
      <div class="sample naming">
        <small>用户偏好设置　→　User preferences</small>
        <div id="names">
          {names.map((name) => (
            <button onClick={() => copy(name)} aria-label={"复制 " + name}>
              {name}
              <Show when={copied() === name} fallback={<Copy />}>
                <Check class="copied" />
              </Show>
            </button>
          ))}
        </div>
        <output aria-live="polite">
          {copied() === undefined
            ? "点选一种格式即可复制"
            : copied()
              ? "已复制 " + copied()
              : "请选中文字手动复制"}
        </output>
      </div>
    </section>
  );
}
