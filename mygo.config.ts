import { defineConfig } from "mygo-cli";
import pkg from "./package.json" with { type: "json" };

const updatePublicKey = process.env.MYGO_UPDATER_PUBLIC_KEY?.trim();

export default defineConfig(({ command }) => ({
  name: "Sotto",
  slug: "sotto",
  identifier: "app.sotto",
  version: pkg.version,
  // Only dev follows the host OS. Windows cross-builds need this PNG, and macOS builds use macos.icon.
  icon: command === "dev" && process.platform === "darwin"
    ? "resources/icons/app/app-icon.png"
    : "resources/icons/app/app-icon-windows.png",
  updates: updatePublicKey ? { publicKey: updatePublicKey, github: "doyuli/sotto" } : undefined,
  out: "build",
  resources: ["LICENSE"],
  // App icons are packaged by MyGo, and Go embeds the artwork used at runtime.
  resourcesExclude: ["icons"],
  macos: {
    icon: "resources/icons/app/app-icon.icns",
    minimumSystemVersion: "14.0",
    infoPlist: {
      LSUIElement: true,
      NSScreenCaptureUsageDescription: "用于识别你主动框选的屏幕文字",
    },
  },
}));
