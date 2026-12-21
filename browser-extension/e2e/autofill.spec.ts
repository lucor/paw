// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { compileFunction } from "node:vm";
import { expect, test } from "@playwright/test";
import type { FillStart } from "../utils/autofill-messages.ts";
import type {
  CredentialField,
  CredentialResult,
} from "../utils/browser-protocol.ts";

// StartListener models the temporary WebExtension channel, including malformed runtime data.
type StartListener = (
  message: unknown,
  sender: {
    id: string;
  },
  respond: (status: boolean) => void,
) => boolean | undefined;

import { EventPort, FakePort } from "../utils/test-helpers/fake-port.ts";

// FillOptions controls changes to the document and simulated credential replies.
type FillOptions = {
  field?: CredentialField;
  focus?: string;
  fullPage?: boolean;
  unrelated?: boolean;
  replaceSubmit?: boolean;
  outside?: "password" | "hint";
  offscreen?: boolean;
  react?: boolean;
  onInput?: boolean;
  mutation?:
    | "duplicate"
    | "replace"
    | "expire"
    | "remove"
    | "purpose"
    | "action"
    | "owner"
    | "populated"
    | "spa"
    | "restore";
  changeFocus?: "other" | "return";
  changeConstraint?: boolean;
  partial?: false | CredentialResult;
};

declare global {
  // Window exposes the simulated popup state and the captured injection to Playwright.
  interface Window {
    listeners: Set<StartListener>;
    requests: string[];
    popupState: {
      commands: {
        type: string;
      }[];
      didClose?: boolean;
      success?: boolean;
      copied?: string;
    };
    finish: (instanceId: string) => Promise<{
      status: boolean;
      requests: number;
      fields: unknown;
      events: string[];
      original: string[];
      current: string[];
    }>;
  }
}

// origin defines the only trusted destination for the local login fixtures.
const origin = "https://accounts.example";
// url binds the simulated active tab and the injected request to the same page.
const url = `${origin}/login`;
// login exercises username and password detection without autocomplete hints.
const login = "<input type=email><input type=password>";
// values supplies synthetic credentials shared by the browser scenarios.
const values = {
  username: "test@example.org",
  password: "synthetic",
  totp: "012345",
};
/**
 * productionScript loads the file selected by the background from a production build.
 * Only browser APIs and the Native Messaging transport are simulated.
 */
async function productionScript(build: "chrome" | "firefox") {
  const port = new FakePort();
  const onMessage = new EventPort();
  const popup = {
    id: "paw",
    url: "chrome-extension://paw/popup.html",
  };
  const injected = Promise.withResolvers<string>();
  const api = {
    runtime: {
      id: popup.id,
      // getURL supplies the extension popup URL for sender checks.
      getURL: () => popup.url,
      onMessage,
      // connectNative returns the simulated Native Messaging transport.
      connectNative: () => port,
    },
    tabs: {
      // get returns the active tab targeted by the fill command.
      get: async () => ({
        active: true,
        id: 1,
        windowId: 2,
        url,
        status: "complete",
      }),
      onActivated: new EventPort(),
      onRemoved: new EventPort(),
      onDetached: new EventPort(),
      onUpdated: new EventPort(),
    },
    windows: {
      // get returns the focused window containing the active tab.
      get: async () => ({
        id: 2,
        focused: true,
      }),
      onFocusChanged: new EventPort(),
    },
    scripting: {
      // executeScript loads the production file without executing it in Node.
      executeScript: async ({ files }: { files: string[] }) => {
        expect(files).toEqual([
          "/autofill.js",
        ]);
        injected.resolve(
          readFileSync(
            new URL(`../.output/${build}-mv3${files[0]}`, import.meta.url),
            "utf8",
          ),
        );
        return [];
      },
    },
  };
  const background = readFileSync(
    new URL(`../.output/${build}-mv3/background.js`, import.meta.url),
    "utf8",
  );
  compileFunction(background, [
    "globalThis",
  ])({
    browser: api,
    chrome: api,
  });
  const auth = new Promise<unknown>((resolve) =>
    onMessage.emit(
      {
        type: "session.authorize",
      },
      popup,
      resolve,
    ),
  );
  port.receive({
    result: {
      authorized: true,
    },
  });
  expect(await auth).toHaveProperty("status", "authorized");
  const status = new Promise((resolve) =>
    onMessage.emit(
      {
        type: "login.fill",
        tabId: 1,
        windowId: 2,
        url,
        vault_id: "v",
        item_id: "i",
      },
      popup,
      resolve,
    ),
  );
  await status;
  return injected.promise;
}

