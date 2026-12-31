// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { afterEach, expect, jest, test } from "bun:test";
import type { Browser, browser } from "wxt/browser";
import { Autofill } from "./autofill.ts";
import type { FillOutcome, FillStart } from "./autofill-messages.ts";
import type {
  BrowserRequest,
  CredentialField,
  CredentialResult,
} from "./browser-protocol.ts";
import {
  NativeMessagingClient,
  REQUEST_TIMEOUT_MS,
} from "./native-messaging.ts";
import { AuthorizationSession } from "./session.ts";
import { EventPort, FakePort } from "./test-helpers/fake-port.ts";
import { tabDefaults } from "./test-helpers/tab.ts";

// Injection describes the script arguments captured by the browser mock.
type Injection = {
  files: string[];
  target: Browser.scripting.InjectionTarget;
  world: "ISOLATED" | "MAIN";
};

// ScriptResult records the listener identity returned by one frame.
type ScriptResult = {
  frameId: number;
  result?: string;
};

// TargetWindow exposes the focus information checked before filling.
type TargetWindow = Pick<Browser.windows.Window, "id" | "focused">;

// origin identifies the target site.
const origin = "https://login.example:8443";
// url includes a private query that must stay in the extension.
const url = `${origin}/login?private`;
// popup identifies the trusted sender.
const popup = {
  id: "paw",
  url: "chrome-extension://paw/popup.html",
};
// start asks the extension to fill the selected login.
const start = {
  type: "login.fill",
  tabId: 1,
  windowId: 2,
  url,
  item_id: "i",
  vault_id: "v",
};
// credentials contains the synthetic password returned by Paw.
const credentials = {
  password: "synthetic",
};
// empty represents a search with no matching logins.
const empty = {
  result: {
    vaults: [],
    logins: [],
    truncated: false,
    theme: "system",
  },
};

afterEach(() => jest.useRealTimers());

