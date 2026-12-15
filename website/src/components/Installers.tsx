import { createSignal, onSettled } from "solid-js";
import { detectInstaller } from "../device";
import { type InstallerId, platforms, repo, tag } from "../release";
import icon from "../../../resources/icons/app/app-icon.svg?url";
import { CircleCheck, Download, X } from "@lucide/solid";

export default function Installers() {
  const [installer, setInstaller] = createSignal<InstallerId>();
  onSettled(() => {
    void detectInstaller().then(setInstaller);
  });

  return (
    <>
      {platforms.map((platform) => {
        const { id, label, requirements } = platform;
        return (
          <dialog
            id={id}
            aria-labelledby={id + "-title"}
            aria-describedby={id + "-hint"}
          >
            <form method="dialog">
              <button aria-label="关闭">
                <X />
              </button>
            </form>
            <img class="icon" src={icon} alt="" width="52" height="52" />
            <h3 id={id + "-title"}>Sotto {label} 版</h3>
            <p class="installer-version">
              <a
                href={repo + "/releases/tag/" + tag}
                aria-label={tag + "，查看 GitHub 发布页"}
              >
                {tag}
              </a>
              {" · "}
              {label} {requirements}
            </p>
            {installerOptions(platform, installer())}
          </dialog>
        );
      })}
    </>
  );
}

function installerOptions(
  { id, files }: (typeof platforms)[number],
  localId?: InstallerId,
) {
  const match = files.find((file) => file.id === localId);
  if (id === "win" && !match) {
    return (
      <>
        <p class="installer-hint" id="win-hint">
          设置 → 系统 → 关于 → 系统类型
        </p>
        <div class="installer-choices">
          {files.map((file) => (
            <a href={file.url}>
              <span>
                <strong>{file.label} 版</strong>
                <small>{file.description}</small>
              </span>
              <span class="installer-action">
                <Download aria-hidden="true" />
                下载
              </span>
            </a>
          ))}
        </div>
      </>
    );
  }

  const primary = match ?? files[0];
  const alternate = files.find((file) => file !== primary);
  return (
    <>
      <p class="installer-hint" id={id + "-hint"}>
        {match ? (
          <>
            <CircleCheck aria-hidden="true" />
            已检测到 {match.label}{id === "win" && " 处理器"}
          </>
        ) : (
          "请在「关于本机」中确认芯片型号"
        )}
      </p>
      <a class={["installer", { local: !!match }]} href={primary.url}>
        <Download aria-hidden="true" />
        下载 {id === "win" ? primary.label : "macOS"} 版
      </a>
      {alternate && (
        <a class="installer-alt" href={alternate.url}>
          下载 {alternate.label} 版
        </a>
      )}
    </>
  );
}
