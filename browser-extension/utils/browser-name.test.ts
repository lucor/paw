// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, test } from "bun:test";
import { identifyBrowser } from "./browser-name.ts";
import { ACTION_AUTHORIZE, validateRequest } from "./browser-protocol.ts";
import { NativeMessagingClient } from "./native-messaging.ts";
import { AuthorizationSession } from "./session.ts";
import { FakePort } from "./test-helpers/fake-port.ts";

test("sends only the runtime browser name in the native authorization request", async () => {
  const port = new FakePort();
  const identification = identifyBrowser(
    {
      // getBrowserInfo supplies browser metadata through the Firefox API.
      async getBrowserInfo() {
        return {
          name: "Firefox",
          version: "123",
          vendor: "Mozilla",
        };
      },
    },
    {
      userAgentData: {
        brands: [
          {
            brand: "Google Chrome",
          },
        ],
      },
    },
  );
  const session = new AuthorizationSession(
    () => new NativeMessagingClient(port.asPort()),
    identification,
  );
  // Let the runtime lookup settle before connecting.
  await Bun.sleep(0);
  const pending = session.authorize();
  expect(port.sent).toEqual([
    {
      action: ACTION_AUTHORIZE,
      params: {
        browser_name: "Firefox",
      },
    },
  ]);
  port.receive({
    result: {
      authorized: true,
    },
  });
  expect(await pending).toEqual({
    status: "authorized",
  });
});

test("uses recognizable brands before the Chromium family", () => {
  for (const name of [
    "Google Chrome",
    "Microsoft Edge",
    "Firefox",
  ] as const) {
    const navigator = {
      userAgentData: {
        brands: [
          {
            brand: "Not A;Brand",
          },
          {
            brand: "Chromium",
            version: "123",
          },
          {
            brand: name,
          },
        ],
      },
    };
    expect(identifyBrowser({}, navigator).name).toBe(name);
  }
  expect(
    identifyBrowser(
      {},
      {
        userAgentData: {
          brands: [
            {
              brand: "Chromium",
            },
            {
              brand: "Unknown",
            },
          ],
        },
      },
    ).name,
  ).toBe("Chromium-based browser");
});

test("ignores unavailable, rejected, and malformed browser metadata", async () => {
  expect(identifyBrowser({}, {}).name).toBe("Browser");
  expect(
    identifyBrowser(
      {},
      {
        userAgentData: {
          brands: "Chromium",
        },
      },
    ).name,
  ).toBe("Browser");
  expect(
    identifyBrowser(
      {
        // getBrowserInfo simulates a browser API failure.
        getBrowserInfo() {
          return Promise.reject(new Error("unavailable"));
        },
      },
      {
        userAgentData: {
          brands: [
            {
              brand: "Microsoft Edge",
            },
          ],
        },
      },
    ).name,
  ).toBe("Microsoft Edge");
  for (const info of [
    null,
    {
      name: 7,
    },
    {
      name: "Firefox\nAllow",
    },
    {
      name: "W".repeat(41),
    },
    {
      name: "Unknown Browser",
    },
  ]) {
    const identification = identifyBrowser(
      {
        // getBrowserInfo supplies malformed browser metadata.
        async getBrowserInfo() {
          return info;
        },
      },
      {
        userAgentData: {
          brands: [
            null,
            8,
            {
              brand: 7,
            },
            {
              brand: "Not A;Brand",
            },
            {
              brand: "Unknown Browser",
            },
          ],
        },
      },
    );
    await Bun.sleep(0);
    expect(identification.name).toBe("Browser");
  }
});

test("authorization proceeds immediately when browser identification rejects or remains unresolved", async () => {
  const unresolved = Promise.withResolvers<unknown>();
  const runtimes = [
    {
      // getBrowserInfo simulates a rejected lookup.
      async getBrowserInfo() {
        throw new Error("unavailable");
      },
    },
    {
      // getBrowserInfo simulates a runtime API that never responds.
      getBrowserInfo() {
        return unresolved.promise;
      },
    },
  ];
  for (const runtime of runtimes) {
    const port = new FakePort();
    const session = new AuthorizationSession(
      () => new NativeMessagingClient(port.asPort()),
      identifyBrowser(runtime, {
        // userAgentData simulates client hints that cannot be read.
        get userAgentData(): never {
          throw new Error("unavailable");
        },
      }),
    );
    const pending = session.authorize();
    expect(port.sent).toEqual([
      {
        action: ACTION_AUTHORIZE,
        params: {
          browser_name: "Browser",
        },
      },
    ]);
    port.receive({
      result: {
        authorized: true,
      },
    });
    expect(await pending).toEqual({
      status: "authorized",
    });
  }
});

test("validates optional authorization metadata against the wire format", () => {
  expect(
    validateRequest({
      action: ACTION_AUTHORIZE,
      params: {},
    }),
  ).toBe(true);
  expect(
    validateRequest({
      action: ACTION_AUTHORIZE,
      params: {
        browser_name: "Chromium-based browser",
      },
    }),
  ).toBe(true);
  for (const params of [
    {
      browser_name: "",
    },
    {
      browser_name: null,
    },
    {
      browser_name: 42,
    },
    {
      browser_name: "Firefox\nAllow",
    },
    {
      browser_name: "Firefox ",
    },
    {
      browser_name: "Firefox\u202e",
    },
    {
      browser_name: "Unknown Browser",
    },
    {
      browser_name: "W".repeat(40),
    },
    {
      browser_name: "W".repeat(41),
    },
    {
      browser_name: "Firefox",
      version: "123",
    },
  ]) {
    expect(
      validateRequest({
        action: ACTION_AUTHORIZE,
        params,
      }),
    ).toBe(false);
  }
});