// setup shares the simulated session and document across shortcut and popup fills.
async function setup(field?: CredentialField) {
  const command = {
    ...start,
    ...(field !== undefined
      ? {
          field,
        }
      : {}),
  };
  const tab = {
    ...tabDefaults,
    id: 1,
    windowId: 2,
    url,
    status: "complete" as const,
    active: true,
  };
  const win: {
    id: number;
    focused: boolean;
    popupWindow?: number;
  } = {
    id: 2,
    focused: true,
  };
  const sender = {
    id: "paw",
    tab,
    frameId: 0,
    url,
    origin,
  };
  const injection = Promise.withResolvers<Injection>();
  const finished = Promise.withResolvers<unknown>();
  const delivery = Promise.withResolvers<FillStart>();
  const instanceId = crypto.randomUUID();
  const posted = Promise.withResolvers<BrowserRequest>();
  const searched = Promise.withResolvers<void>();
  const port = new FakePort();
  const next = new FakePort();
  const ports = [
    port,
    next,
  ];
  const session = new AuthorizationSession(() => {
    const available = ports.shift();
    if (!available) throw new Error("test port unavailable");
    return new NativeMessagingClient(available.asPort());
  });
  const auth = session.authorize();
  port.receive({
    result: {
      authorized: true,
    },
  });
  await auth;
  // postMessage records requests and signals when each operation starts.
  port.postMessage = (request) => {
    port.sent.push(request);
    if (request.action === "login.get") posted.resolve(request);
    if (request.action === "login.search") searched.resolve();
  };
  // check reports whether the original plan still exists.
  const check = jest.fn(() => true);
  // openPopup records attempts to ask for account selection.
  const openPopup = jest.fn(async (_options: { windowId: number }) => {});
  const tabs = {
    // sendMessage checks the original operation and simulates its document responses.
    sendMessage: jest.fn(
      (
        tabId: number,
        message:
          | FillStart
          | {
              type: "fill.check";
              id: string;
            },
        options: {
          frameId: number;
        },
      ) => {
        expect(tabId).toBe(tab.id);
        expect(options).toEqual({
          frameId: 0,
        });
        if (message.type === "fill.check")
          return delivery.promise.then(
            (start) => start.id === message.id && check(),
          );
        expect(message).toEqual({
          type: "fill.start",
          instanceId,
          id: expect.any(String),
          url,
          origin,
          expires: expect.any(Number),
          ...(field !== undefined
            ? {
                field,
              }
            : {}),
        });
        expect(message.id).not.toBe(instanceId);
        delivery.resolve(message);
        return finished.promise;
      },
    ),
    // get returns the current target tab.
    get: async () => tab,
    onActivated: new EventPort<
      [
        Browser.tabs.OnActivatedInfo,
      ]
    >(),
    onUpdated: new EventPort<
      [
        number,
        Browser.tabs.OnUpdatedInfo,
        Browser.tabs.Tab,
      ]
    >(),
    onRemoved: new EventPort<
      [
        number,
        Browser.tabs.OnRemovedInfo,
      ]
    >(),
    onDetached: new EventPort<
      [
        number,
        Browser.tabs.OnDetachedInfo,
      ]
    >(),
  };
  const windows = {
    // get returns the target window.
    get: async () => win,
    // getLastFocused identifies the last focused window.
    getLastFocused: async () => win,
    onFocusChanged: new EventPort<
      [
        number,
      ]
    >(),
  };
  // executeScript returns the new instance independently of completion.
  const executeScript = jest.fn(
    (options: Injection): Promise<ScriptResult[]> => {
      injection.resolve(options);
      return Promise.resolve([
        {
          frameId: 0,
          result: instanceId,
        },
      ]);
    },
  );
  /**
   * FillBrowser covers the methods used by both entry points. Browser events only
   * need listener registration and removal in this test.
   */
  type FillBrowser = {
    action: {
      openPopup: (options: { windowId: number }) => Promise<void>;
    };
    runtime: Pick<typeof browser.runtime, "id" | "getURL"> & {
      sendMessage: (message: string) => Promise<number | undefined>;
    };
    tabs: {
      sendMessage: (
        id: number,
        message: FillStart,
        options: {
          frameId: number;
        },
      ) => Promise<unknown>;
      get: (id: number) => Promise<Browser.tabs.Tab>;
    } & {
      [K in "onActivated" | "onUpdated" | "onRemoved" | "onDetached"]: Pick<
        (typeof browser.tabs)[K],
        "addListener" | "removeListener"
      >;
    };
    windows: {
      get: (id: number) => Promise<TargetWindow>;
      getLastFocused: () => Promise<TargetWindow>;
      onFocusChanged: Pick<
        typeof browser.windows.onFocusChanged,
        "addListener" | "removeListener"
      >;
    };
    scripting: {
      executeScript: (options: Injection) => Promise<ScriptResult[]>;
    };
  };
  // api supplies the extension methods used by the fill operation.
  const api: FillBrowser = {
    action: {
      openPopup,
    },
    runtime: {
      id: popup.id,
      // getURL identifies the trusted popup.
      getURL: () => popup.url,
      // sendMessage reports which window owns the popup.
      sendMessage: async () => win.popupWindow,
    },
    tabs,
    windows,
    scripting: {
      executeScript,
    },
  };

  const handler = new Autofill(api as typeof browser, session);
  // send waits for a reply when the handler accepts a message.
  function send(message: unknown, from: Browser.runtime.MessageSender = popup) {
    return new Promise<false | FillOutcome | CredentialResult | undefined>(
      (resolve) => {
        if (!handler.onMessage(message, from, resolve)) resolve(undefined);
      },
    );
  }
  // begin starts either entry point and waits for the injected listener to request a detected field.
  async function begin(shortcut = false, requestedField = field ?? "password") {
    if (shortcut) handler.onCommand("fill-login", tab);
    // status tracks document completion for shortcuts and the popup response otherwise.
    const status = shortcut ? finished.promise : send(command);
    const options = await injection.promise;
    const message = {
      type: "fill.credentials",
      id: (await delivery.promise).id,
      fields: [
        requestedField,
      ],
    };
    return {
      status,
      message,
      options,
      // redeem requests credentials from the target document.
      redeem: () => send(message, sender),
    };
  }
  return {
    handler,
    check,
    openPopup,
    tab,
    win,
    sender,
    port,
    next,
    session,
    tabs,
    windows,
    executeScript,
    send,
    begin,
    finished,
    posted,
    searched,
  };
}

// match represents one exact HTTPS login in the search response.
const match = {
  vault_id: "v",
  item_id: "i",
  title: "Test",
  urls: [
    url,
  ],
  matches_origin: true,
  has_totp: true,
};

// result supplies the vault referenced by the matching login.
const result = {
  ...empty.result,
  vaults: [
    {
      id: "v",
      name: "Test",
      icon: "vault",
      color: "none",
      locked: false,
    },
  ],
  logins: [
    match,
  ],
};

