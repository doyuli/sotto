# Sotto 官网

首页使用 SolidJS 2、TSX 和原生 CSS 开发，构建时由 Vite 生成客户端资源，再由 `src/prerender.tsx` 将首页预渲染到 `dist/index.html`。部署时只需上传 `dist/` 目录，无需常驻 Node.js 服务。

## 本地开发

使用 Node.js 24 和 Bun，在仓库根目录运行以下命令。

```sh
cd website
bun install --frozen-lockfile
bun run dev
```

开发服务器的默认地址为 http://localhost:4321。

首页入口是 `src/App.tsx`，交互示例位于 `src/components/demos/`，其中的译文、润色结果和截图识别结果均为预设内容。

首页默认跟随系统的浅色或深色偏好；桌面端导航栏的配色菜单、移动端导航菜单里的配色选项都可切换「跟随系统」「浅色」「深色」，选择保存在 `localStorage` 的 `sotto-theme` 中（默认 `system`）。两套配色共用 `src/styles/global.css` 和 `src/styles/bubble.css` 里的同一组 `light-dark()` token；翻译气泡的深色值与应用内气泡保持一致。

配色依赖 CSS `light-dark()`，需要 Chrome / Edge 123+、Firefox 120+ 或 Safari 17.5+。

## 验证与构建

在 `website/` 目录下运行以下命令。

```sh
bun run check
bun run build
bun run preview
```

构建时需要用到仓库根目录下的 `resources/icons/app/` 和 `package.json`。

`src/release.ts` 根据桌面应用的版本号生成下载链接，发布官网前请确认对应版本的 GitHub Release 已包含安装包和划词扩展（`Sotto.popclipextz`、`Sotto.pbar`）。
