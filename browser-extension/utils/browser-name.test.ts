// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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
    "Brave",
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

test("prefers the Brave brand over Chromium and Google Chrome", () => {
  const navigator = {
    userAgentData: {
      brands: [
        {
          brand: "Chromium",
        },
        {
          brand: "Google Chrome",
        },
        {
          brand: "Brave",
        },
      ],
    },
  };
  expect(identifyBrowser({}, navigator).name).toBe("Brave");
});

// ladybirdUserAgent is the User-Agent reported by Ladybird 2026.52.1.
const ladybirdUserAgent =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Ladybird/2026.52.1 AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36";

test("identifies Ladybird from the User-Agent without other metadata", () => {
  expect(
    identifyBrowser(
      {},
      {
        userAgent: ladybirdUserAgent,
      },
    ).name,
  ).toBe("Ladybird");
});

test("prefers explicit Ladybird identification over Chromium and Google Chrome metadata", async () => {
  for (const brand of [
    "Chromium",
    "Google Chrome",
  ]) {
    const identification = identifyBrowser(
      {
        // getBrowserInfo supplies a competing runtime label.
        async getBrowserInfo() {
          return {
            name: brand,
          };
        },
      },
      {
        userAgent: ladybirdUserAgent,
        userAgentData: {
          brands: [
            {
              brand,
            },
          ],
        },
      },
    );
    expect(identification.name).toBe("Ladybird");
    await Bun.sleep(0);
    expect(identification.name).toBe("Ladybird");
  }
});

test("falls back to Client Hints when the User-Agent cannot identify Ladybird", () => {
  const userAgentData = {
    brands: [
      {
        brand: "Google Chrome",
      },
    ],
  };
  for (const navigator of [
    {
      userAgentData,
    },
    {
      userAgentData,
      userAgent: 42,
    },
    {
      userAgentData,
      userAgent: ladybirdUserAgent.replace("Ladybird/", "ladybird/"),
    },
    {
      userAgentData,
      // userAgent simulates a User-Agent that cannot be read.
      get userAgent(): never {
        throw new Error("unavailable");
      },
    },
  ]) {
    expect(identifyBrowser({}, navigator).name).toBe("Google Chrome");
  }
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
  for (const name of [
    "Chromium-based browser",
    "Brave",
    "Ladybird",
  ]) {
    expect(
      validateRequest({
        action: ACTION_AUTHORIZE,
        params: {
          browser_name: name,
        },
      }),
    ).toBe(true);
  }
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
      browser_name: "brave",
    },
    {
      browser_name: "ladybird",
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
