// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { execFileSync } from "node:child_process";
import { createHash, X509Certificate } from "node:crypto";
import { once } from "node:events";
import { appendFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { createServer } from "node:https";
import { fileURLToPath } from "node:url";
import {
  type BrowserContext,
  chromium,
  expect,
  type Locator,
  type Page,
  test,
} from "@playwright/test";
import type { SearchOutcome } from "../utils/session.ts";
import {
  activateAuthorizationButton,
  clickLoginHeader,
  hidePaw,
  lockActiveVault,
  pawHasFocus,
  unlockSyntheticVault,
} from "./desktop.ts";

const extensionID = "ohjpkogjiflbfojapbclppikjgdianon";
const hostManifestPath =
  "/home/paw/.config/chromium/NativeMessagingHosts/paw.json";
const progressPath = "/artifacts/e2e-progress.log";

// chooseVault activates either a filter or a locked vault action by its visible name.
async function chooseVault(page: Page, name: string): Promise<void> {
  await page.locator("#vault-trigger").click();
  await page
    .locator("#vault-menu")
    .getByText(name, {
      exact: true,
    })
    .click();
}

function markProgress(stage: string): void {
  appendFileSync(progressPath, `${stage}\n`);
}

/**
 * openPopup opens the installed popup in a tab and records close requests so
 * the installed-extension scenario can continue using its locators.
 */
async function openPopup(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  page.setDefaultTimeout(5_000);
  page.setDefaultNavigationTimeout(10_000);
  await page.addInitScript(() => {
    // close records the request while leaving the test tab available to read the clipboard.
    window.close = () => {
      document.documentElement.dataset.closeRequested = "true";
    };
  });
  await page.goto(`chrome-extension://${extensionID}/popup.html`);
  markProgress("popup-page-loaded");
  await expect(
    page.getByRole("region", {
      name: "Not connected to Paw",
    }),
  ).toBeVisible();
  markProgress("popup-initial-state-visible");
  return page;
}

// checkCopy verifies the close request and real clipboard contents for one copy.
async function checkCopy(
  page: Page,
  fixture: "username" | "password" | "work" | "team" | "totp",
): Promise<void> {
  const document = page.locator("html");
  await expect(document).toHaveAttribute("data-close-requested", "true");
  await checkClipboard(page, fixture);
  await document.evaluate((element) => {
    element.removeAttribute("data-close-requested");
  });
}

async function checkPopupSize(page: Page): Promise<void> {
  const popup = page.locator("main");
  const viewport = page.viewportSize();
  if (!viewport) {
    throw new Error("Missing test viewport");
  }
  await expect(popup).toHaveCSS("width", "360px");
  const height = await popup.evaluate((element) => element.clientHeight);
  expect(height).toBeLessThan(544);
  // A wide tab alone would also pass with min(360px, 100vw). Probe a
  // smaller viewport to catch feedback during the browser's initial sizing.
  await page.setViewportSize({
    width: 188,
    height: 80,
  });
  try {
    await expect(page.locator("body")).toHaveCSS("width", "360px");
    await expect(popup).toHaveCSS("width", "360px");
    expect(await popup.evaluate((element) => element.clientHeight)).toBe(
      height,
    );
    expect(await popup.evaluate((element) => element.scrollWidth)).toBe(360);
  } finally {
    await page.setViewportSize(viewport);
  }
}

async function captureThemes(page: Page, view: string): Promise<void> {
  for (const colorScheme of [
    "light",
    "dark",
  ] as const) {
    await page.emulateMedia({
      colorScheme,
    });
    await page.locator("main").screenshot({
      path: `/artifacts/popup-${view}-${colorScheme}.png`,
    });
  }
}

// Compare in the extension test page. Playwright only receives a boolean,
// so the clipboard never appears in assertions or trace return values.
async function checkClipboard(
  page: Page,
  fixture: "username" | "password" | "work" | "team" | "totp" | "sentinel",
) {
  // Chromium rejects extension origins in grantPermissions. Limit access
  // to the read itself so writes always exercise production permissions.
  await page.context().grantPermissions([
    "clipboard-read",
  ]);
  try {
    expect(
      await page.evaluate(async (fixture) => {
        const text = await navigator.clipboard.readText();
        switch (fixture) {
          case "username":
            return text === "synthetic@example.invalid";
          case "password":
            return text === "synthetic-login-password";
          case "work":
            return text === "synthetic-password";
          case "team":
            return text === "team@example.invalid";
          case "sentinel":
            return text === "unchanged";
        }
        // Independently check the seeded SHA-1 TOTP, allowing a rollover
        // between Paw generating the code and Chromium reading it.
        const key = await crypto.subtle.importKey(
          "raw",
          Uint8Array.from(atob("SGVsbG8h3q2+7w=="), (c) => c.charCodeAt(0)),
          {
            name: "HMAC",
            hash: "SHA-1",
          },
          false,
          [
            "sign",
          ],
        );
        const now = Date.now();
        for (const time of [
          now,
          now - 2000,
        ]) {
          const step = new DataView(new ArrayBuffer(8));
          step.setUint32(4, Math.floor(time / 30000));
          const digest = new DataView(
            await crypto.subtle.sign("HMAC", key, step),
          );
          const code =
            (digest.getUint32(digest.getUint8(19) & 15) & 0x7fffffff) % 1000000;
          if (text === String(code).padStart(6, "0")) return true;
        }
        return false;
      }, fixture),
    ).toBe(true);
  } finally {
    await page.context().clearPermissions();
  }
}

async function checkMenuBounds(page: Page) {
  await expect(page.getByRole("menu")).toBeVisible();
  expect(
    await page.getByRole("menu").evaluate((element) => {
      const menu = element.getBoundingClientRect();
      const main = element.closest("main")?.getBoundingClientRect();
      return (
        !!main &&
        menu.left >= main.left &&
        menu.top >= main.top &&
        menu.right <= main.right &&
        menu.bottom <= main.bottom &&
        element.scrollWidth <= element.clientWidth
      );
    }),
  ).toBe(true);
}

async function checkActiveTrigger(page: Page, active?: Locator) {
  // Move off the buttons so hover cannot satisfy the active-state check.
  await page.mouse.move(1, 1);
  const expanded = page.locator('.login-actions[aria-expanded="true"]');
  await expect(expanded).toHaveCount(active ? 1 : 0);
  if (active) {
    await expect(active).toHaveAttribute("aria-expanded", "true");
    const surface = await page
      .locator("#search-input")
      .evaluate((node) => getComputedStyle(node).backgroundColor);
    await expect(active).toHaveCSS("background-color", surface);
  } else {
    await expect(page.getByRole("menu")).toBeHidden();
  }
  for (const button of await page
    .locator('.login-actions[aria-expanded="false"]')
    .all()) {
    await expect(button).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  }
}

async function checkLoginLayout(rows: Locator) {
  for (const login of await rows.all()) {
    expect(
      await login.evaluate((element) => {
        const rect = (selector: string) =>
          element.querySelector(selector)?.getBoundingClientRect();
        const title = rect(".login-title");
        const badge = rect(".vault-badge");
        const icon = rect(".vault-icon");
        const username = rect(".login-subtitle");
        const copy = rect(".login-copy");
        const website = rect(".website-action");
        const trigger = rect(".login-actions");
        return !!(
          title &&
          badge &&
          icon &&
          username &&
          copy &&
          trigger &&
          badge.left - title.right === 6 &&
          Math.abs(title.top - badge.top) < 1 &&
          badge.right <= copy.right &&
          icon.width === 20 &&
          icon.right <= badge.right &&
          username.left === copy.left &&
          username.width === copy.width &&
          username.top >= badge.bottom &&
          copy.height <= 40 &&
          trigger.right === element.getBoundingClientRect().right - 8 &&
          trigger.left > copy.right &&
          (!website ||
            (website.left > copy.right &&
              website.right < trigger.left &&
              website.top === trigger.top)) &&
          element.scrollWidth <= element.clientWidth
        );
      }),
    ).toBe(true);
  }
}

async function checkVaultTooltip(badge: Locator, label: string) {
  const name = badge.locator(".vault-name");
  await expect(name).toBeVisible();
  await expect(name).toHaveText(label);
  expect(
    await name.evaluate((element) => {
      const tooltip = element.getBoundingClientRect();
      const results = element.closest("#results")?.getBoundingClientRect();
      return (
        !!results &&
        tooltip.left >= results.left &&
        tooltip.right <= results.right &&
        tooltip.top >= results.top &&
        tooltip.bottom <= results.bottom
      );
    }),
  ).toBe(true);
}

// checkLongLabels exercises layout and copying with long login and vault names.
async function checkLongLabels(page: Page): Promise<void> {
  // Keep the real search, vault IDs and grouping. Stretch only display text
  // at the popup boundary, then reload to restore the normal runtime.
  const labels = {
    title: "Engineering production dashboard for the international team",
    username: "engineering.production.notifications@example.invalid",
    vault: "Work and shared infrastructure accounts for engineering",
  };
  await page.evaluate((labels) => {
    if (
      !(
        "chrome" in window &&
        window.chrome &&
        typeof window.chrome === "object" &&
        "runtime" in window.chrome &&
        window.chrome.runtime &&
        typeof window.chrome.runtime === "object" &&
        "sendMessage" in window.chrome.runtime &&
        typeof window.chrome.runtime.sendMessage === "function"
      )
    )
      throw new Error("Missing extension runtime");
    const runtime = window.chrome.runtime;
    const send = window.chrome.runtime.sendMessage.bind(runtime);
    Object.defineProperty(runtime, "sendMessage", {
      value: async (message: unknown) => {
        const outcome: SearchOutcome = await send(message);
        if (outcome.kind === "success" && "logins" in outcome.result) {
          for (const vault of outcome.result.vaults) {
            if (vault.name === "Work") vault.name = labels.vault;
          }
          for (const login of outcome.result.logins) {
            if (login.title === "Synthetic login") continue;
            login.title = labels.title;
            login.subtitle = labels.username;
          }
        }
        return outcome;
      },
    });
  }, labels);
  await page.getByRole("searchbox").fill("");
  const rows = page.getByRole("listitem").filter({
    hasText: labels.title,
  });
  await expect(rows).toHaveCount(2);
  const row = rows.first();
  await expect(row.locator(".login-title")).toHaveAttribute(
    "title",
    labels.title,
  );
  await expect(row.locator(".login-subtitle")).toHaveAttribute(
    "title",
    labels.username,
  );
  await expect(row.locator(".vault-badge")).toHaveAttribute(
    "title",
    labels.vault,
  );
  for (const label of await row
    .locator(".login-title, .login-subtitle, .vault-name")
    .all()) {
    await expect(label).toHaveCSS("text-overflow", "ellipsis");
    expect(
      await label.evaluate((node) => node.scrollWidth > node.clientWidth),
    ).toBe(true);
  }
  await checkLoginLayout(rows);
  await checkPopupSize(page);
  await captureThemes(page, "long");
  const compact = rows.last().getByRole("img", {
    name: labels.vault,
  });
  const bounds = await rows.last().boundingBox();
  await compact.hover();
  await checkVaultTooltip(compact, labels.vault);
  expect(await rows.last().boundingBox()).toEqual(bounds);
  await page.mouse.move(1, 1);
  await compact.focus();
  await checkVaultTooltip(compact, labels.vault);
  expect(await rows.last().boundingBox()).toEqual(bounds);
  await rows.last().locator(".login-actions").click();
  await checkMenuBounds(page);
  await page
    .getByRole("menuitem", {
      name: "Copy username",
    })
    .click();
  await checkCopy(page, "team");
  const selector = page.locator("#vault-trigger");
  await chooseVault(page, labels.vault);
  await expect(page.locator("#results .vault-badge")).toHaveCount(0);
  await expect(rows).toHaveCount(2);
  await expect(selector).toHaveAttribute("title", labels.vault);
  const name = page.locator("#vault-label .vault-name");
  await expect(name).toHaveText(labels.vault);
  expect(
    await name.evaluate((node) => node.scrollWidth > node.clientWidth),
  ).toBe(true);
  await checkPopupSize(page);
  await captureThemes(page, "long-selected");
  await page.reload();
  await expect(selector).toHaveJSProperty("value", "");
}

function nativeHostProcessIsRunning(): boolean {
  const processes = execFileSync(
    "ps",
    [
      "-eo",
      "args",
    ],
    {
      encoding: "utf8",
      timeout: 3_000,
    },
  );
  return processes
    .split("\n")
    .some((line) =>
      line.includes(`/usr/local/bin/paw chrome-extension://${extensionID}/`),
    );
}

function pawWindowTitle(): string {
  const window = process.env.PAW_WINDOW_ID;
  if (!window) {
    throw new Error("Paw window ID is unavailable");
  }
  return execFileSync(
    "xdotool",
    [
      "getwindowname",
      window,
    ],
    {
      encoding: "utf8",
      timeout: 5_000,
    },
  ).trim();
}

// checkDesktopSession exercises the loaded extension against the running Paw GUI.
test("the real Paw GUI authorizes and denies the loaded extension", async function checkDesktopSession() {
  const manifest = JSON.parse(await readFile(hostManifestPath, "utf8")) as {
    name: string;
    description: string;
    path: string;
    type: string;
    allowed_origins: string[];
  };
  expect(manifest).toEqual({
    name: "paw",
    description: "Paw Native Messaging host",
    path: "/usr/local/bin/paw",
    type: "stdio",
    allowed_origins: [
      `chrome-extension://${extensionID}/`,
    ],
  });
  markProgress("native-host-manifest-verified");

  const extensionPath = fileURLToPath(
    new URL("../.output/chrome-mv3", import.meta.url),
  );
  const profile = "/home/paw/.config/chromium";
  const websiteTLS = execFileSync(
    "openssl",
    [
      "req",
      "-x509",
      "-newkey",
      "rsa:2048",
      "-noenc",
      "-subj",
      "/CN=127.0.0.1",
      "-addext",
      "subjectAltName=IP:127.0.0.1",
      "-days",
      "1",
      "-keyout",
      "-",
    ],
    {
      stdio: [
        "ignore",
        "pipe",
        "ignore",
      ],
    },
  );
  // Allow the ephemeral website certificate in this Chromium instance.
  const websiteCertificatePin = createHash("sha256")
    .update(
      new X509Certificate(websiteTLS).publicKey.export({
        type: "spki",
        format: "der",
      }),
    )
    .digest("base64");
  let context: BrowserContext | undefined;
  let popup: Page | undefined;
  try {
    context = await chromium.launchPersistentContext(profile, {
      channel: "chromium",
      headless: true,
      timeout: 15_000,
      args: [
        `--disable-extensions-except=${extensionPath}`,
        `--load-extension=${extensionPath}`,
        `--ignore-certificate-errors-spki-list=${websiteCertificatePin}`,
        "--disable-dev-shm-usage",
        "--window-size=1280,900",
      ],
      viewport: {
        width: 1280,
        height: 900,
      },
    });
    markProgress("chromium-launched");
    await context.tracing.start({
      screenshots: true,
      snapshots: true,
      sources: true,
    });
    markProgress("playwright-tracing-started");
    await expect
      .poll(() =>
        context
          ?.serviceWorkers()
          .some((worker) =>
            worker.url().startsWith(`chrome-extension://${extensionID}/`),
          ),
      )
      .toBe(true);
    markProgress("extension-background-ready");

    popup = await openPopup(context);
    const header = popup.locator(".popup-header");
    const brand = header.locator("#brand");
    const label = header.locator("#vault-label");
    const indicator = header.locator("#vault-header");
    await expect(brand).toBeVisible();
    await expect(brand).toHaveText("Paw");
    await expect(indicator).toBeHidden();
    await checkPopupSize(popup);
    await popup.locator("main").screenshot({
      path: "/artifacts/popup-disconnected.png",
    });
    hidePaw();
    await popup
      .getByRole("button", {
        name: "Connect",
      })
      .click();
    await expect(popup.getByRole("alert")).toHaveText(
      "In Paw, unlock a vault with Browser integration enabled, then select Connect.",
    );
    markProgress("locked-vault-rejected");
    await expect.poll(pawHasFocus).toBe(true);
    markProgress("locked-paw-window-focused");
    unlockSyntheticVault("synthetic-e2e-master-password");
    markProgress("gui-unlock-input-sent");
    await expect.poll(pawWindowTitle).toBe("E2E - Paw");
    markProgress("vault-unlocked-in-gui");
    hidePaw();
    await popup
      .getByRole("button", {
        name: "Connect",
      })
      .click();
    await expect(
      popup.getByRole("region", {
        name: "Confirm access in Paw",
      }),
    ).toBeVisible();
    await expect.poll(nativeHostProcessIsRunning).toBe(true);
    await expect.poll(pawHasFocus).toBe(true);
    markProgress("approval-dialog-visible");
    await expect(brand).toBeVisible();
    await expect(indicator).toBeHidden();
    await checkPopupSize(popup);
    await popup.locator("main").screenshot({
      path: "/artifacts/popup-authorizing.png",
    });
    activateAuthorizationButton("Allow");
    markProgress("allow-clicked");
    await expect(
      popup.getByRole("region", {
        name: "Connected to Paw",
        exact: true,
      }),
    ).toBeVisible();
    markProgress("extension-authorized");

    const search = popup.getByRole("searchbox", {
      name: "Search logins",
    });
    await expect(search).toBeFocused();
    const login = popup.getByRole("listitem").filter({
      hasText: "Synthetic login",
    });
    await expect(
      login.getByText("Synthetic login", {
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      login.getByText("synthetic@example.invalid", {
        exact: true,
      }),
    ).toBeVisible();
    const selector = header.locator("#vault-trigger");
    await expect(brand).toBeHidden();
    await expect(label).toHaveText("All vaults");
    await expect(popup.locator("#locked-notice")).toBeVisible();
    await expect(popup.locator("#locked-notice")).toHaveText("1 locked");
    await expect(label.locator(".vault-icon img:visible")).toHaveAttribute(
      "src",
      /\/vault\.png$/,
    );
    await expect(selector).toHaveJSProperty("value", "");
    await expect(popup.locator("#vault-menu button")).toHaveText([
      "All vaults",
      "E2E",
      "Work",
    ]);
    await expect(
      popup.locator('#vault-menu [role="group"] button').filter({
        hasText: "Work",
      }),
    ).toBeEnabled();
    expect(
      await selector.evaluate(
        (node) => getComputedStyle(node, "::after").content,
      ),
    ).not.toBe("none");
    await expect(selector).toHaveAccessibleName("Vault: All vaults");
    await selector.click();
    await captureThemes(popup, "vault-menu");
    await popup.keyboard.press("Escape");
    await expect(selector).toBeFocused();
    await expect(
      popup.locator("#authorized-view > :first-child > :first-child"),
    ).toHaveId("search-input");
    await expect(login.locator(".vault-badge")).toHaveCount(0);
    await expect(login.getByText("E2E")).toHaveCount(0);
    const initial = login.getByText("S", {
      exact: true,
    });
    await expect(initial).toBeVisible();
    await checkPopupSize(popup);
    for (const label of await login
      .locator(".login-title, .login-subtitle")
      .all()) {
      expect(
        await label.evaluate(
          (element) => element.scrollWidth <= element.clientWidth,
        ),
      ).toBe(true);
    }
    // Exercise overflow with copies of the rendered fixture. Searching below
    // replaces the entire list with fresh results from Paw.
    await login.evaluate((row) => {
      for (let index = 0; index < 12; index++) {
        row.after(row.cloneNode(true));
      }
    });
    await expect(popup.locator("main")).toHaveCSS("height", "544px");
    const results = popup.locator("#results");
    expect(
      await results.evaluate((element) => {
        element.scrollTop = element.scrollHeight;
        return (
          element.scrollTop > 0 && element.scrollWidth <= element.clientWidth
        );
      }),
    ).toBe(true);
    expect(
      await popup.evaluate(
        () => document.documentElement.scrollHeight <= window.innerHeight,
      ),
    ).toBe(true);
    await search.fill("no-synthetic-match");
    await expect(popup.getByText("No matching logins.")).toBeVisible();
    await expect(login).toHaveCount(0);
    await search.fill("synthetic");
    await expect(login).toBeVisible();
    await search.press("End");
    await search.press("Shift+Home");
    expect(
      await search.evaluate(
        (node) =>
          node instanceof HTMLInputElement &&
          node.selectionStart === 0 &&
          node.selectionEnd === node.value.length,
      ),
    ).toBe(true);
    await search.fill("");
    await expect(login).toBeVisible();

    for (const [colorScheme, color] of [
      [
        "light",
        "rgb(219, 234, 254)",
      ],
      [
        "dark",
        "rgb(30, 58, 95)",
      ],
    ] as const) {
      await popup.emulateMedia({
        colorScheme,
      });
      await expect(initial.locator("..")).toHaveCSS("background-color", color);
      await popup.locator("main").screenshot({
        path: `/artifacts/popup-${colorScheme}.png`,
      });
    }

    const menu = popup.getByRole("menu", {
      name: "Login actions",
    });
    const actions = login.locator(".login-actions");
    await search.press("ArrowDown");
    await expect(actions).toBeFocused();
    await popup.keyboard.press("Alt+u");
    await checkCopy(popup, "username");
    await popup.keyboard.press("ArrowUp");
    await expect(search).toBeFocused();
    for (const selector of [
      ".login-icon-frame",
      ".login-subtitle",
      ".login-title",
    ]) {
      const content = login.locator(selector);
      await expect(content).toHaveCSS("user-select", "none");
      await content.dblclick({
        position: {
          x: 6,
          y: 8,
        },
      });
      await expect(menu).toBeVisible();
      expect(
        await popup.evaluate(() => window.getSelection()?.isCollapsed),
      ).toBe(true);
      await popup.keyboard.press("Escape");
    }
    await login.locator(".login-title").click();
    await checkActiveTrigger(popup, actions);
    await expect(menu.getByRole("menuitem")).toHaveText([
      "Copy usernameAlt+U",
      "Copy passwordAlt+P",
      "Copy OTPAlt+O",
      "View in PawAlt+V",
    ]);
    await expect(menu.getByRole("separator")).toHaveCount(1);
    for (const [index, icon] of [
      "user",
      "key-round",
      "otp",
      "paw",
    ].entries()) {
      const item = menu.getByRole("menuitem").nth(index);
      for (const theme of [
        "light",
        "dark",
      ]) {
        await expect(item.locator(`.themed-icon-${theme}`)).toHaveAttribute(
          "src",
          `/icons/ui/${theme}/${icon}.png`,
        );
      }
    }
    await captureThemes(popup, "copy-menu");
    await checkMenuBounds(popup);
    await popup.keyboard.press("Escape");
    await checkActiveTrigger(popup);
    await expect(actions).toBeFocused();
    await actions.press("Enter");
    await expect(menu.getByRole("menuitem").first()).toBeFocused();
    await popup.keyboard.press("ArrowDown");
    await expect(menu.getByText("Copy password")).toBeFocused();
    await popup.keyboard.press("Enter");
    await expect(menu).toBeHidden();
    await checkCopy(popup, "password");
    await checkActiveTrigger(popup);
    await actions.click();
    await menu.getByText("Copy OTP").click();
    await checkCopy(popup, "totp");
    await actions.click();
    await search.click({
      position: {
        x: 10,
        y: 12,
      },
    });
    await checkActiveTrigger(popup);

    const chooser = login.getByRole("button", {
      name: "Open websites for Synthetic login",
    });
    const firstWebsite = login.getByRole("button", {
      name: "Open website for Synthetic login: https://example.invalid/login",
    });
    const tabCount = context.pages().length;
    await actions.press("Alt+g");
    await expect(firstWebsite).toBeFocused();
    expect(context.pages()).toHaveLength(tabCount);
    await chooser.press("Enter");
    await expect(chooser).toHaveAttribute("aria-expanded", "false");
    await search.press("Tab");
    await expect(popup.locator("#new-login")).toBeFocused();
    await popup.keyboard.press("Tab");
    await expect(chooser).toBeFocused();
    await chooser.press("Enter");
    await expect(menu).toBeHidden();
    await expect(chooser).toHaveAttribute("aria-expanded", "true");
    await expect(
      login.getByRole("button", {
        name: "Open website for Synthetic login: https://example.invalid/login",
      }),
    ).toBeVisible();
    await expect(
      login.getByRole("button", {
        name: /http:\/\/127\.0\.0\.1:8787/,
      }),
    ).toHaveCount(0);
    const destination = "https://127.0.0.1:8787/login?source=paw#form";
    const website = login.getByRole("button", {
      name: `Open website for Synthetic login: ${destination}`,
    });
    await chooser.press("Tab");
    await popup.keyboard.press("Tab");
    await expect(website).toBeFocused();
    // Serve the extension-created tab's first navigation without external network access.
    const server = createServer(
      {
        cert: websiteTLS,
        key: websiteTLS,
      },
      (request, response) => {
        response.statusCode = request.url === "/login?source=paw" ? 200 : 404;
        response.setHeader("Content-Type", "text/plain");
        response.end("Synthetic website");
      },
    );
    try {
      server.listen(8787, "127.0.0.1");
      await once(server, "listening");
      const [websitePage] = await Promise.all([
        context.waitForEvent("page"),
        website.press("Enter"),
      ]);
      await expect(websitePage).toHaveURL(destination);
      await expect(websitePage.getByText("Synthetic website")).toBeVisible();
      await websitePage.close();
    } finally {
      server.close();
      server.closeAllConnections();
    }
    markProgress("authorized-popup-interactions-verified");

    // A fresh search clears stale logins while retaining the locked catalog.
    await expect(login).toBeVisible();
    lockActiveVault();
    await search.fill("synthetic login");
    await expect(results).toBeEmpty();
    await expect(indicator).toBeVisible();
    await expect(popup.locator("#connect-button")).toBeHidden();
    await expect(popup.locator("#locked-notice")).toBeVisible();
    await expect(popup.locator("#locked-notice")).toHaveText("2 locked");
    await expect(popup.locator('#vault-menu [role="group"] button')).toHaveText(
      [
        "E2E",
        "Work",
      ],
    );
    // Reselect the locked vault so Paw updates its title before the asynchronous unlock.
    execFileSync("xdotool", [
      "key",
      "ctrl+1",
    ]);
    await expect.poll(pawWindowTitle).toBe("Paw");
    unlockSyntheticVault("synthetic-e2e-master-password");
    await expect.poll(pawWindowTitle).toBe("E2E - Paw");
    hidePaw();
    await search.fill("");
    await expect(login).toBeVisible();
    await expect(search).toHaveValue("");

    // Both opening and refocusing Work close the requesting popup.
    for (let attempt = 0; attempt < 2; attempt++) {
      const navigation = await context.newPage();
      await navigation.goto(popup.url());
      hidePaw();
      await Promise.all([
        navigation.waitForEvent("close", {
          timeout: 8000,
        }),
        chooseVault(navigation, "Work"),
      ]);
      await expect.poll(pawWindowTitle).toBe("Paw");
      await expect.poll(pawHasFocus).toBe(true);
    }
    await chooseVault(popup, "E2E");
    await expect(label).toHaveText("E2E");
    await expect(login).toBeVisible();
    unlockSyntheticVault("synthetic-e2e-master-password");
    await expect.poll(pawWindowTitle).toBe("Work - Paw");
    markProgress("work-vault-unlocked");

    // A standalone extension page has no toolbar activeTab grant. Supply
    // a stable tab context and let Paw perform the actual origin matching.
    await popup.addInitScript(() => {
      if (
        "chrome" in window &&
        window.chrome &&
        typeof window.chrome === "object" &&
        "tabs" in window.chrome &&
        window.chrome.tabs
      ) {
        Object.defineProperty(window.chrome.tabs, "query", {
          value: async () => [
            {
              id: 1,
              windowId: 2,
              url: "https://example.invalid/path",
              title: "Browser draft",
            },
          ],
        });
      }
    });
    await popup.reload();
    await expect(selector).toBeVisible();
    await expect(selector).toHaveJSProperty("value", "");
    await expect(popup.locator("#vault-menu button")).toHaveText([
      "All vaults",
      "E2E",
      "Work",
    ]);
    await expect(popup.locator('#vault-menu [role="group"]')).toHaveCount(0);
    await expect(label).toHaveText("All vaults");
    await expect(brand).toBeHidden();
    await expect(popup.locator("#locked-notice")).toBeHidden();
    expect(
      await selector.evaluate(
        (node) => getComputedStyle(node, "::after").content,
      ),
    ).not.toBe("none");
    await expect(label.locator("img:visible")).toHaveAttribute(
      "src",
      /\/vault\.png$/,
    );
    await checkPopupSize(popup);
    const groups = popup.locator(".login-group");
    await expect(groups.locator("h2")).toHaveText([
      "For this website",
      "Other logins",
    ]);
    const matches = groups.first();
    await expect(matches.locator(".vault-name")).toHaveText([
      "E2E",
      "Work",
    ]);
    await expect(matches.locator(".login-heading .vault-icon")).toHaveCount(2);
    await expect(
      matches.locator(".login-heading .vault-name:visible"),
    ).toHaveCount(2);
    const other = groups.last().getByRole("listitem");
    await expect(other).toContainText("Team calendar");
    await checkLoginLayout(popup.getByRole("listitem"));
    await actions.click();
    await checkActiveTrigger(popup, actions);
    await checkMenuBounds(popup);
    await captureThemes(popup, "menu");
    await checkActiveTrigger(popup, actions);
    await menu.getByText("Copy username").click();
    await checkCopy(popup, "username");
    await matches
      .getByRole("listitem")
      .last()
      .locator(".login-actions")
      .click();
    await menu.getByText("Copy password").click();
    await checkCopy(popup, "work");
    await actions.click();
    await other.locator(".login-title").click({
      position: {
        x: 6,
        y: 8,
      },
    });
    await expect(actions).toHaveAttribute("aria-expanded", "false");
    await checkActiveTrigger(popup, other.locator(".login-actions"));
    await expect(menu.getByRole("menuitem")).toHaveText([
      "Copy usernameAlt+U",
      "Copy passwordAlt+P",
      "View in PawAlt+V",
      "Add websiteAlt+A",
    ]);
    await expect(menu.getByRole("separator")).toHaveCount(1);
    const addWebsite = menu.getByRole("menuitem", {
      name: "Add website",
    });
    await expect(addWebsite).toHaveAttribute("aria-keyshortcuts", "Alt+A");
    for (const theme of [
      "light",
      "dark",
    ]) {
      await expect(addWebsite.locator(`.themed-icon-${theme}`)).toHaveAttribute(
        "src",
        `/icons/ui/${theme}/globe.png`,
      );
    }
    await checkMenuBounds(popup);
    await menu.getByText("Copy username").click();
    await checkCopy(popup, "team");
    const badge = other.locator(".login-heading").getByRole("img", {
      name: "Work",
    });
    const name = badge.locator(".vault-name");
    await expect(name).toBeHidden();
    for (const colorScheme of [
      "light",
      "dark",
    ] as const) {
      await popup.emulateMedia({
        colorScheme,
      });
      await expect(
        matches.locator(".vault-icon img:visible").first(),
      ).toHaveAttribute("src", `/icons/ui/${colorScheme}/paw.png`);
      await expect(
        matches.locator(".vault-icon img:visible").last(),
      ).toHaveAttribute(
        "src",
        `/icons/ui/${colorScheme}/briefcase-business.png`,
      );
      await expect(badge.locator("img:visible")).toHaveAttribute(
        "src",
        `/icons/ui/${colorScheme}/briefcase-business.png`,
      );
      await expect(badge.locator(".vault-icon")).toHaveCSS(
        "background-color",
        colorScheme === "light" ? "rgb(220, 252, 231)" : "rgb(23, 59, 42)",
      );
      await popup.locator("main").screenshot({
        path: `/artifacts/popup-multi-${colorScheme}.png`,
      });
    }
    const bounds = await other.boundingBox();
    await badge.hover();
    await checkVaultTooltip(badge, "Work");
    expect(await other.boundingBox()).toEqual(bounds);
    await search.hover();
    await expect(name).toBeHidden();
    await matches.getByRole("button").last().press("Tab");
    await expect(badge).toBeFocused();
    await checkVaultTooltip(badge, "Work");
    expect(await other.boundingBox()).toEqual(bounds);
    await actions.click();
    await checkActiveTrigger(popup, actions);
    await search.fill("synthetic");
    await expect(popup.getByRole("listitem")).toHaveCount(2);
    await checkActiveTrigger(popup);
    await actions.click();
    await checkActiveTrigger(popup, actions);
    for (const [label, title] of [
      [
        "Work",
        "Synthetic team",
      ],
      [
        "E2E",
        "Synthetic login",
      ],
    ] as const) {
      await chooseVault(popup, label);
      await expect(search).toHaveValue("synthetic");
      await expect(header.locator("#vault-label")).toHaveText(label);
      await expect(header.locator("#vault-label img:visible")).toHaveAttribute(
        "src",
        label === "Work" ? /\/briefcase-business\.png$/ : /\/paw\.png$/,
      );
      await expect(popup.locator(".login-title")).toHaveText([
        title,
      ]);
      await expect(results.locator(".vault-badge")).toHaveCount(0);
      await checkActiveTrigger(popup);
      if (label === "Work") await captureThemes(popup, "selected");
      await expect(
        results.getByText(label, {
          exact: true,
        }),
      ).toHaveCount(0);
    }
    await chooseVault(popup, "All vaults");
    await expect(matches.locator(".vault-name")).toHaveText([
      "E2E",
      "Work",
    ]);
    await search.fill("no-synthetic-match");
    await expect(popup.getByText("No matching logins.")).toBeVisible();
    await expect(popup.locator("#vault-menu button")).toHaveCount(3);
    markProgress("multi-vault-selection-verified");
    await checkLongLabels(popup);
    await chooseVault(popup, "Work");
    await expect(popup.locator(".login-title")).toHaveText([
      "Synthetic team",
      "Team calendar",
    ]);
    // An opened editor is still a draft. Search again on both sides of Save.
    const calendar = popup.getByRole("listitem").filter({
      hasText: "Team calendar",
    });
    await expect(calendar.locator(".login-fill")).toHaveCount(0);
    await calendar.locator(".login-actions").click();
    await addWebsite.click();
    await expect(popup.locator("html")).toHaveAttribute(
      "data-close-requested",
      "true",
    );
    await expect.poll(pawHasFocus).toBe(true);
    await popup.reload();
    await expect(calendar).toBeVisible();
    await expect(calendar.locator(".login-fill")).toHaveCount(0);
    clickLoginHeader("Save");
    await popup.reload();
    await expect(
      calendar.getByRole("button", {
        name: "Fill Team calendar",
      }),
    ).toBeVisible();
    await calendar.locator(".login-actions").click();
    await expect(addWebsite).toHaveCount(0);
    await expect(menu.getByText("Fill password")).toBeVisible();
    await popup.keyboard.press("Escape");
    clickLoginHeader("Back");
    await chooseVault(popup, "Work");
    await expect(popup.locator(".login-title")).toHaveCount(2);
    await popup
      .getByRole("button", {
        name: "New login in Paw",
      })
      .click();
    await expect(popup.locator("html")).toHaveAttribute(
      "data-close-requested",
      "true",
    );
    await expect.poll(pawHasFocus).toBe(true);
    await popup.reload();
    await expect(popup.locator(".login-title")).toHaveCount(3);
    await expect(popup.getByText("Browser draft")).toHaveCount(0);
    clickLoginHeader("Save");
    await popup.reload();
    await chooseVault(popup, "Work");
    await expect(
      popup.getByRole("button", {
        name: "Fill Browser draft",
      }),
    ).toBeVisible();
    clickLoginHeader("Back");
    // Keep a stale Work result while the first popup confirms the lock
    // through Paw's real search response.
    const stale = await context.newPage();
    await stale.goto(popup.url());
    const teamActions = stale.getByRole("button", {
      name: "Actions for Synthetic team",
    });
    await teamActions.click();
    await stale.evaluate(() => navigator.clipboard.writeText("unchanged"));
    lockActiveVault();
    await popup.bringToFront();
    await search.fill("synthetic");
    await expect(label).toHaveText("All vaults");
    await expect(selector).toHaveJSProperty("value", "");
    await expect(popup.locator("#vault-menu button")).toHaveText([
      "All vaults",
      "E2E",
      "Work",
    ]);
    await expect(
      popup.locator('#vault-menu [role="group"] button').filter({
        hasText: "Work",
      }),
    ).toBeEnabled();
    await expect(popup.locator("#locked-notice")).toBeVisible();
    await expect(search).toHaveValue("synthetic");
    await expect(popup.locator(".login-title")).toHaveText([
      "Synthetic login",
    ]);
    await expect(results.locator(".vault-badge")).toHaveCount(0);

    await stale.bringToFront();
    await stale
      .getByRole("menuitem", {
        name: "Copy password",
      })
      .click();
    await expect(stale.locator("#action-feedback")).toHaveText(
      "Credential unavailable",
    );
    await checkClipboard(stale, "sentinel");
    await expect(stale.locator(".login-title")).toHaveText([
      "Synthetic login",
    ]);
    await expect(stale.locator("#locked-notice")).toBeVisible();
    await expect(stale.locator("#search-input")).toBeFocused();
    await stale.keyboard.press("ArrowDown");
    await expect(stale.locator(".login-actions")).toBeFocused();

    await stale
      .getByRole("button", {
        name: "Actions for Synthetic login",
      })
      .click();
    await popup.bringToFront();
    await popup
      .getByRole("button", {
        name: "Disconnect",
      })
      .click();
    await expect(
      popup.getByRole("region", {
        name: "Not connected to Paw",
      }),
    ).toBeVisible();
    markProgress("extension-disconnected");
    await stale.bringToFront();
    await expect(stale.locator("#connect-button")).toBeVisible();
    await expect(stale.locator("#new-login")).toBeHidden();
    await expect(stale.locator("#credential-menu")).toBeEmpty();
    await expect(stale.locator("#vault-menu")).toBeEmpty();
    await expect(stale.locator(".vault-badge")).toHaveCount(0);
    await expect(stale.locator("#locked-notice")).toBeHidden();
    await expect(stale.locator("#search-input")).toHaveValue("");
    await expect(stale.locator("#vault-trigger")).not.toHaveAttribute("title");
    await expect(stale.locator("#vault-trigger")).not.toHaveAttribute("value");
    await expect(stale.locator("#vault-trigger")).not.toHaveAttribute(
      "aria-label",
    );
    await expect(stale.locator("#results")).toBeEmpty();
    await checkClipboard(stale, "sentinel");
    await stale.close();
    await popup.bringToFront();
    await expect(brand).toBeVisible();
    await expect(indicator).toBeHidden();
    hidePaw();
    await popup
      .getByRole("button", {
        name: "Connect",
      })
      .click();
    await expect(
      popup.getByRole("region", {
        name: "Confirm access in Paw",
      }),
    ).toBeVisible();
    await expect.poll(pawHasFocus).toBe(true);
    markProgress("denial-dialog-visible");
    await expect(popup.locator("#connection-detail")).toHaveText(
      "Choose Allow or Deny in Paw.",
    );
    activateAuthorizationButton("Deny");
    markProgress("deny-clicked");
    await expect(
      popup.getByRole("region", {
        name: "Not connected to Paw",
      }),
    ).toBeVisible();
    await expect(popup.getByRole("alert")).toHaveText(
      "Access denied. Select Connect to request access again.",
    );
    markProgress("extension-denial-confirmed");
  } finally {
    markProgress("cleanup-started");
    if (context) {
      if (popup) {
        markProgress("popup-screenshot-started");
        await popup
          .screenshot({
            path: "/artifacts/popup-final.png",
          })
          .catch(() => undefined);
        markProgress("popup-screenshot-finished");
      }
      markProgress("trace-stop-started");
      await context.tracing
        .stop({
          path: "/artifacts/playwright-trace.zip",
        })
        .catch(() => undefined);
      markProgress("trace-stop-finished");
    }
    markProgress("browser-close-started");
    await context?.close();
    markProgress("browser-close-finished");
  }
});