// locked is visible in the catalog but contributes no candidates.
const locked = {
  id: "locked",
  name: "Locked",
  icon: "vault",
  color: "none",
  locked: true,
};

for (const [name, response] of [
  [
    "complete",
    result,
  ],
  [
    "truncated after an unrelated login",
    {
      ...result,
      truncated: true,
      logins: [
        match,
        {
          ...match,
          item_id: "other",
          matches_origin: false,
          urls: [],
        },
      ],
    },
  ],
  [
    "another vault locked",
    {
      ...result,
      vaults: [
        ...result.vaults,
        locked,
      ],
    },
  ],
] as const) {
  test(`shortcut fills only the requested field for one available match: ${name}`, async () => {
    const fixture = await setup();
    const { redeem } = await fixture.begin(true);
    const reply = redeem();
    await fixture.searched.promise;
    fixture.port.receive({
      result: response,
    });
    expect(await fixture.posted.promise).toEqual({
      action: "login.get",
      params: {
        mode: "fill",
        url: origin,
        vault_id: match.vault_id,
        item_id: match.item_id,
        fields: [
          "password",
        ],
      },
    });
    fixture.port.receive({
      result: credentials,
    });
    expect(await reply).toEqual(credentials);
    expect(fixture.openPopup).not.toHaveBeenCalled();
    fixture.finished.resolve("filled");
  });
}

test("shortcut searches only the origin and rejects overlapping operations", async () => {
  const fixture = await setup();
  const {
    handler,
    tab,
    send,
    port,
    searched,
    posted,
    finished,
    executeScript,
  } = fixture;
  const { redeem } = await fixture.begin(true);
  const reply = redeem();
  await searched.promise;
  expect(port.sent[1]).toEqual({
    action: "login.search",
    params: {
      url: origin,
    },
  });
  handler.onCommand("fill-login", tab);
  expect(await send(start)).toBe("request_in_progress");
  expect(await redeem()).toBe(false);
  port.receive({
    result: {
      ...result,
      logins: [
        {
          ...match,
          item_id: "other",
          matches_origin: false,
        },
        match,
      ],
    },
  });
  expect(await posted.promise).toEqual({
    action: "login.get",
    params: {
      mode: "fill",
      url: origin,
      vault_id: "v",
      item_id: "i",
      fields: [
        "password",
      ],
    },
  });
  port.receive({
    result: credentials,
  });
  expect(await reply).toEqual(credentials);
  finished.resolve("filled");
  expect(executeScript).toHaveBeenCalledTimes(1);
});

test.each([
  "login.search",
  "login.get",
] as const)(
  "late %s cannot authorize or deliver credentials while failure feedback opens",
  async (pending) => {
    const fixture = await setup();
    const opening = Promise.withResolvers<void>();
    const opened = Promise.withResolvers<void>();
    // holdPopup keeps the failure handoff active until the native reply is processed.
    async function holdPopup() {
      opening.resolve();
      await opened.promise;
    }
    fixture.openPopup.mockImplementationOnce(holdPopup);
    const { redeem } = await fixture.begin(true);
    const reply = redeem();
    await fixture.searched.promise;
    if (pending === "login.get") {
      fixture.port.receive({
        result,
      });
      await fixture.posted.promise;
    }
    fixture.finished.reject(new Error("document channel closed"));
    await opening.promise;
    try {
      fixture.port.receive({
        result: pending === "login.get" ? credentials : result,
      });
      expect(await reply).toBe(false);
      expect(fixture.openPopup).toHaveBeenCalledTimes(1);
      expect(fixture.openPopup).toHaveBeenCalledWith({
        windowId: start.windowId,
      });
      expect(await fixture.send(feedback)).toBe("failed");
      expect(await fixture.send(feedback)).toBe(false);
      expect(fixture.port.sent).toHaveLength(pending === "login.get" ? 3 : 2);
    } finally {
      opened.resolve();
    }
  },
);

