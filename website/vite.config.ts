import { readFileSync } from "node:fs";
import { defineConfig } from "vite";
import solid from "@solidjs/vite-plugin";

export default defineConfig(({ command }) => ({
  plugins: [
    solid({ ssr: command === "build" }),
    {
      name: "sotto-favicon",
      // The shared desktop artwork lives outside Vite's HTML root.
      transformIndexHtml() {
        const svg = readFileSync(
          new URL("../resources/icons/app/app-icon.svg", import.meta.url),
          "base64",
        );
        return [
          {
            tag: "link",
            attrs: { rel: "icon", href: "data:image/svg+xml;base64," + svg },
          },
        ];
      },
    },
  ],
  server: {
    port: 4321,
    fs: { allow: [".", "../resources/icons/app", "../package.json"] },
  },
  preview: { port: 4321 },
}));
