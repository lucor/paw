// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { afterEach, expect, jest, test } from "bun:test";
import { Autofill } from "./autofill.ts";
import {
  NativeMessagingClient,
  REQUEST_TIMEOUT_MS,
} from "./native-messaging.ts";
import { AuthorizationSession } from "./session.ts";
import { EventPort, FakePort } from "./test-helpers/fake-port.js";

const origin = "https://login.example:8443";
const url = `${origin}/login?private`;
const popup = {
  id: "paw",
  url: "chrome-extension://paw/popup.html",
};
const start = {
  type: "login.fill",
  tabId: 1,
  windowId: 2,
  url,
  item_id: "i",
  vault_id: "v",
};
const credentials = {
  password: "synthetic",
};
const empty = {
  result: {
    vaults: [],
    logins: [],
    has_locked_vaults: false,
    truncated: false,
    theme: "system",
  },
};

afterEach(() => jest.useRealTimers());

/** setup creates an authorized session and lets tests control browser and Paw replies. */
async function setup() {
  const tab = {
    id: 1,
    windowId: 2,
    url,
    status: "complete",
    active: true,
  };
  const win = {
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
  const injection = Promise.withResolvers();
  const finished = Promise.withResolvers();
  const posted = Promise.withResolvers();
  const searched = Promise.withResolvers();
  const port = new FakePort();
  const next = new FakePort();
  const ports = [
    port,
    next,
  ];
  const session = new AuthorizationSession(
    () => new NativeMessagingClient(ports.shift()),
  );
  const auth = session.authorize();
  port.receive({
    result: {
      authorized: true,
    },
  });
  await auth;
  port.postMessage = (request) => {
    port.sent.push(request);
    if (request.action === "login.get") posted.resolve(request);
    if (request.action === "login.search") searched.resolve();
  };
  const tabs = {
    get: async () => tab,
    onActivated: new EventPort(),
    onUpdated: new EventPort(),
    onRemoved: new EventPort(),
    onDetached: new EventPort(),
  };
  const windows = {
    get: async () => win,
    getLastFocused: async () => win,
    onFocusChanged: new EventPort(),
  };
  const executeScript = jest.fn((options) => {
    injection.resolve(options);
    return finished.promise;
  });
  const handler = new Autofill(
    {
      runtime: {
        id: popup.id,
        getURL: () => popup.url,
        sendMessage: async () => win.popupWindow,
      },
      tabs,
      windows,
      scripting: {
        executeScript,
      },
    },
    session,
  );
  /** send passes a message to the production handler and waits for its reply if it handles it. */
  function send(message, from = popup) {
    return new Promise((resolve) => {
      if (!handler.onMessage(message, from, resolve)) resolve(undefined);
    });
  }
  /** begin starts a fill and waits for injection so tests can act while it is in progress. */
  async function begin() {
    const status = send(start);
    const options = await injection.promise;
    const message = {
      type: "fill.credentials",
      id: options.args[0],
      fields: [
        "password",
      ],
    };
    return {
      status,
      message,
      options,
      redeem: () => send(message, sender),
    };
  }
  return {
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
  ).toBe(false);
  expect(executeScript).not.toHaveBeenCalled();
  const { status, options, message, redeem } = await begin();
  expect(options.target).toEqual({
    tabId: 1,
    frameIds: [
      0,
    ],
  });
  expect(options.world).toBe("ISOLATED");
  expect(await send(start)).toBe(false);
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
      url: `${origin}/other`,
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
      documentLifecycle: "cached",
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
  finished.resolve([
    {
      frameId: 0,
      result: true,
    },
  ]);
  expect(await status).toBe(true);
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
    ).toBe(false);
  }
  tab.active = false;
  expect(await send(start)).toBe(false);
  tab.active = true;
  win.focused = false;
  expect(await send(start)).toBe(false);
  win.popupWindow = 3;
  expect(await send(start)).toBe(false);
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
  finished.resolve([
    {
      frameId: 0,
      result: true,
    },
  ]);
  expect(await status).toBe(true);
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
  expect(await status).toBe(false);
  port.receive(empty);
  await search;
  expect(await reply).toBe(false);
  expect(port.sent).toHaveLength(2);
});

for (const [name, cancel] of Object.entries({
  reload: ({ tabs }) =>
    tabs.onUpdated.emit(1, {
      status: "loading",
    }),
  navigation: ({ tabs }) =>
    tabs.onUpdated.emit(1, {
      url: `${origin}/next`,
    }),
  focus: ({ windows }) => windows.onFocusChanged.emit(-1),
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
  test(`${name} discards a late response and preserves serialization`, async () => {
    const fixture = await setup();
    const { port, session, posted } = fixture;
    const { status, redeem } = await fixture.begin();
    const reply = redeem();
    await posted.promise;
    cancel(fixture);
    expect(await status).toBe(false);
    expect(await reply).toBe(false);
    const search = session.search({});
    expect(port.sent).toHaveLength(2);
    port.receive({
      result: credentials,
    });
    await fixture.searched.promise;
    expect(port.sent.at(-1).action).toBe("login.search");
    port.receive(empty);
    expect((await search).kind).toBe("success");
  });
}

test("the browser target is checked again after Paw replies", async () => {
  const { tab, begin, posted, port, finished } = await setup();
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  tab.url = `${origin}/changed`;
  port.receive({
    result: credentials,
  });
  expect(await reply).toBe(false);
  finished.resolve([
    {
      frameId: 0,
      result: false,
    },
  ]);
  expect(await status).toBe(false);
});

test("remote disconnect during detection cancels immediately", async () => {
  const { begin, port } = await setup();
  const { status, redeem } = await begin();
  port.remoteDisconnect();
  expect(await status).toBe(false);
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
  expect(await status).toBe(false);
  expect(await redeem()).toBe(false);
  expect(next.sent).toHaveLength(1);
});

test("native invalidation cancels an outstanding fill", async () => {
  const { begin, posted, port } = await setup();
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  port.receive({
    error: {
      code: "authorization_required",
    },
  });
  expect(await status).toBe(false);
  expect(await reply).toBe(false);
});

test("disconnect between the last tab check and sending the reply withholds credentials", async () => {
  const { tab, begin, posted, port, session } = await setup();
  const { status, redeem } = await begin();
  const reply = redeem();
  await posted.promise;
  // Let verifyTarget resolve and the awaiting redemption resume before disconnecting.
  Object.defineProperty(tab, "pendingUrl", {
    get() {
      queueMicrotask(() => queueMicrotask(() => session.disconnect()));
      return undefined;
    },
  });
  port.receive({
    result: credentials,
  });
  expect((await reply) === false).toBe(true);
  expect(await status).toBe(false);
});

test("deadline includes detection", async () => {
  jest.useFakeTimers();
  const { begin, port } = await setup();
  const { status, redeem } = await begin();
  jest.advanceTimersByTime(REQUEST_TIMEOUT_MS);
  expect(await status).toBe(false);
  expect(await redeem()).toBe(false);
  expect(port.sent).toHaveLength(1);
});
