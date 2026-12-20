import { execFileSync } from "node:child_process";
import { once } from "node:events";
import { appendFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { createServer } from "node:http";
import { fileURLToPath } from "node:url";
import {
  type BrowserContext,
  chromium,
  expect,
  type Page,
  test,
} from "@playwright/test";
import type { SearchOutcome } from "../utils/session.ts";
import {
  activateAuthorizationButton,
  hidePaw,
  lockActiveVault,
  pawHasFocus,
  selectWorkVault,
  unlockSyntheticVault,
} from "./desktop.ts";

const extensionID = "ohjpkogjiflbfojapbclppikjgdianon";
const hostManifestPath =
  "/home/paw/.config/chromium/NativeMessagingHosts/paw.json";
const progressPath = "/artifacts/e2e-progress.log";

function markProgress(stage: string): void {
  appendFileSync(progressPath, `${stage}\n`);
}

async function openPopup(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  page.setDefaultTimeout(5_000);
  page.setDefaultNavigationTimeout(10_000);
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
        if (outcome.kind === "success") {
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
  for (const login of await rows.all()) {
    expect(
      await login.evaluate((element) => {
        const rect = (selector: string) =>
          element.querySelector(selector)?.getBoundingClientRect();
        const title = rect(".login-title");
        const badge = rect(".vault-badge");
        const username = rect(".login-subtitle");
        const copy = rect(".login-copy");
        const action = rect(".website-action");
        return !!(
          title &&
          badge &&
          username &&
          copy &&
          title.right <= badge.left &&
          Math.abs(title.top - badge.top) < 1 &&
          badge.right === copy.right &&
          username.width === copy.width &&
          username.top >= badge.bottom &&
          copy.height <= 40 &&
          (!action || action.left > copy.right) &&
          element.scrollWidth <= element.clientWidth
        );
      }),
    ).toBe(true);
  }
  await checkPopupSize(page);
  await captureThemes(page, "long");
  const selector = page.getByRole("combobox");
  await selector.selectOption({
    label: labels.vault,
  });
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
  await expect(selector).toHaveValue("");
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

test("the real Paw GUI authorizes and denies the loaded extension", async () => {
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
      "Unlock an eligible vault in Paw, then try connecting again.",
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
    const selector = header.getByRole("combobox", {
      name: "Vault",
    });
    await expect(brand).toBeHidden();
    await expect(label).toHaveText("E2E");
    await expect(popup.locator("#locked-notice")).toBeVisible();
    await expect(label.locator(".vault-icon img:visible")).toHaveAttribute(
      "src",
      /\/paw\.png$/,
    );
    await expect(selector).toHaveCount(0);
    expect(
      await indicator.evaluate(
        (node) => getComputedStyle(node, "::after").content,
      ),
    ).toBe("none");
    await expect(indicator.locator("button, [tabindex]")).toHaveCount(0);
    await expect(popup.locator("#authorized-view > :first-child")).toHaveId(
      "search-input",
    );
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

    const chooser = login.getByRole("button", {
      name: "Open websites for Synthetic login",
    });
    await search.press("Tab");
    await expect(chooser).toBeFocused();
    await chooser.press("Enter");
    await expect(chooser).toHaveAttribute("aria-expanded", "true");
    await expect(
      login.getByRole("button", {
        name: "Open website for Synthetic login: https://example.invalid/login",
      }),
    ).toBeVisible();
    const destination = "http://127.0.0.1:8787/login";
    const website = login.getByRole("button", {
      name: `Open website for Synthetic login: ${destination}`,
    });
    await chooser.press("Tab");
    await popup.keyboard.press("Tab");
    await expect(website).toBeFocused();
    // Serve the selected destination inside the isolated container so the first
    // navigation of the extension-created tab can complete without a network.
    const server = createServer((request, response) => {
      response.statusCode = request.url === "/login" ? 200 : 404;
      response.setHeader("Content-Type", "text/plain");
      response.end("Synthetic website");
    });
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

    selectWorkVault();
    await expect.poll(pawWindowTitle).toBe("Paw");
    unlockSyntheticVault("synthetic-e2e-master-password");
    await expect.poll(pawWindowTitle).toBe("Work - Paw");
    markProgress("work-vault-unlocked");

    // A standalone extension page has no toolbar activeTab grant. Supply
    // only the page URL and let Paw perform the actual origin matching.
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
              url: "https://example.invalid/path",
            },
          ],
        });
      }
    });
    await popup.reload();
    await expect(selector).toBeVisible();
    await expect(selector).toHaveValue("");
    await expect(selector.locator("option")).toHaveText([
      "All vaults",
      "E2E",
      "Work",
    ]);
    await expect(label).toHaveText("All vaults");
    await expect(brand).toBeHidden();
    await expect(popup.locator("#locked-notice")).toBeHidden();
    expect(
      await indicator.evaluate(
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
      ).toHaveAttribute("src", `/icons/lucide/${colorScheme}/paw.png`);
      await expect(
        matches.locator(".vault-icon img:visible").last(),
      ).toHaveAttribute(
        "src",
        `/icons/lucide/${colorScheme}/briefcase-business.png`,
      );
      await expect(badge.locator("img:visible")).toHaveAttribute(
        "src",
        `/icons/lucide/${colorScheme}/briefcase-business.png`,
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
    await expect(name).toBeVisible();
    await expect(name).toHaveText("Work");
    expect(await other.boundingBox()).toEqual(bounds);
    await search.hover();
    await expect(name).toBeHidden();
    await matches.getByRole("button").last().press("Tab");
    await expect(badge).toBeFocused();
    await expect(name).toBeVisible();
    expect(await other.boundingBox()).toEqual(bounds);
    await search.fill("synthetic");
    await expect(popup.getByRole("listitem")).toHaveCount(2);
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
      await selector.selectOption({
        label,
      });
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
      if (label === "Work") await captureThemes(popup, "selected");
      await expect(
        results.getByText(label, {
          exact: true,
        }),
      ).toHaveCount(0);
    }
    await selector.selectOption("");
    await expect(matches.locator(".vault-name")).toHaveText([
      "E2E",
      "Work",
    ]);
    await search.fill("no-synthetic-match");
    await expect(popup.getByText("No matching logins.")).toBeVisible();
    await expect(selector.locator("option")).toHaveCount(3);
    markProgress("multi-vault-selection-verified");
    await checkLongLabels(popup);
    await selector.selectOption({
      label: "Work",
    });
    await expect(popup.locator(".login-title")).toHaveText([
      "Synthetic team",
      "Team calendar",
    ]);
    lockActiveVault();
    await search.fill("synthetic");
    await expect(label).toHaveText("E2E");
    await expect(selector).toHaveCount(0);
    await expect(popup.locator("#locked-notice")).toBeVisible();
    await expect(search).toHaveValue("synthetic");
    await expect(popup.locator(".login-title")).toHaveText([
      "Synthetic login",
    ]);
    await expect(results.locator(".vault-badge")).toHaveCount(0);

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
    activateAuthorizationButton("Deny");
    markProgress("deny-clicked");
    await expect(
      popup.getByRole("region", {
        name: "Not connected to Paw",
      }),
    ).toBeVisible();
    await expect(popup.getByRole("alert")).toHaveText(
      "Access was denied. Connect again and approve the request in Paw.",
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
