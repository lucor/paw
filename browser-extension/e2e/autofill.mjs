// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

// Run with node --test e2e/autofill.mjs after building both production bundles.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import { compileFunction } from "node:vm";
import { chromium } from "@playwright/test";
import { EventPort, FakePort } from "../utils/test-helpers/fake-port.js";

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
let browser;
before(async () => {
  browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH,
  });
});
after(() => browser?.close());

/**
 * serializedFunction captures the injected function from a production build.
 * Only browser APIs and the Native Messaging transport are simulated.
 */
async function serializedFunction(build) {
  const port = new FakePort();
  const onMessage = new EventPort();
  const popup = {
    id: "paw",
    url: "chrome-extension://paw/popup.html",
  };
  const injected = Promise.withResolvers();
  const api = {
    runtime: {
      id: popup.id,
      getURL: () => popup.url,
      onMessage,
      connectNative: () => port,
    },
    tabs: {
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
      get: async () => ({
        id: 2,
        focused: true,
      }),
      onFocusChanged: new EventPort(),
    },
    scripting: {
      // executeScript captures the actual function without running it in Node.
      executeScript: async ({ func }) => {
        injected.resolve(func.toString());
        return [];
      },
    },
  };
  const background = readFileSync(`.output/${build}-mv3/background.js`, "utf8");
  compileFunction(background, [
    "globalThis",
  ])({
    browser: api,
    chrome: api,
  });
  const auth = new Promise((resolve) =>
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
  assert.equal((await auth).status, "authorized");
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

test("production popup waits for a successful explicit fill of a matching entry", async (t) => {
  const page = await browser.newPage();
  t.after(() => page.close());
  await page.route("https://popup.example/**", (route) =>
    route.fulfill({
      path: `.output/chrome-mv3${new URL(route.request().url()).pathname}`,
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
    window.commands = [];
    window.close = () => {
      window.didClose = true;
    };
    window.browser = {
      tabs: {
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
        getURL: (path) => path,
        onMessage: {
          addListener() {},
        },
        sendMessage: async (message) => {
          window.commands.push(message);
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
                  },
                ],
                has_locked_vaults: false,
                truncated: false,
                theme: "system",
              },
            };
          if (message.type === "login.fill") return window.success === true;
          throw Error();
        },
      },
    };
  }, url);
  await page.goto("https://popup.example/popup.html");
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  await fill.waitFor({
    timeout: 3000,
  });
  assert.equal(await page.locator(".login-fill").count(), 1);
  assert.equal(await page.locator(".login-actions").count(), 2);
  assert.equal(await page.locator(".website-action").count(), 2);
  assert.deepEqual(
    await page.evaluate(() => window.commands.map((command) => command.type)),
    [
      "session.status",
      "login.search",
    ],
  );
  await fill.click();
  await page.getByText("Could not fill this page.").waitFor({
    timeout: 3000,
  });
  assert.equal(await page.evaluate(() => window.didClose), undefined);
  assert.deepEqual(await page.evaluate(() => window.commands.at(-1)), {
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "i",
  });
  await page.evaluate(() => {
    window.success = true;
  });
  await fill.click();
  await page.waitForFunction(() => window.didClose, undefined, {
    timeout: 3000,
  });
});