for (const [name, response, opens] of [
  [
    "empty",
    empty.result,
    true,
  ],
  [
    "empty truncated",
    {
      ...empty.result,
      truncated: true,
    },
    true,
  ],
  [
    "other origin",
    {
      ...result,
      logins: [
        {
          ...match,
          matches_origin: false,
        },
      ],
    },
    true,
  ],
  [
    "different port",
    {
      ...result,
      logins: [
        {
          ...match,
          urls: [
            "https://login.example",
          ],
        },
      ],
    },
    false,
  ],
  [
    "missing TOTP",
    {
      ...result,
      logins: [
        {
          ...match,
          has_totp: false,
        },
      ],
    },
    false,
  ],
  [
    "multiple",
    {
      ...result,
      logins: [
        match,
        {
          ...match,
          item_id: "second",
        },
      ],
    },
    true,
  ],
  [
    "locked without matches",
    {
      ...empty.result,
      vaults: [
        locked,
      ],
    },
    true,
  ],
  [
    "locked with multiple matches",
    {
      ...result,
      vaults: [
        ...result.vaults,
        locked,
      ],
      logins: [
        match,
        {
          ...match,
          item_id: "second",
        },
      ],
    },
    true,
  ],
  [
    "truncated",
    {
      ...result,
      truncated: true,
    },
    true,
  ],
  [
    "stale target",
    {
      ...result,
      truncated: true,
    },
    false,
  ],
  [
    "popup failure",
    {
      ...result,
      truncated: true,
    },
    true,
  ],
] as const) {
  test(`shortcut stops without retrieval for ${name}`, async () => {
    const fixture = await setup();
    const { openPopup, port, searched, finished, check, tab } = fixture;
    if (name === "popup failure")
      openPopup.mockRejectedValueOnce(new Error("blocked"));
    if (name === "stale target") check.mockReturnValue(false);
    const { redeem } = await fixture.begin(true, "totp");
    const reply = redeem();
    await searched.promise;
    port.receive({
      result: response,
    });
    expect(await reply).toBe(false);
    expect(openPopup).toHaveBeenCalledTimes(Number(opens));
    if (opens) {
      expect(openPopup).toHaveBeenCalledWith({
        windowId: tab.windowId,
      });
    }
    expect(port.sent).toHaveLength(2);
    finished.resolve("denied");
    await Bun.sleep(0);
    expect(openPopup).toHaveBeenCalledTimes(
      Number(opens || name === "missing TOTP" || name === "different port"),
    );
    expect(await fixture.send(feedback)).toBe(
      name === "missing TOTP"
        ? "credential_unavailable"
        : name === "different port"
          ? "failed"
          : false,
    );
  });
}

test("navigation blocks popup and shortcut fills without resuming either", async () => {
  const { handler, tab, session, send, port, executeScript } = await setup();
  const pending = session.openVault({
    vault_id: "work",
  });
  handler.onCommand("fill-login", tab);
  expect(await send(start)).toBe("request_in_progress");
  port.receive({
    result: {
      opened: true,
    },
  });
  expect((await pending).kind).toBe("success");
  expect(executeScript).not.toHaveBeenCalled();
  expect(port.sent).toHaveLength(2);
});

test("navigation cannot interrupt a fill awaiting the document", async () => {
  const { begin, session, port, finished } = await setup();
  const { status } = await begin();
  expect(
    await session.openVault({
      vault_id: "work",
    }),
  ).toEqual({
    kind: "failure",
    code: "request_in_progress",
  });
  expect(
    await session.viewLogin({
      vault_id: "work",
      item_id: "item",
    }),
  ).toEqual({
    kind: "failure",
    code: "request_in_progress",
  });
  finished.resolve("denied");
  expect(await status).toBe("cancelled");
  expect(port.sent).toHaveLength(1);
});

// feedback requests the one-time failure for the original popup target.
const feedback = {
  type: "fill.feedback",
  tabId: start.tabId,
  windowId: start.windowId,
  url,
};

test("only the trusted popup can consume the shortcut failure once", async () => {
  const fixture = await setup();
  const { send, sender, finished, openPopup, port, executeScript } = fixture;
  await fixture.begin(true);
  finished.resolve("unrecognized");
  await Bun.sleep(0);
  expect(openPopup).toHaveBeenCalledTimes(1);
  expect(openPopup).toHaveBeenCalledWith({
    windowId: start.windowId,
  });
  expect(await send(feedback, sender)).toBeUndefined();
  expect(
    await send(feedback, {
      ...popup,
      id: "other",
    }),
  ).toBeUndefined();
  expect(await send(feedback)).toBe("unrecognized");
  expect(await send(feedback)).toBe(false);
  expect(port.sent).toHaveLength(1);
  expect(executeScript).toHaveBeenCalledTimes(1);
});

