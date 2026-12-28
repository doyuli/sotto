import { repo } from "../release";

const faqs = [
  {
    question: "Sotto 是免费的吗？",
    answer:
      "是的，Sotto 免费开源，采用 GPL-3.0 协议。使用第三方翻译、文字识别或语音合成服务时，服务商可能会收取费用。",
  },
  {
    question: "没有 API 密钥也能用吗？",
    answer:
      "可以，内置离线词典、Google 翻译和「有道查词与翻译」都能直接使用。接入 DeepL、OpenAI 等服务时，需要填写自己的 API 密钥。",
  },
  {
    question: "支持哪些操作系统？",
    answer:
      "支持 Windows 10 及以上版本，提供 x64 和 ARM64 两种安装包。Mac 需要搭载 Apple 芯片，并运行 macOS 14 或更高版本。",
  },
  {
    question: "我的文字和截图会被上传吗？",
    answer:
      "Sotto 不收集使用数据，截图和识字默认在本机完成。使用在线翻译或在线朗读时，所选服务商会收到待处理的文字，包括从截图中识别出的文字。使用在线识别时，识别服务商会收到框选的图片和标注。",
  },
  {
    question: "哪些功能可以离线使用？",
    answer:
      "断网时仍可使用离线词典、搜索本地翻译历史，也可以截图、标注和贴图。用本机引擎识字、用已安装的系统语音朗读，都不需要联网。",
  },
  {
    question: "划词翻译会影响剪贴板吗？",
    answer:
      "Sotto 优先直接读取选中的文字，需要模拟复制时会尝试备份并还原剪贴板。备份失败时，原文可能留在剪贴板里。在「设置 → 划词辅助」中开启「保护剪贴板」后，Sotto 会在无法备份时跳过复制。",
  },
  {
    question: "支持哪些翻译服务？",
    answer:
      "支持 Google 翻译、DeepL、微软 Azure、有道、百度等服务，也能通过 OpenAI 兼容接口接入在线或本地模型。启用多个服务后，可以在同一个气泡里对照不同译文。",
  },
  {
    question: "除了翻译，还能用 Sotto 做什么？",
    answer:
      "阅读时可以查词、朗读选中的文字，遇到无法复制的内容，还能截图提取文字。写代码时，可以把英文译文一键转成变量名。接入 AI 服务后，还能润色文章、总结长文或自定义提示词。",
  },
  {
    question: "支持插件吗？",
    answer:
      "支持 Sotto 插件和部分 Bob 插件。你可以在「设置 → 插件」中导入插件，再到翻译服务、文字识别或语音合成设置中启用。",
  },
  {
    question: "为什么在 Mac 上需要辅助功能和屏幕录制权限？",
    answer:
      "划词时，Sotto 需要「辅助功能」权限来读取选中的文字。截图时，需要「屏幕录制」权限来获取屏幕画面，Sotto 不会在后台持续录屏。",
  },
];

export default function Faq() {
  return (
    <section id="faq">
      <h2>常见问题</h2>
      {faqs.map(({ question, answer }) => (
        <details>
          <summary>{question}</summary>
          <p>{answer}</p>
        </details>
      ))}
      <p class="explain">
        还有其他问题？查看<a href={repo + "#快捷键与上手"}>使用指南</a>，或
        <a href={repo + "/issues"}>在 GitHub 上反馈</a>。
      </p>
    </section>
  );
}
