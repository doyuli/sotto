const shortcuts = [
  {
    name: "输入翻译",
    description: "输入文字，按回车查看译文",
    windows: "Ctrl + Alt + A",
    mac: "⌥ A",
  },
  {
    name: "截图翻译",
    description: "框选屏幕区域，识别文字后翻译",
    windows: "Ctrl + Alt + S",
    mac: "⌥ S",
  },
  {
    name: "划词翻译",
    description: "选中文字，在原文旁查看译文",
    windows: "Ctrl + Alt + D",
    mac: "⌥ D",
  },
  {
    name: "复制并关闭",
    description: "在翻译气泡中复制首条可用译文，截图识字未提交翻译时复制原文",
    windows: "Ctrl + Enter",
    mac: "⌘ Enter",
  },
  {
    name: "图片翻译",
    description: "在原图上查看译文，支持原文和译文对照",
    windows: "未绑定",
    mac: "未绑定",
  },
  {
    name: "翻译替换",
    description: "选中文字，用译文直接替换原文",
    windows: "未绑定",
    mac: "未绑定",
  },
  {
    name: "简约模式",
    description: "划词翻译或截图翻译时只显示译文，再按一次切回气泡模式",
    windows: "Ctrl + Alt + F",
    mac: "⌥ F",
  },
  {
    name: "翻译历史",
    description: "按关键词查找记录，复制原文或译文",
    windows: "Ctrl + Alt + H",
    mac: "⌥ H",
  },
  {
    name: "截图",
    description: "截取区域或窗口，标注后复制或保存",
    windows: "未绑定",
    mac: "未绑定",
  },
  {
    name: "贴图",
    description: "截图时将选区置顶，平时将剪贴板中的图片置顶",
    windows: "未绑定",
    mac: "未绑定",
  },
  {
    name: "截图识字",
    description: "提取文字，按回车翻译",
    windows: "未绑定",
    mac: "未绑定",
  },
];

export default function Shortcuts() {
  return (
    <section id="shortcuts">
      <h2>常用快捷键</h2>
      <div class="keys head">
        <div>默认设置</div>
        <span>Windows</span>
        <span>macOS</span>
      </div>
      {shortcuts.map(({ name, description, windows, mac }) => (
        <div class="keys">
          <div>
            <strong>{name}</strong>
            <p>{description}</p>
          </div>
          <kbd>{windows}</kbd>
          <kbd>{mac}</kbd>
        </div>
      ))}
    </section>
  );
}