for (const reason of [
  "window",
  "tab",
  "url",
  "expired",
  "blocked",
  "disconnected",
  "replaced",
] as const) {
  test(`shortcut feedback is discarded when ${reason}`, async () => {
    const fixture = await setup();
    if (reason === "blocked")
      fixture.openPopup.mockRejectedValueOnce(Error("blocked"));
    await fixture.begin(true);
    fixture.finished.resolve("unsafe");
    await Bun.sleep(0);
    expect(fixture.openPopup).toHaveBeenCalledTimes(1);
    if (reason === "expired") {
      jest.useFakeTimers();
      jest.advanceTimersByTime(4000);
    }
    if (reason === "disconnected") fixture.session.disconnect();
    if (reason === "replaced") await fixture.send(start);
    expect(
      await fixture.send({
        ...feedback,
        tabId: reason === "tab" ? 9 : feedback.tabId,
        windowId: reason === "window" ? 9 : feedback.windowId,
        url: reason === "url" ? origin : url,
      }),
    ).toBe(false);
    expect(await fixture.send(feedback)).toBe(false);
  });
}

for (const code of [
  "credential_unavailable",
  "application_busy",
  "authorization_required",
] as const) {
  test(`shortcut handles ${code} after credential retrieval without retrying`, async () => {
    const fixture = await setup();
    const { redeem } = await fixture.begin(true);
    const reply = redeem();
    await fixture.searched.promise;
    fixture.port.receive({
      result,
    });
    await fixture.posted.promise;
    fixture.port.receive({
      error: {
        code,
      },
    });
    expect(await reply).toBe(false);
    fixture.check.mockReturnValue(false);
    fixture.finished.resolve("denied");
    await Bun.sleep(0);
    expect(fixture.openPopup).toHaveBeenCalledTimes(1);
    expect(await fixture.send(feedback)).toBe(
      code === "authorization_required" ? false : code,
    );
    expect(fixture.port.sent).toHaveLength(3);
  });
}

test("unknown document replies and success without redemption fail closed", async () => {
  for (const response of [
    true,
    "filled",
    "unknown",
    {
      status: "filled",
    },
  ]) {
    const fixture = await setup();
    const { status } = await fixture.begin();
    fixture.finished.resolve(response);
    expect(await status).toBe("failed");
    expect(fixture.port.sent).toHaveLength(1);
  }
});

test("expired shortcut failures cannot open a popup", async () => {
  jest.useFakeTimers();
  const fixture = await setup();
  await fixture.begin(true);
  jest.advanceTimersByTime(REQUEST_TIMEOUT_MS);
  fixture.finished.resolve("unrecognized");
  jest.useRealTimers();
  await Bun.sleep(0);
  expect(fixture.openPopup).not.toHaveBeenCalled();
  expect(await fixture.send(feedback)).toBe(false);
});

test("disconnected shortcuts are cancelled when the original window loses focus", async () => {
  const fixture = await setup();
  fixture.session.disconnect();
  fixture.handler.onCommand("fill-login", fixture.tab);
  fixture.windows.onFocusChanged.emit(-1);
  await Bun.sleep(0);
  expect(fixture.openPopup).not.toHaveBeenCalled();
  expect(fixture.executeScript).not.toHaveBeenCalled();
});

test("failed shortcut writes show a warning after the retained plan is gone", async () => {
  const fixture = await setup();
  const { redeem } = await fixture.begin(true);
  const reply = redeem();
  await fixture.searched.promise;
  fixture.port.receive({
    result,
  });
  await fixture.posted.promise;
  fixture.port.receive({
    result: credentials,
  });
  expect(await reply).toEqual(credentials);
  fixture.check.mockReturnValue(false);
  fixture.finished.resolve("write_failed");
  await Bun.sleep(0);
  expect(fixture.openPopup).toHaveBeenCalledTimes(1);
  expect(await fixture.send(feedback)).toBe("write_failed");
  expect(fixture.port.sent).toHaveLength(3);
});

test("disconnected shortcuts only open the original window without starting authorization", async () => {
  const { handler, tab, session, executeScript, openPopup, next } =
    await setup();
  handler.onCommand("fill-login");
  handler.onCommand("fill-login", {
    ...tab,
    url: "http://login.example",
  });
  session.disconnect();
  handler.onCommand("fill-login", tab);
  await Bun.sleep(0);
  expect(openPopup).toHaveBeenCalledTimes(1);
  expect(openPopup).toHaveBeenCalledWith({
    windowId: tab.windowId,
  });
  expect(next.sent).toHaveLength(0);
  expect(executeScript).not.toHaveBeenCalled();
});

