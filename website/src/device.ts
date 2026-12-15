import type { InstallerId } from "./release";

type NavigatorWithHints = Navigator & {
  userAgentData?: {
    getHighEntropyValues(keys: string[]): Promise<{
      architecture?: string;
      bitness?: string;
    }>;
  };
};

export function devicePlatform() {
  // iPadOS can report a Mac platform in desktop mode.
  if (navigator.platform.startsWith("Mac") && navigator.maxTouchPoints < 2)
    return "mac";
  if (navigator.platform.startsWith("Win")) return "win";
}

export async function detectInstaller(): Promise<InstallerId | undefined> {
  const platform = devicePlatform();
  if (!platform) return;

  // Legacy user agent strings can report Intel on ARM hardware.
  const { userAgentData } = navigator as NavigatorWithHints;
  try {
    const hints = await userAgentData?.getHighEntropyValues([
      "architecture",
      "bitness",
    ]);
    if (hints?.bitness !== "64") return;
    if (platform === "mac")
      return hints.architecture === "arm" ? "mac-arm64" : undefined;
    if (hints.architecture === "arm") return "win-arm64";
    if (hints.architecture === "x86") return "win-x64";
  } catch {
    // Restricted hints leave the installer choice to the visitor.
  }
}
