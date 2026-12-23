const faqs = [
  {
    question: "截图会上传吗？",
    answer:
      "默认在本机识别，截图不会上传。选用在线识别后，截图识字和截图翻译都会将你确认框选的图片发送给所选服务，可能产生费用。",
  },
  {
    question: "支持哪些文字识别引擎？",
    answer:
      "Windows 默认使用 PP-OCR，可切换到 Windows OCR。macOS 默认使用 Apple Vision。在「设置 → 文字识别」中，你还可以接入兼容 OpenAI 接口的视觉模型，或使用百度、腾讯云和火山引擎的 OCR 服务。",
  },
  {
    question: "从 PDF 复制的文字总是断行，怎么办？",
    answer:
      "在「设置 → 文本与复制」中开启「自动将换行符替换为空格」，需要保留诗歌或列表的换行时再关闭这个选项。",
  },
  {
    question: "划词和替换原文会改动剪贴板吗？",
    answer:
      "Sotto 优先直接读取选中文字，需要模拟复制或粘贴时会尝试备份并还原剪贴板。默认情况下，备份失败后剪贴板可能保留原文或译文。你可以在「设置 → 划词辅助」中开启「保护剪贴板」，备份失败时就会取消需要使用剪贴板的取词或替换操作。",
  },
  {
    question: "哪些功能断网也能用？",
    answer:
      "断网时可以用本机识别引擎截图识字、查询离线词典，也能搜索本地翻译历史。使用在线翻译时，Sotto 会把待译文字发送给你选择的服务。",
  },
  {
    question: "需要自己准备 API 密钥吗？",
    answer:
      "使用内置离线词典或 Google 翻译无需密钥，DeepL、微软 Azure 等服务则需要自行配置密钥，由服务商收费。密钥保存在 Windows 凭据管理器或 macOS 钥匙串中。",
  },
  {
    question: "可以让一个服务翻译，另一个做总结吗？",
    answer:
      "在「设置 → 翻译服务」中保留自动翻译，再把支持总结的 AI 服务设为「总结」并关闭「自动执行」。这样划词后就能先看译文，需要摘要时再点气泡里的「执行」。",
  },
  {
    question: "能找回之前翻译过的内容吗？",
    answer:
      "打开翻译历史，输入原文或译文中的关键词，用方向键选中记录，按回车即可复制第一条译文。",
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
    </section>
  );
}