test("production popup offers explicit fill and copy actions for the selected login", async ({
  page,
}) => {
  await page.route("https://popup.example/**", (route) =>
    route.fulfill({
      path: fileURLToPath(
        new URL(
          `../.output/chrome-mv3${new URL(route.request().url()).pathname}`,
          import.meta.url,
        ),
      ),
    }),
  );
  await page.addInitScript((url) => {
    const login = {
      vault_id: "v",
      item_id: "i",
      title: "Match",
      matches_origin: true,
      has_totp: false,
      urls: [
        url,
      ],
    };
    window.popupState = {
      commands: [],
    };
    Object.defineProperty(navigator, "clipboard", {
      value: {
        // writeText records the synthetic credential copied by the popup.
        async writeText(value: string) {
          window.popupState.copied = value;
        },
      },
    });
    // close records the popup's attempt to close after a successful fill.
    window.close = () => {
      window.popupState.didClose = true;
    };
    Object.assign(window, {
      browser: {
        tabs: {
          // query returns the active tab used by the popup to match logins.
          query: async () => [
            {
              id: 1,
              windowId: 2,
              url,
            },
          ],
        },
        runtime: {
          id: "paw",
          // getURL resolves extension assets against the routed popup page.
          getURL: (path: string) => path,
          onMessage: {
            // addListener accepts subscriptions because the test sends no UI events.
            addListener() {},
          },
          // sendMessage records commands and provides the simulated background replies.
          sendMessage: async (message: { type: string }) => {
            window.popupState.commands.push(message);
            if (message.type === "session.status")
              return {
                status: "authorized",
              };
            if (message.type === "login.search")
              return {
                kind: "success",
                result: {
                  vaults: [
                    {
                      id: "v",
                      icon: "paw",
                      color: "none",
                      name: "Vault",
                    },
                  ],
                  logins: [
                    login,
                    {
                      ...login,
                      item_id: "j",
                      title: "Other",
                      matches_origin: false,
                      has_totp: true,
                    },
                    {
                      ...login,
                      item_id: "code",
                      title: "With code",
                      has_totp: true,
                    },
                  ],
                  has_locked_vaults: false,
                  truncated: false,
                  theme: "system",
                },
              };
            if (message.type === "login.fill")
              return window.popupState.success === true;
            if (message.type === "login.copy")
              return {
                kind: "success",
                result: {
                  username: "test@example.org",
                },
              };
            throw Error();
          },
        },
      },
    });
  }, url);
  await page.goto("https://popup.example/popup.html");
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  await expect(fill).toBeVisible({
    timeout: 3000,
  });
  await expect(page.locator(".login-fill")).toHaveCount(2);
  await expect(page.locator(".login-actions")).toHaveCount(3);
  await expect(page.locator(".website-action")).toHaveCount(3);
  const menu = page.getByRole("menu", {
    name: "Credential actions",
  });
  const items = menu.getByRole("menuitem");
  await page
    .getByRole("button", {
      name: "Actions for Other",
    })
    .click();
  await expect(items).toHaveText([
    "Copy username",
    "Copy password",
    "Copy TOTP",
  ]);
  await page.keyboard.press("Escape");
  const matchActions = page.getByRole("button", {
    name: "Actions for Match",
  });
  await matchActions.click();
  await expect(items).toHaveText([
    "Copy username",
    "Copy password",
    "Fill username",
    "Fill password",
  ]);
  await page.keyboard.press("Escape");
  const codeActions = page.getByRole("button", {
    name: "Actions for With code",
  });
  await codeActions.click();
  await expect(items).toHaveText([
    "Copy username",
    "Copy password",
    "Copy TOTP",
    "Fill username",
    "Fill password",
    "Fill TOTP",
  ]);
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map((command) => command.type),
    ),
  ).toStrictEqual([
    "session.status",
    "login.search",
  ]);
  await items
    .filter({
      hasText: "Copy username",
    })
    .click();
  await expect(page.getByText("Username copied")).toBeVisible();
  expect(await page.evaluate(() => window.popupState.copied)).toBe(
    "test@example.org",
  );
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "login.copy",
    params: {
      mode: "copy",
      vault_id: "v",
      item_id: "code",
      fields: [
        "username",
      ],
    },
  });
  await codeActions.click();
  await page.keyboard.press("End");
  await expect(items.last()).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(
    page.getByText("Could not fill the selected input."),
  ).toBeVisible();
  await expect(codeActions).toBeFocused();
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "code",
    field: "totp",
  });
  await fill.click();
  await expect(page.getByText("Could not fill this page.")).toBeVisible({
    timeout: 3000,
  });
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(
    await page.evaluate(() => window.popupState.commands.at(-1)),
  ).toStrictEqual({
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "i",
  });
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await fill.click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose), {
      timeout: 3000,
    })
    .toBe(true);
  await page.reload();
  await matchActions.click();
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await items
    .filter({
      hasText: "Fill password",
    })
    .click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
});

