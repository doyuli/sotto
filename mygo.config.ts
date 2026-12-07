import { defineConfig } from "mygo-cli";
import pkg from "./package.json" with { type: "json" };

const updatePublicKey = process.env.MYGO_UPDATER_PUBLIC_KEY?.trim();

export default defineConfig(({ command }) => ({
  name: "Sotto",
  slug: "sotto",
  identifier: "app.sotto",
  version: pkg.version,
  icon: command === "dev" && process.platform === "darwin" ? "resources/icon.png" : "resources/icon-win.png",
  updates: updatePublicKey ? { publicKey: updatePublicKey, github: "doyuli/sotto" } : undefined,
  out: "build",
  resources: ["LICENSE"],
  // Tray images are embedded in the executable; platform app icons are compiled into bundles/binaries.
  resourcesExclude: ["tray", "icons", "AppIcon.icns", "icon-win.png", "icon-win.svg"],
  macos: {
    icon: "resources/AppIcon.icns",
    minimumSystemVersion: "14.0",
    infoPlist: {
      LSUIElement: true,
      NSScreenCaptureUsageDescription: "用于识别你主动框选的屏幕文字",
    },
  },
}));
