import { platforms, repo, tag } from "../release";
import { X } from "@lucide/solid";
export default function Installers() {
  return (
    <>
      {platforms.map(({ id, label, requirements, files }) => (
        <dialog id={id} aria-labelledby={id + "-title"}>
          <form method="dialog">
            <button aria-label="关闭">
              <X />
            </button>
          </form>
          <h3 id={id + "-title"}>下载 {label} 版</h3>
          <p>
            {label} {requirements} · {tag}
          </p>
          {files.map((file) => (
            <a class="pill" href={file.url}>
              下载 {file.label} 安装包
            </a>
          ))}
          <a class="all-releases" href={repo + "/releases/latest"}>
            查看 GitHub 发布页
          </a>
        </dialog>
      ))}
    </>
  );
}