test("ignores commands other than fill-login", async () => {
  const { handler, tab, executeScript, port } = await setup();
  for (const command of [
    "_execute_action",
    "fill-username",
    "fill-password",
    "fill-totp",
  ]) {
    handler.onCommand(command, tab);
  }
  await Promise.resolve();
  expect(executeScript).not.toHaveBeenCalled();
  expect(port.sent).toHaveLength(1);
});

test("manual fill redeems exactly the authorized field through one injection", async () => {
  const { begin, send, sender, executeScript, port, posted, finished } =
    await setup("totp");
  const { status, message, redeem } = await begin();
  for (const fields of [
    [],
    [
      "password",
    ],
    [
      "totp",
      "username",
    ],
    [
      "totp",
      "totp",
    ],
    [
      "seed",
    ],
  ]) {
    expect(
      await send(
        {
          ...message,
          fields,
        },
        sender,
      ),
    ).toBe(false);
  }
  expect(
    await send(message, {
      ...sender,
      origin: "https://other.example",
    }),
  ).toBe(false);
  expect(port.sent).toHaveLength(1);
  const response = redeem();
  expect(await posted.promise).toEqual({
    action: "login.get",
    params: {
      mode: "fill",
      fields: [
        "totp",
      ],
      vault_id: "v",
      item_id: "i",
      url: origin,
    },
  });
  const result = {
    totp: "123456",
  };
  port.receive({
    result,
  });
  expect(await response).toEqual(result);
  finished.resolve("filled");
  expect(await status).toBe("filled");
  expect(executeScript).toHaveBeenCalledTimes(1);
});

test("manual fill fails when Paw rejects the selected login for the target origin", async () => {
  const { begin, posted, port, finished } = await setup("password");
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  port.receive({
    error: {
      code: "origin_mismatch",
    },
  });
  expect(await reply).toBe(false);
  finished.resolve("denied");
  expect(await status).toBe("failed");
});

test("only the popup starts a single isolated fill, redeemed once for the canonical origin", async () => {
  const {
    send,
    begin,
    sender,
    executeScript,
    posted,
    port,
    finished,
    tabs,
    windows,
  } = await setup();
  expect(await send(start, sender)).toBeUndefined();
  expect(
    await send({
      ...start,
      extra: true,
    }),
  ).toBeUndefined();
  expect(
    await send({
      ...start,
      url: "http://login.example/",
    }),
  ).toBe("cancelled");
  expect(executeScript).not.toHaveBeenCalled();
  const { status, options, message, redeem } = await begin();
  expect(options.target).toEqual({
    tabId: 1,
    frameIds: [
      0,
    ],
  });
  expect(options.files).toEqual([
    "/autofill.js",
  ]);
  expect(options).not.toHaveProperty("func");
  expect(options.world).toBe("ISOLATED");
  expect(await send(start)).toBe("request_in_progress");
  for (const invalid of [
    {
      id: "other",
    },
    {
      frameId: 1,
    },
    {
      tab: {
        ...sender.tab,
        id: 9,
      },
    },
    {
      tab: {
        ...sender.tab,
        windowId: 9,
      },
    },
    {
      tab: {
        ...sender.tab,
        active: false,
      },
    },
    {
      tab: {
        ...sender.tab,
        url: `${sender.url}#other`,
      },
    },
    {
      origin: undefined,
    },
    {
      origin: "null",
    },
    {
      origin: "https://example",
    },
    {
      origin: "https://sub.login.example:8443",
    },
    {
      documentLifecycle: "cached" as const,
    },
  ]) {
    expect(
      await send(message, {
        ...sender,
        ...invalid,
      }),
    ).toBeFalsy();
  }
  for (const invalid of [
    {
      id: "wrong",
    },
    {
      extra: true,
    },
    {
      fields: [],
    },
    {
      fields: [
        "seed",
      ],
    },
    {
      fields: [
        "totp",
        "totp",
      ],
    },
  ]) {
    expect(
      await send(
        {
          ...message,
          ...invalid,
        },
        sender,
      ),
    ).toBeFalsy();
  }
  expect(port.sent).toHaveLength(1);
  const response = redeem();
  expect(await redeem()).toBe(false);
  expect(await posted.promise).toEqual({
    action: "login.get",
    params: {
      mode: "fill",
      fields: [
        "password",
      ],
      vault_id: "v",
      item_id: "i",
      url: origin,
    },
  });
  port.receive({
    result: credentials,
  });
  expect(await response).toEqual(credentials);
  finished.resolve("filled");
  expect(await status).toBe("filled");
  expect(await redeem()).toBe(false);
  expect(executeScript).toHaveBeenCalledTimes(1);
  for (const event of [
    tabs.onActivated,
    tabs.onRemoved,
    tabs.onUpdated,
    tabs.onDetached,
    windows.onFocusChanged,
  ]) {
    expect(event.listeners.size).toBe(0);
  }
});

