import { version } from "../../package.json";

export const repo = "https://github.com/doyuli/sotto";
export const tag = "v" + version;
const base = repo + "/releases/download/" + tag + "/";

export const platforms = [
  {
    id: "mac",
    label: "macOS",
    requirements: "14+ · Apple 芯片",
    files: [
      { label: "Apple 芯片", url: base + "sotto-" + version + "-arm64.dmg" },
    ],
  },
  {
    id: "win",
    label: "Windows",
    requirements: "10 / 11 · x64、ARM64",
    files: [
      { label: "x64", url: base + "sotto-setup-" + version + "-amd64.exe" },
      { label: "ARM64", url: base + "sotto-setup-" + version + "-arm64.exe" },
    ],
  },
] as const;
