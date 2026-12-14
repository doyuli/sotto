import icon from "../../../resources/icons/app/app-icon.svg?url";
import Download from "./Download";
import { repo } from "../release";
export default function Hero() {
  return (
    <header>
      <img class="icon" src={icon} alt="Sotto" width="66" height="66" />
      <h1>翻译，就在原文旁。</h1>
      <p>
        Sotto 是一款轻巧的开源桌面翻译工具，
        <br />
        划词、截图或直接输入，就能对照多种译文。
      </p>
      <Download hero />
      <a class="repo" href={repo}>
        <svg aria-hidden="true">
          <use href="#github" />
        </svg>
        查看源码
      </a>
    </header>
  );
}