test("rejects a stale popup target before injecting", async () => {
  const { send, tab, win, executeScript } = await setup();
  for (const invalid of [
    {
      tabId: 3,
    },
    {
      windowId: 4,
    },
    {
      url: `${origin}/other`,
    },
  ]) {
    expect(
      await send({
        ...start,
        ...invalid,
      }),
    ).toBe("cancelled");
  }
  tab.active = false;
  expect(await send(start)).toBe("cancelled");
  tab.active = true;
  win.focused = false;
  expect(await send(start)).toBe("cancelled");
  win.popupWindow = 3;
  expect(await send(start)).toBe("cancelled");
  expect(executeScript).not.toHaveBeenCalled();
});

test("toolbar popup focus is tied to the target, and closing it does not cancel a fill", async () => {
  const { win, begin, posted, port, finished } = await setup();
  win.focused = false;
  win.popupWindow = win.id;
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  win.popupWindow = undefined;
  win.focused = true;
  port.receive({
    result: credentials,
  });
  expect(await reply).toEqual(credentials);
  finished.resolve("filled");
  expect(await status).toBe("filled");
});

test("a cancelled queued fill never reaches Paw", async () => {
  const { session, port, begin, tabs } = await setup();
  const search = session.search({});
  const { status, redeem } = await begin();
  const reply = redeem();
  tabs.onActivated.emit({
    windowId: 2,
    tabId: 3,
  });
  tabs.onActivated.emit({
    windowId: 2,
    tabId: 1,
  });
  expect(await status).toBe("cancelled");
  port.receive(empty);
  await search;
  expect(await reply).toBe(false);
  expect(port.sent).toHaveLength(2);
});

for (const [name, cancel] of Object.entries<
  (fixture: Awaited<ReturnType<typeof setup>>) => void
>({
  // reload starts loading the target tab again.
  reload: ({ tabs, tab }) =>
    tabs.onUpdated.emit(
      1,
      {
        status: "loading",
      },
      tab,
    ),
  // navigation changes the target URL.
  navigation: ({ tabs, tab }) =>
    tabs.onUpdated.emit(
      1,
      {
        url: `${origin}/next`,
      },
      tab,
    ),
  // focus simulates a loss of window focus.
  focus: ({ windows }) => windows.onFocusChanged.emit(-1),
  // switch activates another tab and then returns to the target.
  switch: ({ tabs }) => {
    tabs.onActivated.emit({
      tabId: 3,
      windowId: 2,
    });
    tabs.onActivated.emit({
      tabId: 1,
      windowId: 2,
    });
  },
})) {
  test(`${name} prevents presentation of a late shortcut failure`, async () => {
    const fixture = await setup();
    await fixture.begin(true);
    fixture.finished.resolve("unsafe");
    cancel(fixture);
    await Bun.sleep(0);
    expect(fixture.openPopup).not.toHaveBeenCalled();
    expect(await fixture.send(feedback)).toBe(false);
  });
  test(`${name} cancels shortcut search before selection`, async () => {
    const fixture = await setup();
    const { redeem } = await fixture.begin(true);
    const reply = redeem();
    await fixture.searched.promise;
    cancel(fixture);
    fixture.port.receive({
      result,
    });
    expect(await reply).toBe(false);
    expect(fixture.port.sent).toHaveLength(2);
    fixture.finished.resolve("denied");
  });
  test(`${name} discards a late response and preserves serialization`, async () => {
    const fixture = await setup();
    const { port, session, posted } = fixture;
    const { status, redeem } = await fixture.begin();
    const reply = redeem();
    await posted.promise;
    cancel(fixture);
    expect(await status).toBe("cancelled");
    expect(await reply).toBe(false);
    const search = session.search({});
    expect(port.sent).toHaveLength(2);
    port.receive({
      result: credentials,
    });
    await fixture.searched.promise;
    expect(port.sent.at(-1)?.action).toBe("login.search");
    port.receive(empty);
    expect((await search).kind).toBe("success");
  });
}