for (const build of [
  "chrome",
  "firefox",
]) {
  test(`${build} production function fills only its original plan`, async (t) => {
    const source = await serializedFunction(build);
    const page = await browser.newPage();
    t.after(() => page.close());
    await page.route(url, (route) =>
      route.fulfill({
        contentType: "text/html",
        body: "<!doctype html><body>",
      }),
    );
    await page.goto(url);
    await page.addScriptTag({
      content: `window.fill=(${source});`,
    });
    /**
     * run records requests, events and values for one fill. Complete fixtures
     * keep their own form so the browser resolves real control associations.
     */
    async function run(html, opts = {}) {
      return page.evaluate(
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
          /**
           * mutateTarget simulates page changes while credentials are pending
           * or during a synchronous input event. Unrelated changes must be safe.
           */
          function mutateTarget() {
            if (opts.unrelated)
              document.body.append(document.createElement("input"));
            if (opts.replaceSubmit) {
              // submit is replaced with an identical clone to test node identity.
              const submit = document.querySelector(
                "button,input[type=submit],input[type=image]",
              );
              submit.replaceWith(submit.cloneNode());
            }
            if (opts.outside === "password") last.type = "password";
            if (opts.outside === "hint") last.autocomplete = "one-time-code";
            if (opts.offscreen) last.style.transform = "translateX(110vw)";
          }
          const events = [];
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
          window.browser = {
            runtime: {
              /**
               * sendMessage rejects requests with an unexpected operation or shape.
               * It can change the page before returning synthetic credentials.
               */
              sendMessage: async (message) => {
                requests++;
                if (
                  message.type !== "fill.credentials" ||
                  message.id !== "id" ||
                  Object.keys(message).length !== 3
                )
                  throw Error();
                window.fields = message.fields;
                if (!opts.onInput) mutateTarget();
                switch (opts.mutation) {
                  case "duplicate":
                    form.append(last.cloneNode());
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
                    form.action = "/other";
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
                return opts.partial ?? values;
              },
            },
          };
          const now = Date.now;
          const expires = now() + 10000;
          const status = await window.fill(
            "id",
            location.href,
            location.origin,
            expires,
          );
          Date.now = now;
          return {
            status,
            requests,
            fields: requests ? window.fields : [],
            events,
            original: inputs.map((i) => i.value),
            current: [
              ...document.querySelectorAll("input"),
            ].map((i) => i.value),
          };
        },
        {
          html,
          opts,
          values,
        },
      );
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
    assert.equal(result.status, true);
    assert.deepEqual(result.fields, [
      "username",
      "password",
    ]);
    assert.deepEqual(result.original, [
      "token",
      "/",
      values.username,
      values.password,
      "",
      "Sign in",
    ]);
    assert.deepEqual(result.events, [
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
    assert.equal(replaced.requests, 1);
    assert.equal(replaced.status, false);
    assert.deepEqual(replaced.events, []);
    for (const submit of [
      '<button form="login">Continue</button>',
      '<input type="image" form="login">',
    ]) {
      const html = `${login}</form>${submit}`;
      assert.equal((await run(html)).status, true);
      assert.equal(
        (
          await run(html, {
            replaceSubmit: true,
          })
        ).status,
        false,
      );
    }
    for (const html of [
      "<input hidden><input type=password>",
      "<input type=password><input hidden>",
    ]) {
      const result = await run(html);
      assert.equal(result.status, true, html);
      assert.deepEqual(result.fields, [
        "password",
      ]);
      assert.deepEqual(
        result.original,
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
      assert.equal(result.status, true, html);
      assert.deepEqual(result.fields, [
        "username",
        "password",
      ]);
      assert.deepEqual(result.events, [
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
    ]) {
      const result = await run(html);
      assert.equal(result.status, true, html);
      assert.equal(result.requests, 1);
      assert.deepEqual(result.fields, fields);
      assert.deepEqual(
        result.original,
        fields.map((field) => values[field]),
      );
      assert.deepEqual(
        result.events,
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
      assert.equal(result.status, false, html);
      assert.equal(result.requests, 0, html);
      assert.deepEqual(result.events, []);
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
    ]) {
      const result = await run(login, {
        mutation,
      });
      assert.equal(result.requests, 1);
      assert.equal(result.status, false, mutation);
      assert.deepEqual(result.events, []);
      assert.deepEqual(result.original, [
        "",
        mutation === "populated" ? "user" : "",
      ]);
      assert.ok(result.current.every((value) => !value || value === "user"));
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
    ]) {
      const result = await run(login, {
        partial,
      });
      assert.equal(result.status, false);
      assert.deepEqual(result.original, [
        "",
        "",
      ]);
      assert.deepEqual(result.events, []);
    }
    for (const onInput of [
      false,
      true,
    ]) {
      for (const outside of [
        "password",
        "hint",
        undefined,
      ]) {
        const html = outside ? `${login}</form><form><input>` : login;
        const result = await run(html, {
          outside,
          offscreen: !outside,
          onInput,
        });
        assert.equal(result.requests, 1);
        assert.equal(
          result.status,
          false,
          `${outside ?? "offscreen"} onInput=${onInput}`,
        );
        assert.deepEqual(
          result.events,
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
        assert.deepEqual(result.original, expected);
        assert.deepEqual(result.current, expected);
      }
    }
    const reacted = await run(login, {
      react: true,
    });
    assert.equal(reacted.status, false);
    assert.deepEqual(reacted.events, [
      "input",
    ]);
    assert.deepEqual(reacted.current, [
      values.username,
      "",
    ]);
    assert.deepEqual(reacted.original, reacted.current);
  });
}
