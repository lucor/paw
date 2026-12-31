// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import {
  BROWSER_PRODUCT_NAMES,
  type BrowserName,
  CHROMIUM_BROWSER_NAME,
  DEFAULT_BROWSER_NAME,
} from "./browser-protocol.ts";

// BrowserIdentification holds the best display label currently available.
export type BrowserIdentification = Readonly<{
  name: BrowserName;
}>;

// identifyBrowser uses an explicit Ladybird token or starts with Client Hints and upgrades the label when runtime information arrives.
export function identifyBrowser(
  runtime: object,
  navigator: object,
): BrowserIdentification {
  if (hasLadybirdUserAgent(navigator)) {
    return {
      name: "Ladybird",
    };
  }
  const identification = {
    name: browserNameFromBrands(navigator),
  };
  void browserNameFromRuntime(runtime).then((name) => {
    if (
      name &&
      (name !== CHROMIUM_BROWSER_NAME ||
        identification.name === DEFAULT_BROWSER_NAME)
    ) {
      identification.name = name;
    }
  });
  return identification;
}

// hasLadybirdUserAgent checks Ladybird's product token because it does not expose User-Agent Client Hints.
function hasLadybirdUserAgent(navigator: object): boolean {
  try {
    const userAgent =
      "userAgent" in navigator ? navigator.userAgent : undefined;
    return typeof userAgent === "string" && userAgent.includes("Ladybird/");
  } catch {
    return false;
  }
}

// browserNameFromRuntime returns a recognized label when the runtime API provides one.
async function browserNameFromRuntime(
  runtime: object,
): Promise<BrowserName | undefined> {
  try {
    if (
      "getBrowserInfo" in runtime &&
      typeof runtime.getBrowserInfo === "function"
    ) {
      const info: unknown = await runtime.getBrowserInfo();
      if (info && typeof info === "object" && "name" in info) {
        const reported = info.name;
        if (reported === "Chromium") return CHROMIUM_BROWSER_NAME;
        return BROWSER_PRODUCT_NAMES.find((name) => name === reported);
      }
    }
  } catch {
    // Keep the label already obtained from client hints.
  }
  return undefined;
}

// browserNameFromBrands uses known client hint brands or a generic label.
function browserNameFromBrands(navigator: object): BrowserName {
  try {
    const data =
      "userAgentData" in navigator ? navigator.userAgentData : undefined;
    if (
      !data ||
      typeof data !== "object" ||
      !("brands" in data) ||
      !Array.isArray(data.brands)
    ) {
      return DEFAULT_BROWSER_NAME;
    }
    const entries: unknown[] = data.brands;
    const brands = new Set<string>();
    for (const entry of entries) {
      if (
        entry &&
        typeof entry === "object" &&
        "brand" in entry &&
        typeof entry.brand === "string"
      ) {
        brands.add(entry.brand);
      }
    }
    return (
      BROWSER_PRODUCT_NAMES.find((name) => brands.has(name)) ??
      (brands.has("Chromium") ? CHROMIUM_BROWSER_NAME : DEFAULT_BROWSER_NAME)
    );
  } catch {
    return DEFAULT_BROWSER_NAME;
  }
}
