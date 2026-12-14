import { readFile, writeFile } from "node:fs/promises";
import { generateHydrationScript, renderToString } from "@solidjs/web";
import App from "./App";

// Use Vite's built HTML so asset names always match the client build.
const file = "dist/index.html";
const html = await readFile(file, "utf8");
const root = '<div id="root"></div>';
if (!html.includes(root)) throw new Error("Missing prerender target");
const content = renderToString(() => <App />);
await writeFile(
  file,
  html
    .replace("</head>", () => generateHydrationScript() + "</head>")
    .replace(root, () => '<div id="root">' + content + "</div>"),
);