test.each([
  undefined,
  "password",
] as const)(
  "the browser target is checked again after Paw replies (%s)",
  async (field) => {
    const { tab, begin, posted, port, finished } = await setup(field);
    const { status, redeem } = await begin();
    const reply = redeem();
    await posted.promise;
    tab.url = `${origin}/changed`;
    port.receive({
      result: credentials,
    });
    expect(await reply).toBe(false);
    finished.resolve("denied");
    expect(await status).toBe("cancelled");
  },
);

test("remote disconnect during shortcut search prevents retrieval", async () => {
  const fixture = await setup();
  const { redeem } = await fixture.begin(true);
  const reply = redeem();
  await fixture.searched.promise;
  fixture.port.remoteDisconnect();
  expect(await reply).toBe(false);
  expect(fixture.port.sent).toHaveLength(2);
  fixture.finished.resolve("denied");
});

test("remote disconnect during detection cancels immediately", async () => {
  const { begin, port } = await setup();
  const { status, redeem } = await begin();
  port.remoteDisconnect();
  expect(await status).toBe("disconnected");
  expect(await redeem()).toBe(false);
});

test("a replacement session cannot redeem an old operation", async () => {
  const { begin, session, next } = await setup();
  const { status, redeem } = await begin();
  session.disconnect();
  const auth = session.authorize();
  next.receive({
    result: {
      authorized: true,
    },
  });
  await auth;
  expect(await status).toBe("disconnected");
  expect(await redeem()).toBe(false);
  expect(next.sent).toHaveLength(1);
});

test.each([
  undefined,
  "password",
] as const)(
  "native invalidation cancels an outstanding fill (%s)",
  async (field) => {
    const { begin, posted, port } = await setup(field);
    const { status, redeem } = await begin();
    const reply = redeem();
    await posted.promise;
    port.receive({
      error: {
        code: "authorization_required",
      },
    });
    expect(await status).toBe("disconnected");
    expect(await reply).toBe(false);
  },
);

test("disconnect between the last tab check and sending the reply withholds credentials", async () => {
  const { tab, begin, posted, port, session } = await setup();
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  Object.defineProperty(tab, "pendingUrl", {
    // get delays disconnection until redemption resumes after verification.
    get() {
      queueMicrotask(() => queueMicrotask(() => session.disconnect()));
      return undefined;
    },
  });
  port.receive({
    result: credentials,
  });
  expect((await reply) === false).toBe(true);
  expect(await status).toBe("disconnected");
});

test.each([
  undefined,
  "password",
] as const)("the deadline includes target selection (%s)", async (field) => {
  jest.useFakeTimers();
  const { begin, port } = await setup(field);
  const { status, redeem } = await begin();
  jest.advanceTimersByTime(REQUEST_TIMEOUT_MS);
  expect(await status).toBe("cancelled");
  expect(await redeem()).toBe(false);
  expect(port.sent).toHaveLength(1);
});

test("invalid injection results cannot receive an operation", async () => {
  const { send, tabs, executeScript } = await setup();
  executeScript.mockResolvedValueOnce([
    {
      frameId: 0,
      result: "invalid",
    },
  ]);
  expect(await send(start)).toBe("failed");
  expect(tabs.sendMessage).not.toHaveBeenCalled();
});

test("loss of the session or navigation during injection blocks start", async () => {
  for (const disconnect of [
    true,
    false,
  ]) {
    const { send, tabs, session, tab, executeScript } = await setup();
    // inject changes the target or session before the background can dispatch.
    async function inject() {
      if (disconnect) session.disconnect();
      else tab.url = origin;
      return [
        {
          frameId: 0,
          result: crypto.randomUUID(),
        },
      ];
    }
    executeScript.mockImplementationOnce(inject);
    expect(await send(start)).toBe(disconnect ? "disconnected" : "cancelled");
    expect(tabs.sendMessage).not.toHaveBeenCalled();
    expect(executeScript).toHaveBeenCalledTimes(1);
  }
});