for (const build of [
  "chrome",
  "firefox",
] as const) {
  test(`${build} production script fills only its original automatic or focused plan`, async ({
    page,
  }) => {
    const source = await productionScript(build);
    await page.route(url, (route) =>
      route.fulfill({
        contentType: "text/html",
        body: "<!doctype html><body>",
      }),
    );
    await page.goto(url);
    /**
     * run records requests, events and values for one fill. Complete fixtures
     * control their own form associations. Manual fills use actual DOM focus.
     */
    async function run(html: string, opts: FillOptions = {}) {
      await page.evaluate(
        async ({ html, opts, values }) => {
          document.body.innerHTML = opts.fullPage
            ? html
            : `<form id="login">${html}</form>`;
          const form = document.querySelector("form");
          // inputs retains the original nodes so replacements cannot hide a write.
          const inputs = [
            ...document.querySelectorAll("input"),
          ];
          const last = inputs.at(-1);
          if (!last || (!form && !opts.fullPage)) {
            throw new Error("Missing required controls in the fill fixture");
          }
          if (opts.focus)
            document.querySelector<HTMLElement>(opts.focus)?.focus();
          /**
           * mutateTarget simulates page changes while credentials are pending
           * or during a synchronous input event. Unrelated changes must be safe.
           */
          const mutateTarget = () => {
            if (opts.unrelated)
              document.body.append(document.createElement("input"));
            if (opts.replaceSubmit) {
              // submit is replaced with an identical clone to test node identity.
              const submit = document.querySelector(
                "button,input[type=submit],input[type=image]",
              );
              if (!submit) throw new Error("The fixture has no submit control");
              submit.replaceWith(submit.cloneNode());
            }
            if (opts.outside === "password") last.type = "password";
            if (opts.outside === "hint") last.autocomplete = "one-time-code";
            if (opts.offscreen) last.style.transform = "translateX(110vw)";
          };
          const events: string[] = [];
          let fields: unknown = [];
          let requests = 0;
          // onsubmit records unexpected submissions without navigating away.
          document.onsubmit = (e) => {
            e.preventDefault();
            events.push("submit");
          };
          // oninput applies synchronous changes before the next field can be filled.
          document.oninput = () => {
            events.push("input");
            if (opts.react) last.replaceWith(last.cloneNode());
            if (opts.onInput) mutateTarget();
          };
          // onchange records whether the fill reached the second event for a field.
          document.onchange = () => events.push("change");
          const listeners = new Set<StartListener>();
          const id = crypto.randomUUID();
          Object.assign(window, {
            browser: {
              runtime: {
                id: "paw",
                onMessage: {
                  // addListener captures the production listener for simulated delivery.
                  addListener(listener: StartListener) {
                    listeners.add(listener);
                  },
                  // removeListener ends delivery when the script consumes a start.
                  removeListener(listener: StartListener) {
                    listeners.delete(listener);
                  },
                },
                /**
                 * sendMessage rejects requests with an unexpected operation or shape.
                 * It can change the page before returning synthetic credentials.
                 */
                sendMessage: async (message: Record<string, unknown>) => {
                  requests++;
                  if (
                    message.type !== "fill.credentials" ||
                    message.id !== id ||
                    Object.keys(message).length !== 3
                  )
                    throw Error();
                  fields = message.fields;
                  if (!opts.onInput) mutateTarget();
                  if (opts.changeFocus) {
                    document.querySelector<HTMLElement>("#other")?.focus();
                    if (opts.changeFocus === "return") last.focus();
                  }
                  if (opts.changeConstraint) last.maxLength = 100;
                  switch (opts.mutation) {
                    case "duplicate":
                      form?.append(last.cloneNode());
                      break;
                    case "replace":
                      last.replaceWith(last.cloneNode());
                      break;
                    case "expire":
                      // checkVisibility simulates expiration during the last layout check.
                      last.checkVisibility = () => {
                        Date.now = () => expires;
                        return true;
                      };
                      break;
                    case "remove":
                      last.remove();
                      break;
                    case "purpose":
                      last.autocomplete = "new-password";
                      break;
                    case "action":
                      if (form) form.action = "/other";
                      break;
                    case "owner":
                      last.setAttribute("form", "other");
                      break;
                    case "populated":
                      last.value = "user";
                      break;
                    case "spa":
                      history.pushState(null, "", "/elsewhere");
                      history.replaceState(null, "", "/login");
                      break;
                    case "restore":
                      for (const event of [
                        "pagehide",
                        "pageshow",
                      ])
                        window.dispatchEvent(
                          new PageTransitionEvent(event, {
                            persisted: true,
                          }),
                        );
                      break;
                  }
                  return (
                    opts.partial ??
                    (opts.field
                      ? {
                          [opts.field]: values[opts.field],
                        }
                      : values)
                  );
                },
              },
            },
          });
          const now = Date.now;
          let expires = 0;
          // finish simulates the background sending arguments after injection.
          window.finish = async (instanceId) => {
            expires = now() + 5000;
            const status = await new Promise<boolean>((resolve) => {
              for (const listener of listeners)
                listener(
                  {
                    type: "fill.start",
                    instanceId,
                    id,
                    url: location.href,
                    origin: location.origin,
                    expires,
                    ...(opts.field
                      ? {
                          field: opts.field,
                        }
                      : {}),
                  },
                  {
                    id: "paw",
                  },
                  resolve,
                );
            });
            if (listeners.size) throw Error("Listener leaked");
            Date.now = now;
            return {
              status,
              requests,
              fields,
              events,
              original: inputs.map((i) => i.value),
              current: [
                ...document.querySelectorAll("input"),
              ].map((i) => i.value),
            };
          };
        },
        {
          html,
          opts,
          values,
        },
      );
      const instanceId = await page.evaluate(source);
      if (typeof instanceId !== "string") throw Error("Missing instance ID");
      return page.evaluate((id: string) => window.finish(id), instanceId);
    }
    // fixture reproduces a login with hidden metadata and unrelated hidden text.
    const fixture = readFileSync(
      new URL("./login.html", import.meta.url),
      "utf8",
    );
    const result = await run(fixture, {
      fullPage: true,
      unrelated: true,
    });
    expect(result.status).toBe(true);
    expect(result.fields).toStrictEqual([
      "username",
      "password",
    ]);
    expect(result.original).toStrictEqual([
      "token",
      "/",
      values.username,
      values.password,
      "",
      "Sign in",
    ]);
    expect(result.events).toStrictEqual([
      "input",
      "change",
      "input",
      "change",
    ]);
    // replaced tests whether replacing the unique submitter invalidates the plan.
    const replaced = await run(fixture, {
      fullPage: true,
      replaceSubmit: true,
    });
    expect(replaced.requests).toBe(1);
    expect(replaced.status).toBe(false);
    expect(replaced.events).toStrictEqual([]);
    for (const submit of [
      '<button form="login">Continue</button>',
      '<input type="image" form="login">',
    ]) {
      const html = `${login}</form>${submit}`;
      expect((await run(html)).status).toBe(true);
      const result = await run(html, {
        replaceSubmit: true,
      });
      expect(result.status).toBe(false);
    }
    for (const html of [
      "<input hidden><input type=password>",
      "<input type=password><input hidden>",
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe(true);
      expect(result.fields).toStrictEqual([
        "password",
      ]);
      expect(result.original).toStrictEqual(
        html.startsWith("<input hidden>")
          ? [
              "",
              values.password,
            ]
          : [
              values.password,
              "",
            ],
      );
    }
    for (const html of [
      `${login}<button></button><input type=submit>`,
      `${login}<button formaction="/first"></button></form><input type=image form=login formaction="/second">`,
    ]) {
      const result = await run(html, {
        replaceSubmit: true,
      });
      expect(result.status, html).toBe(true);
      expect(result.fields).toStrictEqual([
        "username",
        "password",
      ]);
      expect(result.events).toStrictEqual([
        "input",
        "change",
        "input",
        "change",
      ]);
    }
    for (const [html, fields] of [
      [
        "<input type=password autocomplete=one-time-code>",
        [
          "totp",
        ],
      ],
      [
        login,
        [
          "username",
          "password",
        ],
      ],
      [
        '<input autocomplete="section-a USERNAME webauthn">',
        [
          "username",
        ],
      ],
      [
        "<input type=password>",
        [
          "password",
        ],
      ],
      [
        '<input type=password style="position:fixed;left:-5px">',
        [
          "password",
        ],
      ],
      [
        "<input type=tel autocomplete=one-time-code>",
        [
          "totp",
        ],
      ],
      [
        "<input autocomplete=username><input type=password autocomplete=current-password><input autocomplete=one-time-code>",
        [
          "username",
          "password",
          "totp",
        ],
      ],
      [
        "<input type=email></form><input type=password form=login>",
        [
          "username",
          "password",
        ],
      ],
    ] satisfies [
      string,
      CredentialField[],
    ][]) {
      const result = await run(html);
      expect(result.status, html).toBe(true);
      expect(result.requests).toBe(1);
      expect(result.fields).toStrictEqual(fields);
      expect(result.original).toStrictEqual(
        fields.map((field) => values[field]),
      );
      expect(result.events).toStrictEqual(
        fields.flatMap(() => [
          "input",
          "change",
        ]),
      );
    }
    for (const html of [
      "<input>",
      "<input type=email>",
      "<input type=hidden autocomplete=username><input type=password>",
      '<input autocomplete="section-a username"><input type=password autocomplete="section-b current-password">',
      "<input type=password><input>",
      "<input autocomplete=one-time-code><input autocomplete=one-time-code>",
      "<input type=password autocomplete=new-password>",
      "<input type=password><input type=password autocomplete=new-password>",
      '<input autocomplete="username current-password"><input type=password>',
      "<input type=password><input type=password>",
      `${login}<button></button></form><input type=image form=login formaction="https://other.example/">`,
      `${login}<button formaction="https://other.example/"></button><input type=submit>`,
      '<input autocomplete="  section-a  username "><input type=password autocomplete="  section-b   current-password ">',
      `${login}</form><input type=image form=login formaction="https://other.example/">`,
      `<input>${login}`,
      `${login}</form><form>${login}`,
      `${login}<button formaction="https://other.example/">Submit</button>`,
      `</form><form action="http://accounts.example/">${login}`,
      `</form><form action="https://sub.accounts.example/">${login}`,
      ...[
        "hidden autocomplete=username",
        "disabled",
        "readonly",
        "style=opacity:0",
        "style=display:none",
        "style=position:fixed;left:100vw",
        "style=position:fixed;right:100vw",
        "style=position:fixed;top:100vh",
        "style=position:fixed;bottom:100vh",
        "value=user",
      ].map((attr) => `<input ${attr}><input type=password>`),
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe(false);
      expect(result.requests, html).toBe(0);
      expect(result.events).toStrictEqual([]);
    }
    for (const mutation of [
      "expire",
      "duplicate",
      "replace",
      "remove",
      "owner",
      "purpose",
      "action",
      "spa",
      "restore",
      "populated",
    ] as const) {
      const result = await run(login, {
        mutation,
      });
      expect(result.requests).toBe(1);
      expect(result.status, mutation).toBe(false);
      expect(result.events).toStrictEqual([]);
      expect(result.original).toStrictEqual([
        "",
        mutation === "populated" ? "user" : "",
      ]);
      expect(result.current.every((value) => !value || value === "user")).toBe(
        true,
      );
    }
    for (const partial of [
      false,
      {},
      {
        username: "test",
      },
      {
        password: "test",
      },
      {
        username: "test",
        password: "",
      },
    ] satisfies FillOptions["partial"][]) {
      const result = await run(login, {
        partial,
      });
      expect(result.status).toBe(false);
      expect(result.original).toStrictEqual([
        "",
        "",
      ]);
      expect(result.events).toStrictEqual([]);
    }
    for (const onInput of [
      false,
      true,
    ]) {
      for (const outside of [
        "password",
        "hint",
        undefined,
      ] as const) {
        const html = outside ? `${login}</form><form><input>` : login;
        const result = await run(html, {
          outside,
          offscreen: !outside,
          onInput,
        });
        expect(result.requests).toBe(1);
        expect(
          result.status,
          `${outside ?? "offscreen"} onInput=${onInput}`,
        ).toBe(false);
        expect(result.events).toStrictEqual(
          onInput
            ? [
                "input",
              ]
            : [],
        );
        const expected = outside
          ? [
              "",
              "",
              "",
            ]
          : [
              "",
              "",
            ];
        if (onInput) expected[0] = values.username;
        expect(result.original).toStrictEqual(expected);
        expect(result.current).toStrictEqual(expected);
      }
    }
    const reacted = await run(login, {
      react: true,
    });
    expect(reacted.status).toBe(false);
    expect(reacted.events).toStrictEqual([
      "input",
    ]);
    expect(reacted.current).toStrictEqual([
      values.username,
      "",
    ]);
    expect(reacted.original).toStrictEqual(reacted.current);

    // Retain an unrelated input and focus only the credential target in each fixture.
    const focused = '<input id="other"><input id="chosen">';
    for (const [field, type] of [
      [
        "username",
        "text",
      ],
      [
        "username",
        "email",
      ],
      [
        "password",
        "password",
      ],
      [
        "password",
        "text",
      ],
      [
        "totp",
        "text",
      ],
      [
        "totp",
        "tel",
      ],
      [
        "totp",
        "number",
      ],
      [
        "totp",
        "password",
      ],
    ] as const) {
      const result = await run(
        `<input id="other"><input id="chosen" type="${type}">`,
        {
          fullPage: true,
          field,
          focus: "#chosen",
        },
      );
      expect(result.status, `${field} in ${type}`).toBe(true);
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual([
        field,
      ]);
      expect(result.current).toEqual([
        "",
        values[field],
      ]);
      expect(result.events).toEqual([
        "input",
        "change",
      ]);
    }

    const ambiguous =
      '<input type=password><input id="chosen" type=password autocomplete=new-password>';
    expect((await run(ambiguous)).requests).toBe(0);
    const manual = await run(ambiguous, {
      field: "password",
      focus: "#chosen",
    });
    expect(manual.status).toBe(true);
    expect(manual.fields).toEqual([
      "password",
    ]);
    expect(manual.current).toEqual([
      "",
      values.password,
    ]);

    for (const html of [
      '<input id="other">',
      '<textarea id="chosen"></textarea><input id="other">',
      '<div id="chosen" contenteditable></div><input id="other">',
      '<input id="other"><input id="chosen" type=search>',
      ...[
        "disabled",
        "readonly",
        "hidden",
        "type=hidden",
        "style=opacity:0",
        "value=typed",
        "type=password",
      ].map(
        (attribute) => `<input id="other"><input id="chosen" ${attribute}>`,
      ),
      '<form action="https://other.example/"><input id="chosen"></form>',
      '<form id="login"><input id="chosen"></form><button form="login" formaction="https://other.example/">Submit</button>',
    ]) {
      const result = await run(html, {
        fullPage: true,
        field: "username",
        focus: "#chosen",
      });
      expect(result.status, html).toBe(false);
      expect(result.requests).toBe(0);
      expect(result.events).toEqual([]);
    }

    for (const options of [
      {
        changeFocus: "other",
      },
      {
        changeFocus: "return",
      },
      {
        changeConstraint: true,
      },
      {
        mutation: "replace",
      },
      {
        mutation: "remove",
      },
      {
        mutation: "action",
      },
      {
        mutation: "owner",
      },
      {
        mutation: "spa",
      },
      {
        mutation: "restore",
      },
      {
        mutation: "populated",
      },
      {
        mutation: "expire",
      },
      {
        partial: false,
      },
      {
        partial: {
          username: "",
        },
      },
      {
        partial: {
          username: "test\nvalue",
        },
      },
      {
        partial: {
          password: "synthetic",
        },
      },
      {
        partial: {
          username: "test",
          password: "synthetic",
        },
      },
    ] satisfies FillOptions[]) {
      const result = await run(focused, {
        ...options,
        field: "username",
        focus: "#chosen",
      });
      expect(result.status, JSON.stringify(options)).toBe(false);
      expect(result.requests).toBe(1);
      expect(result.events).toEqual([]);
      expect(result.original).toEqual([
        "",
        options.mutation === "populated" ? "user" : "",
      ]);
    }
  });
}

test("only a live matching instance can consume a start once", async ({
  page,
}) => {
  const source = await productionScript("chrome");
  await page.route(url, (route) =>
    route.fulfill({
      contentType: "text/html",
      body: "<form><input type=password></form>",
    }),
  );
  await page.goto(url);
  await page.clock.install();
  await page.evaluate(() => {
    const listeners = new Set<StartListener>();
    const requests: string[] = [];
    Object.assign(window, {
      browser: {
        runtime: {
          id: "paw",
          onMessage: {
            // addListener keeps old listeners so a new injection must distinguish itself.
            addListener(listener: StartListener) {
              listeners.add(listener);
            },
            // removeListener tracks cleanup independently of completion.
            removeListener(listener: StartListener) {
              listeners.delete(listener);
            },
          },
          // sendMessage counts credential requests without returning a secret.
          async sendMessage({ id }: { id: string }) {
            requests.push(id);
            return false;
          },
        },
      },
      listeners,
      requests,
    });
  });
  // inject runs the unchanged WXT file with the simulated runtime.
  async function inject() {
    const id = await page.evaluate(source);
    if (typeof id !== "string") throw Error("Expected an injection result");
    return id;
  }
  // counts reports subscriptions and credential requests in the fixture.
  async function counts() {
    return page.evaluate(() => [
      window.listeners.size,
      window.requests.length,
    ]);
  }
  const old = await inject();
  const fresh = await inject();
  expect(old).not.toBe(fresh);
  await page.evaluate((instanceId) => {
    const message: FillStart = {
      type: "fill.start",
      instanceId,
      id: crypto.randomUUID(),
      origin: location.origin,
      url: location.href,
      expires: Date.now() + 5000,
    };
    // ignore discards the simulated status reply.
    function ignore() {}
    for (const listener of window.listeners) {
      listener(
        message,
        {
          id: "other",
        },
        ignore,
      );
      listener(
        {
          ...message,
          instanceId: crypto.randomUUID(),
        },
        {
          id: "paw",
        },
        ignore,
      );
      const extra = {
        ...message,
        extra: true,
      };
      listener(
        extra,
        {
          id: "paw",
        },
        ignore,
      );
      const invalid = {
        ...message,
        field: "seed",
      };
      listener(
        invalid,
        {
          id: "paw",
        },
        ignore,
      );
    }
    if (window.listeners.size !== 2)
      throw Error("Unrelated message consumed a listener");
    for (const listener of window.listeners) {
      listener(
        message,
        {
          id: "paw",
        },
        ignore,
      );
      listener(
        message,
        {
          id: "paw",
        },
        ignore,
      );
    }
    if (window.requests.length !== 1 || window.requests[0] !== message.id)
      throw Error("Expected one redemption");
  }, fresh);
  expect(await counts()).toEqual([
    1,
    1,
  ]);
  await page.evaluate((instanceId) => {
    for (const listener of window.listeners) {
      listener(
        {
          type: "fill.start",
          instanceId,
          id: crypto.randomUUID(),
          origin: location.origin,
          url: location.href,
          expires: Date.now() - 1,
        },
        {
          id: "paw",
        },
        () => {},
      );
    }
  }, old);
  expect(await counts()).toEqual([
    0,
    1,
  ]);
  for (const event of [
    "pagehide",
    "visibilitychange",
    "popstate",
  ]) {
    await inject();
    await page.evaluate((type) => window.dispatchEvent(new Event(type)), event);
    expect(await counts()).toEqual([
      0,
      1,
    ]);
  }
  await inject();
  await page.clock.fastForward(11000);
  expect(await counts()).toEqual([
    0,
    1,
  ]);
});
