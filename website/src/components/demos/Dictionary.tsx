export default function Dictionary() {
  return (
    <section id="features" class="chapter">
      <div class="intro">
        <small>离线查词 · MDict</small>
        <h2>读到生词，随手一查</h2>
        <p>
          选中英文单词，就能用内置英汉词典离线查看音标和释义，也可以导入自己的
          MDict 词典，保留原版排版和配套音频。
        </p>
      </div>
      <div class="sample">
        <div class="note">
          <div class="word">
            still <small>/stɪl/</small>
          </div>
          <p>adj.　静止的，平静的</p>
          <p>adv.　仍然，依旧</p>
          <hr />
          <em>The lake was still as glass.</em>
          <br />
          湖面平静如镜。
          <details>
            <summary>如何导入 MDict 词典？</summary>
            <p>
              在「设置 → 翻译服务 → 词典」中点击「导入 MDX 词典」，选择 .mdx
              文件。如果有配套的 .mdd 文件，请把两个文件放在同一目录。
            </p>
          </details>
        </div>
      </div>
    </section>
  );
}
