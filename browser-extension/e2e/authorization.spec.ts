import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import {
  type BrowserContext,
  chromium,
  expect,
  type Page,
  test,
} from "@playwright/test";
import {
  activateAuthorizationButton,
  hidePaw,
  pawHasFocus,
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
    activateAuthorizationButton("Allow");
    markProgress("allow-clicked");
    await expect(
      popup.getByRole("region", {
        name: "Connected to Paw",
        exact: true,
      }),
    ).toBeVisible();
    markProgress("extension-authorized");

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
