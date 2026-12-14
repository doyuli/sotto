export default function Shortcuts() {
  return (
    <section id="shortcuts">
      <h2>常用快捷键</h2>
      <div class="keys head">
        <div>默认设置</div>
        <span>Windows</span>
        <span>macOS</span>
      </div>
      <div class="keys">
        <div>
          <strong>划词翻译</strong>
          <p>选中文字，在原文旁查看译文</p>
        </div>
        <kbd>Ctrl + Alt + D</kbd>
        <kbd>⌥ D</kbd>
      </div>
      <div class="keys">
        <div>
          <strong>截图翻译</strong>
          <p>框选屏幕区域，在本机识别文字后翻译</p>
        </div>
        <kbd>Ctrl + Alt + S</kbd>
        <kbd>⌥ S</kbd>
      </div>
      <div class="keys">
        <div>
          <strong>输入翻译</strong>
          <p>输入文字，按回车查看译文</p>
        </div>
        <kbd>Ctrl + Alt + A</kbd>
        <kbd>⌥ A</kbd>
      </div>
      <div class="keys">
        <div>
          <strong>截图识字</strong>
          <p>框选文字，按回车复制原文</p>
        </div>
        <kbd>未绑定</kbd>
        <kbd>未绑定</kbd>
      </div>
      <div class="keys">
        <div>
          <strong>简约模式</strong>
          <p>划词或截图后只显示译文，再按一次切回气泡模式</p>
        </div>
        <kbd>Ctrl + Alt + F</kbd>
        <kbd>⌥ F</kbd>
      </div>
      <div class="keys">
        <div>
          <strong>翻译历史</strong>
          <p>按关键词查找记录，复制原文或译文</p>
        </div>
        <kbd>Ctrl + Alt + H</kbd>
        <kbd>⌥ H</kbd>
      </div>
    </section>
  );
}
