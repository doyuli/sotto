export default function Faq() {
  return (
    <section id="faq">
      <h2>常见问题</h2>
      <details>
        <summary>截图里的文字在哪里识别？</summary>
        <p>
          截图里的文字都在本机识别，Windows 使用 PP-OCR，macOS 使用 Apple
          Vision。单独使用「截图识字」时，无需调用翻译服务。
        </p>
      </details>
      <details>
        <summary>从 PDF 复制的文字总是断行，怎么办？</summary>
        <p>
          在「设置 →
          文本处理」中开启「自动将换行符替换为空格」，需要保留诗歌或列表的换行时再关闭这个选项。
        </p>
      </details>
      <details>
        <summary>划词会改动剪贴板吗？</summary>
        <p>
          Sotto
          优先直接读取选中的文字，只有在部分应用里才需要模拟复制。在「翻译行为」中开启「划词时保护剪贴板」后，如果无法完整备份剪贴板，Sotto
          就会跳过这次模拟复制。
        </p>
      </details>
      <details>
        <summary>哪些功能断网也能用？</summary>
        <p>
          断网时可以用截图识字、离线词典，也能搜索本地翻译历史。使用在线翻译时，Sotto
          会把待译文字发送给你选择的服务。
        </p>
      </details>
      <details>
        <summary>需要自己准备 API 密钥吗？</summary>
        <p>
          使用内置离线词典或 Google 翻译无需密钥，DeepL、微软 Azure
          等服务则需要自行配置密钥，由服务商收费。密钥保存在 Windows
          凭据管理器或 macOS 钥匙串中。
        </p>
      </details>
      <details>
        <summary>可以让一个服务翻译，另一个做总结吗？</summary>
        <p>
          在「设置 → 翻译服务」中保留自动翻译，再把支持总结的 AI
          服务设为「总结」并关闭「自动执行」。这样划词后就能先看译文，需要摘要时再点气泡里的「执行」。
        </p>
      </details>
      <details>
        <summary>能找回之前翻译过的内容吗？</summary>
        <p>
          打开翻译历史，输入原文或译文中的关键词，用方向键选中记录，按回车即可复制第一条译文。
        </p>
      </details>
    </section>
  );
}
