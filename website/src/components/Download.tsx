import { createSignal, onSettled } from "solid-js";
import { Download as DownloadIcon } from "@lucide/solid";
import { devicePlatform } from "../device";
import { platforms, repo } from "../release";

export default function Download(props: { hero?: boolean }) {
  const [preferred, setPreferred] = createSignal("win");
  onSettled(() => {
    setPreferred(devicePlatform() ?? "win");
  });
  return (
    <div class="downloads">
      {platforms.map(({ id, label, requirements, files, extension }) => {
        const details = id === "win"
          ? requirements + " · " + files.map((file) => file.label).join("、")
          : requirements;
        return (
          <div>
            <a
              class={[
                props.hero ? "pill" : "platform-download",
                { light: preferred() !== id },
              ]}
              onClick={(event) => {
                if (
                  event.ctrlKey ||
                  event.metaKey ||
                  event.shiftKey ||
                  event.altKey
                )
                  return;
                const dialog = document.getElementById(id);
                if (dialog instanceof HTMLDialogElement) {
                  event.preventDefault();
                  dialog.showModal();
                }
              }}
              href={repo + "/releases/latest"}
              data-os={id}
              aria-haspopup="dialog"
            >
              <svg aria-hidden="true">
                <use href={id === "mac" ? "#apple" : "#windows"} />
              </svg>
              <span>
                下载 {label} 版{!props.hero && <small>{details}</small>}
              </span>
              {!props.hero && (
                <DownloadIcon class="download-arrow" aria-hidden="true" />
              )}
            </a>
            {props.hero ? (
              <small>
                {label} {details}
              </small>
            ) : (
              <a class="extension-download" href={extension.url}>
                下载 {extension.name} 扩展
              </a>
            )}
          </div>
        );
      })}
    </div>
  );
}
