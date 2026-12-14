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

## 验证与构建

在 `website/` 目录下运行以下命令。

```sh
bun run check
bun run build
bun run preview
```

构建时需要用到仓库根目录下的 `resources/icons/app/` 和 `package.json`。

`src/release.ts` 根据桌面应用的版本号生成下载链接，发布官网前请确认对应版本的 GitHub Release 已包含安装包。
