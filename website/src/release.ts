import { version } from "../../package.json";

export const repo = "https://github.com/doyuli/sotto";
export const tag = "v" + version;
const base = repo + "/releases/download/" + tag + "/";

export const platforms = [
  {
    id: "mac",
    label: "macOS",
    requirements: "14+ · Apple 芯片",
    extension: { name: "PopClip", url: base + "Sotto.popclipextz" },
    files: [
      {
        id: "mac-arm64",
        label: "Apple 芯片",
        url: base + "sotto-" + version + "-arm64.dmg",
      },
    ],
  },
  {
    id: "win",
    label: "Windows",
    requirements: "10 / 11",
    extension: { name: "SnipDo", url: base + "Sotto.pbar" },
    files: [
      {
        id: "win-x64",
        label: "x64",
        description: "Intel / AMD 处理器",
        url: base + "sotto-setup-" + version + "-amd64.exe",
      },
      {
        id: "win-arm64",
        label: "ARM64",
        description: "骁龙等 ARM 处理器",
        url: base + "sotto-setup-" + version + "-arm64.exe",
      },
    ],
  },
] as const;

export type InstallerId = (typeof platforms)[number]["files"][number]["id"];
