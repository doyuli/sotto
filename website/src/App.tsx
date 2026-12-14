import { onSettled } from "solid-js";
import BrandIcons from "./components/BrandIcons";
import Header from "./components/Header";
import Hero from "./components/Hero";
import Download from "./components/Download";
import Installers from "./components/Installers";
import Faq from "./components/Faq";
import Shortcuts from "./components/Shortcuts";
import Translation from "./components/demos/Translation";
import Dictionary from "./components/demos/Dictionary";
import Naming from "./components/demos/Naming";
import Capture from "./components/demos/Capture";
import { repo } from "./release";
import { initTheme } from "./theme";

export default function App() {
  onSettled(initTheme);

  return (
    <>
      <BrandIcons />
      <Header />
      <Hero />
      <main>
        <Translation />
        <Dictionary />
        <Naming />
        <Capture />
        <Shortcuts />
        <Faq />
        <section id="download-area">
          <h2>下载 Sotto</h2>
          <Download />
        </section>
      </main>
      <footer>
        <span>Sotto · GPL-3.0</span>
        <a href={repo + "/releases"}>更新日志</a>
        <a href={repo + "/issues"}>反馈问题</a>
      </footer>
      <Installers />
    </>
  );
}
