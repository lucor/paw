// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { afterEach, describe, expect, jest, test } from "bun:test";
import type {
  CopyRequest,
  SearchRequest,
  SearchResult,
} from "./browser-protocol.ts";
import { NativeMessagingClient } from "./native-messaging.ts";
import { finishCopy } from "./popup-copy.ts";
import { AuthorizationSession } from "./session.ts";
import {
  createSessionMessageHandler,
  isSessionMessage,
} from "./session-messages.ts";
import { FakePort } from "./test-helpers/fake-port.ts";

// authorizedResponse confirms access to Paw.
const authorizedResponse = {
  result: {
    authorized: true,
  },
};

// sessionWithPorts supplies one fake port per connection attempt.
function sessionWithPorts(
  ports: FakePort[] = [],
  notify?: () => Promise<unknown>,
) {
  let created = 0;
  const session = new AuthorizationSession(
    () => {
      const port = ports[created];
      created += 1;
      if (!port) {
        throw new Error("test port unavailable");
      }
      return new NativeMessagingClient(port.asPort());
    },
    undefined,
    notify,
  );
  return {
    session,
    // created reports how many connections the session attempted.
    created: () => created,
  };
}

afterEach(() => {
  jest.useRealTimers();
});

test("only authorized connections notify on closure even without a popup", async () => {
  const rejected = new FakePort();
  const old = new FakePort();
  const current = new FakePort();
  const notify = jest.fn(async () => {
    throw new Error("no receiver");
  });
  const { session } = sessionWithPorts(
    [
      rejected,
      old,
      current,
    ],
    notify,
  );
  const denied = session.authorize();
  rejected.receive({
    error: {
      code: "authorization_denied",
    },
  });
  expect(await denied).toMatchObject({
    failure: {
      code: "authorization_denied",
    },
  });
  expect(notify).not.toHaveBeenCalled();
  const first = session.authorize();
  old.receive(authorizedResponse);
  await first;
  const search = session.search({});
  old.remoteDisconnect();
  expect(await search).toMatchObject({
    kind: "unavailable",
    state: {
      failure: {
        code: "disconnected",
      },
    },
  });
  expect(notify).toHaveBeenCalledTimes(1);
  const second = session.authorize();
  current.receive(authorizedResponse);
  await second;
  old.remoteDisconnect();
  expect(session.getState().status).toBe("authorized");
  expect(notify).toHaveBeenCalledTimes(1);
  session.disconnect();
  expect(notify).toHaveBeenCalledTimes(2);
});

// checkNavigation exercises navigation actions against the same connection lifecycle.
describe.each([
  "vault.open",
  "login.view",
  "login.add_website",
  "login.new",
] as const)("%s navigation", function checkNavigation(action) {
  // target contains only the catalog ID.
  const target = {
    vault_id: "work",
  };
  // login identifies a saved entry without a page target.
  const login = {
    ...target,
    item_id: "item",
  };
  // website proposes a change to the same saved login.
  const website = {
    ...login,
    url: "https://example.org",
  };
  // navigate sends the action under test.
  function navigate(session: AuthorizationSession) {
    if (action === "login.new") return session.newLogin(target);
    return action === "vault.open"
      ? session.openVault(target)
      : action === "login.add_website"
        ? session.addLoginWebsite(website)
        : session.viewLogin(login);
  }
  // busy represents a local rejection before dispatch.
  const busy = {
    kind: "failure",
    code: "request_in_progress",
  } as const;

  test("only the authorized popup can navigate over the existing port", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const sender = {
      id: "paw",
      url: "chrome-extension://paw/popup.html",
    };
    const handler = createSessionMessageHandler(session, sender.id, sender.url);
    const command = {
      type: action,
      params:
        action === "vault.open" || action === "login.new"
          ? target
          : action === "login.add_website"
            ? website
            : login,
    };
    expect((await navigate(session)).kind).toBe("unavailable");
    expect(created()).toBe(0);
    const auth = session.authorize();
    expect((await navigate(session)).kind).toBe("unavailable");
    port.receive(authorizedResponse);
    await auth;
    const reply = Promise.withResolvers();
    for (const invalid of [
      {
        ...sender,
        id: "other",
      },
      {
        ...sender,
        url: "https://example.test/",
      },
      {
        ...sender,
        url: "chrome-extension://paw/other.html",
      },
    ]) {
      expect(handler(command, invalid, reply.resolve)).toBeUndefined();
    }
    expect(
      isSessionMessage({
        ...command,
        extra: true,
      }),
    ).toBe(false);
    expect(
      isSessionMessage({
        ...command,
        params: {
          ...command.params,
          fields: [],
        },
      }),
    ).toBe(false);
    expect(port.sent).toHaveLength(1);
    expect(handler(command, sender, reply.resolve)).toBe(true);
    expect(port.sent[1]?.action).toBe(action);
    expect(port.sent[1]?.params).toEqual(command.params);
    const result = {
      opened: true,
    };
    port.receive({
      result,
    });
    expect(await reply.promise).toEqual({
      kind: "success",
      result,
    });
    expect(created()).toBe(1);
  });

  test("rejects overlaps both ways and never replays navigation", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const auth = session.authorize();
    port.receive(authorizedResponse);
    await auth;
    const copy: CopyRequest["params"] = {
      ...target,
      item_id: "item",
      mode: "copy",
      fields: [
        "username",
      ],
    };
    const search = session.search({});
    const queued = session.copy(copy);
    expect(await navigate(session)).toEqual(busy);
    port.receive({
      error: {
        code: "application_busy",
      },
    });
    await search;
    expect(await navigate(session)).toEqual(busy);
    port.receive({
      error: {
        code: "login_unavailable",
      },
    });
    await queued;
    expect(session.beginFill()).toBeDefined();
    expect(await navigate(session)).toEqual(busy);
    session.endFill();
    const opening = navigate(session);
    expect(session.beginFill()).toBeUndefined();
    expect(await session.openVault(target)).toEqual(busy);
    expect(await session.viewLogin(login)).toEqual(busy);
    expect(await session.addLoginWebsite(website)).toEqual(busy);
    expect(await session.newLogin(target)).toEqual(busy);
    expect(await session.search({})).toEqual(busy);
    expect(await session.copy(copy)).toEqual(busy);
    port.receive({
      error: {
        code: "application_busy",
      },
    });
    expect(await opening).toEqual({
      kind: "failure",
      code: "application_busy",
    });
    expect(session.getState().status).toBe("authorized");
    expect(port.sent.map((request) => request.action)).toEqual([
      "session.authorize",
      "login.search",
      "login.get",
      action,
    ]);
  });

  if (action === "login.add_website") {
    test("an already associated website preserves consent", async () => {
      const port = new FakePort();
      const { session } = sessionWithPorts([
        port,
      ]);
      const auth = session.authorize();
      port.receive(authorizedResponse);
      await auth;
      const opening = navigate(session);
      port.receive({
        error: {
          code: "website_already_associated",
        },
      });
      expect(await opening).toEqual({
        kind: "failure",
        code: "website_already_associated",
      });
      expect(session.getState().status).toBe("authorized");
    });
  }

  test("revocation and disconnect suppress stale navigation success", async () => {
    const first = new FakePort();
    const second = new FakePort();
    const { session } = sessionWithPorts([
      first,
      second,
    ]);
    const auth = session.authorize();
    first.receive(authorizedResponse);
    await auth;
    const lost = navigate(session);
    first.receive({
      error: {
        code: "authorization_required",
      },
    });
    expect((await lost).kind).toBe("unavailable");
    expect(session.getState().status).toBe("disconnected");
    const reconnect = session.authorize();
    second.receive(authorizedResponse);
    await reconnect;
    const pending = navigate(session);
    second.receive({
      result: {
        opened: true,
      },
    });
    session.disconnect();
    expect((await pending).kind).toBe("superseded");
    expect(second.sent).toHaveLength(2);
  });
});

describe("credential copy", () => {
  const params: CopyRequest["params"] = {
    vault_id: "vault-2",
    item_id: "item",
    mode: "copy",
    fields: [
      "password",
    ],
  };
  const request: CopyRequest = {
    action: "login.get",
    params,
  };
  const empty = {
    result: {
      vaults: [],
      logins: [],
      theme: "system",
      truncated: false,
    },
  };

  test("accepts only validated copy commands from the popup", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const auth = session.authorize();
    port.receive(authorizedResponse);
    await auth;
    const sender = {
      id: "id",
      url: "chrome-extension://id/popup.html",
    };
    const handler = createSessionMessageHandler(session, sender.id, sender.url);
    const command = {
      type: "login.copy",
      params,
    };
    const respond = jest.fn();
    for (const invalid of [
      {
        ...command,
        extra: true,
      },
      {
        ...command,
        params: {
          ...params,
          fields: [
            "username",
            "password",
          ],
        },
      },
      {
        ...command,
        params: {
          ...params,
          mode: "fill",
          url: "https://example.test",
        },
      },
      {
        ...command,
        params: {
          ...params,
          vault_id: "",
        },
      },
      {
        ...command,
        params: {
          ...params,
          url: "",
        },
      },
    ])
      expect(handler(invalid, sender, respond)).toBeUndefined();
    expect(
      handler(
        command,
        {
          ...sender,
          id: "other",
        },
        respond,
      ),
    ).toBeUndefined();
    expect(
      handler(
        command,
        {
          ...sender,
          url: "https://example.test",
        },
        respond,
      ),
    ).toBeUndefined();
    expect(port.sent).toHaveLength(1);
    expect(respond).not.toHaveBeenCalled();
    const reply = Promise.withResolvers();
    expect(handler(command, sender, reply.resolve)).toBe(true);
    expect(port.sent[1]).toEqual(request);
    port.receive({
      error: {
        code: "credential_unavailable",
      },
    });
    const writeText = jest.fn();
    expect(
      await finishCopy(request, await reply.promise, {
        writeText,
      }),
    ).toBe("Credential unavailable");
    expect(writeText).not.toHaveBeenCalled();
    expect(session.getState().status).toBe("authorized");
  });

  test("serializes searches and copies in either order and rejects duplicates", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const auth = session.authorize();
    port.receive(authorizedResponse);
    await auth;
    const first = session.search({});
    const copy = session.copy(params);
    const writeText = jest.fn();
    expect(
      await finishCopy(request, await session.copy(params), {
        writeText,
      }),
    ).toBe("Another action is in progress. Try again.");
    expect(writeText).not.toHaveBeenCalled();
    expect(port.sent).toHaveLength(2);
    port.receive(empty);
    expect((await first).kind).toBe("success");
    expect(port.sent[2]).toEqual(request);
    const last = session.search({
      query: "next",
    });
    expect(port.sent).toHaveLength(3);
    port.receive({
      result: {
        password: "  synthetic\n!",
      },
    });
    expect(
      await finishCopy(request, await copy, {
        writeText,
      }),
    ).toBe("copied");
    expect(writeText).toHaveBeenCalledTimes(1);
    expect(writeText).toHaveBeenCalledWith("  synthetic\n!");
    expect(port.sent[3]).toEqual({
      action: "login.search",
      params: {
        query: "next",
      },
    });
    port.receive(empty);
    expect((await last).kind).toBe("success");
  });

  test("never replays queued or already received credentials on a new session", async () => {
    for (const queued of [
      true,
      false,
    ]) {
      const port = new FakePort();
      const next = new FakePort();
      const { session, created } = sessionWithPorts([
        port,
        next,
      ]);
      expect((await session.copy(params)).kind).toBe("unavailable");
      expect(created()).toBe(0);
      const auth = session.authorize();
      port.receive(authorizedResponse);
      await auth;
      const search = queued ? session.search({}) : undefined;
      const pending = session.copy(params);
      port.receive(
        queued
          ? empty
          : {
              result: {
                password: "stale",
              },
            },
      );
      session.disconnect();
      const reconnect = session.authorize();
      next.receive(authorizedResponse);
      await reconnect;
      await search;
      const writeText = jest.fn();
      expect(
        await finishCopy(request, await pending, {
          writeText,
        }),
      ).toBe("disconnected");
      expect(writeText).not.toHaveBeenCalled();
      expect(port.sent).toHaveLength(2);
      expect(next.sent).toHaveLength(1);
    }
  });

  test("invalidates lost authorization and rejects extra response fields", async () => {
    for (const response of [
      {
        error: {
          code: "authorization_required",
        },
      },
      {
        error: {
          code: "browser_integration_unavailable",
        },
      },
      {
        result: {
          password: "synthetic",
          username: "unsolicited",
        },
      },
      undefined,
    ]) {
      const port = new FakePort();
      const { session, created } = sessionWithPorts([
        port,
      ]);
      const auth = session.authorize();
      port.receive(authorizedResponse);
      await auth;
      const pending = session.copy(params);
      if (response) port.receive(response);
      else port.remoteDisconnect();
      expect((await pending).kind).toBe("unavailable");
      expect(session.getState().status).toBe("disconnected");
      expect(created()).toBe(1);
    }
  });

  test("validates the requested field and waits for clipboard success", async () => {
    for (const field of [
      "username",
      "password",
      "totp",
    ] as const) {
      const selected: CopyRequest = {
        ...request,
        params: {
          ...params,
          fields: [
            field,
          ],
        },
      };
      const result = {
        kind: "success",
        result: {
          [field]: "  $Ω\n ",
        },
      };
      const write = Promise.withResolvers<void>();
      // writeText waits for the simulated clipboard operation.
      const writeText = jest.fn(() => write.promise);
      const status = finishCopy(selected, result, {
        writeText,
      });
      expect(writeText).toHaveBeenCalledWith("  $Ω\n ");
      write.reject(new Error("private diagnostic"));
      expect(await status).toBe("Clipboard write failed");
      await expect(
        finishCopy(
          selected,
          {
            kind: "success",
            result: {},
          },
          {
            writeText,
          },
        ),
      ).rejects.toThrow("invalid browser response");
      expect(writeText).toHaveBeenCalledTimes(1);
    }
  });
});

describe("AuthorizationSession", () => {
  test("starts disconnected and status reads never create a native connection", () => {
    const { session, created } = sessionWithPorts();
    expect(session.getState()).toEqual({
      status: "disconnected",
    });
    expect(session.getState()).toEqual({
      status: "disconnected",
    });
    expect(created()).toBe(0);
  });

  test("retains a successful connection and ignores repeated authorization", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    expect(session.getState()).toEqual({
      status: "authorizing",
    });
    expect(port.sent).toEqual([
      {
        action: "session.authorize",
        params: {},
      },
    ]);
    port.receive(authorizedResponse);
    await expect(pending).resolves.toEqual({
      status: "authorized",
    });
    await expect(session.authorize()).resolves.toEqual({
      status: "authorized",
    });
    expect(session.getState()).toEqual({
      status: "authorized",
    });
    expect(port.sent).toHaveLength(1);
    expect(port.disconnectCount).toBe(0);
    expect(created()).toBe(1);
  });

  test("repeated authorization while pending returns authorizing without a second request", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    await expect(session.authorize()).resolves.toEqual({
      status: "authorizing",
    });
    expect(created()).toBe(1);
    expect(port.sent).toHaveLength(1);
    port.receive(authorizedResponse);
    await expect(pending).resolves.toEqual({
      status: "authorized",
    });
  });

  test("authorization completes without an initiating message response recipient", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const unhandled: unknown[] = [];
    // onUnhandled records unexpected promise rejections.
    const onUnhandled = (reason: unknown) => unhandled.push(reason);
    process.on("unhandledRejection", onUnhandled);
    // respond simulates a recipient that closed before delivery.
    const respond = jest.fn(() => {
      throw new Error("response recipient is unavailable");
    });
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "moz-extension://extension-id/popup.html",
    );
    const sender = {
      id: "extension-id",
      url: "moz-extension://extension-id/popup.html",
    };

    try {
      expect(
        handler(
          {
            type: "session.authorize",
          },
          sender,
          respond,
        ),
      ).toBe(true);
      port.receive(authorizedResponse);
      await new Promise((resolve) => setTimeout(resolve, 0));

      expect(respond).toHaveBeenCalledTimes(1);
      expect(port.disconnectCount).toBe(0);
      expect(session.getState()).toEqual({
        status: "authorized",
      });

      const statusResponse = jest.fn();
      expect(
        handler(
          {
            type: "session.status",
          },
          sender,
          statusResponse,
        ),
      ).toBeUndefined();
      expect(statusResponse).toHaveBeenCalledWith({
        status: "authorized",
      });
      expect(unhandled).toEqual([]);
    } finally {
      process.off("unhandledRejection", onUnhandled);
    }
  });

  test("returns the final authorization state through a live message response", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const respond = jest.fn();
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "moz-extension://extension-id/popup.html",
    );
    expect(
      handler(
        {
          type: "session.authorize",
        },
        {
          id: "extension-id",
          url: "moz-extension://extension-id/popup.html",
        },
        respond,
      ),
    ).toBe(true);
    port.receive(authorizedResponse);
    await Promise.resolve();
    await Promise.resolve();
    expect(respond).toHaveBeenCalledWith({
      status: "authorized",
    });
  });

  test("records backend authorization failures and opens a fresh connection on retry", async () => {
    for (const code of [
      "authorization_denied",
      "authorization_cancelled",
      "authorization_timeout",
      "application_busy",
      "browser_integration_unavailable",
    ] as const) {
      const failedPort = new FakePort();
      const retryPort = new FakePort();
      const { session, created } = sessionWithPorts([
        failedPort,
        retryPort,
      ]);
      const failed = session.authorize();
      failedPort.receive({
        error: {
          code,
        },
      });
      await expect(failed).resolves.toEqual({
        status: "disconnected",
        failure: {
          kind: "backend",
          code,
        },
      });
      expect(failedPort.disconnectCount).toBe(1);
      const retry = session.authorize();
      expect(session.getState()).toEqual({
        status: "authorizing",
      });
      expect(created()).toBe(2);
      expect(retryPort.sent).toHaveLength(1);
      retryPort.receive(authorizedResponse);
      await expect(retry).resolves.toEqual({
        status: "authorized",
      });
    }
  });

  test("maps connection creation failures without exposing exception text", async () => {
    const session = new AuthorizationSession(() => {
      throw new Error("browser generated private detail");
    });
    await expect(session.authorize()).resolves.toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "connection_failed",
      },
    });
  });

  test("maps native timeout and disconnection to local transport codes", async () => {
    jest.useFakeTimers();
    const timeoutPort = new FakePort();
    const timeoutSetup = sessionWithPorts([
      timeoutPort,
    ]);
    const timedOut = timeoutSetup.session.authorize();
    jest.advanceTimersByTime(130_000);
    await Promise.resolve();
    await Promise.resolve();
    await expect(timedOut).resolves.toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "timeout",
      },
    });
    expect(timeoutPort.disconnectCount).toBe(1);

    const disconnectedPort = new FakePort();
    const disconnectedSetup = sessionWithPorts([
      disconnectedPort,
    ]);
    const disconnected = disconnectedSetup.session.authorize();
    disconnectedPort.remoteDisconnect();
    await expect(disconnected).resolves.toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "disconnected",
      },
    });
  });

  test("preserves a settling transport failure across a status read", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    port.remoteDisconnect();
    expect(session.getState()).toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "disconnected",
      },
    });
    await expect(pending).resolves.toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "disconnected",
      },
    });
  });

  test("prevents obsolete attempts from overwriting newer authorization or disconnect", async () => {
    const first = new FakePort();
    const second = new FakePort();
    const { session } = sessionWithPorts([
      first,
      second,
    ]);
    const obsolete = session.authorize();
    first.remoteDisconnect();
    const current = session.authorize();
    await expect(obsolete).resolves.toEqual({
      status: "authorizing",
    });
    expect(session.getState()).toEqual({
      status: "authorizing",
    });
    second.receive(authorizedResponse);
    await expect(current).resolves.toEqual({
      status: "authorized",
    });

    const disconnectedPort = new FakePort();
    const disconnectedSession = sessionWithPorts([
      disconnectedPort,
    ]).session;
    const obsoleteAfterDisconnect = disconnectedSession.authorize();
    disconnectedPort.remoteDisconnect();
    expect(disconnectedSession.getState()).toMatchObject({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "disconnected",
      },
    });
    expect(disconnectedSession.disconnect()).toEqual({
      status: "disconnected",
    });
    await expect(obsoleteAfterDisconnect).resolves.toEqual({
      status: "disconnected",
    });
    expect(disconnectedSession.getState()).toEqual({
      status: "disconnected",
    });
  });

  test("rejects a successful reply if its connection closes immediately", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    port.receive(authorizedResponse);
    port.remoteDisconnect();
    await expect(pending).resolves.toEqual({
      status: "disconnected",
      failure: {
        kind: "transport",
        code: "disconnected",
      },
    });
  });

  test("reconciles an authorized remote disconnection and allows a new attempt", async () => {
    const first = new FakePort();
    const second = new FakePort();
    const { session } = sessionWithPorts([
      first,
      second,
    ]);
    const pending = session.authorize();
    first.receive(authorizedResponse);
    await pending;
    first.remoteDisconnect();
    expect(session.getState()).toEqual({
      status: "disconnected",
    });
    const retry = session.authorize();
    expect(second.sent).toHaveLength(1);
    second.receive(authorizedResponse);
    await expect(retry).resolves.toEqual({
      status: "authorized",
    });
  });

  test("disconnects authorized sessions idempotently and clears prior failure", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    port.receive({
      error: {
        code: "authorization_denied",
      },
    });
    await pending;
    expect(session.disconnect()).toEqual({
      status: "disconnected",
    });
    expect(session.disconnect()).toEqual({
      status: "disconnected",
    });

    const authorizedPort = new FakePort();
    const authorizedSession = sessionWithPorts([
      authorizedPort,
    ]).session;
    const authorize = authorizedSession.authorize();
    authorizedPort.receive(authorizedResponse);
    await authorize;
    expect(authorizedSession.disconnect()).toEqual({
      status: "disconnected",
    });
    expect(authorizedPort.disconnectCount).toBe(1);
    expect(authorizedSession.getState()).toEqual({
      status: "disconnected",
    });
  });

  test("does not cancel an authorization when disconnect is requested", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    expect(session.disconnect()).toEqual({
      status: "authorizing",
    });
    expect(port.disconnectCount).toBe(0);
    port.receive(authorizedResponse);
    await expect(pending).resolves.toEqual({
      status: "authorized",
    });
  });

  test("clears the previous failure when a new attempt starts", async () => {
    const first = new FakePort();
    const second = new FakePort();
    const { session } = sessionWithPorts([
      first,
      second,
    ]);
    const failed = session.authorize();
    first.receive({
      error: {
        code: "authorization_denied",
      },
    });
    await failed;
    const retry = session.authorize();
    expect(session.getState()).toEqual({
      status: "authorizing",
    });
    second.receive(authorizedResponse);
    await retry;
  });

  test("does not retry or reconnect automatically after failure", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const pending = session.authorize();
    port.receive({
      error: {
        code: "authorization_denied",
      },
    });
    await pending;
    expect(session.getState().status).toBe("disconnected");
    expect(session.getState().status).toBe("disconnected");
    expect(created()).toBe(1);
  });

  test("search while disconnected or authorizing never starts another connection", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    await expect(
      session.search({
        query: "mail",
      }),
    ).resolves.toEqual({
      kind: "unavailable",
      state: {
        status: "disconnected",
      },
    });
    const authorization = session.authorize();
    await expect(session.search({})).resolves.toEqual({
      kind: "unavailable",
      state: {
        status: "authorizing",
      },
    });
    expect(created()).toBe(1);
    expect(port.sent).toHaveLength(1);
    port.receive(authorizedResponse);
    await authorization;
  });

  test("preserves full search results and reuses the authorized connection", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;

    const params = {
      query: "mail",
      url: "https://mail.example.test/login",
    };
    const pending = session.search(params);
    expect(port.sent[1]).toEqual({
      action: "login.search",
      params,
    });
    const result: SearchResult = {
      vaults: [
        {
          id: "vault-1",
          name: "Personal",
          icon: "paw",
          color: "none",
          locked: false,
        },
        {
          id: "vault-2",
          name: "Work",
          icon: "paw",
          color: "none",
          locked: true,
        },
      ],
      logins: [
        {
          vault_id: "vault-1",
          item_id: "item-1",
          title: "Mailbox",
          subtitle: "me@example.test",
          urls: [
            "https://mail.example.test",
          ],
          matches_origin: true,
          has_totp: true,
          favicon: {
            format: "png",
            data: "AQ==",
          },
        },
      ],
      theme: "future-theme",
      truncated: true,
    };
    port.receive({
      result,
    });
    await expect(pending).resolves.toEqual({
      kind: "success",
      result,
    });
    expect(session.getState()).toEqual({
      status: "authorized",
    });
    expect(created()).toBe(1);
    expect(port.disconnectCount).toBe(0);
  });

  test("keeps empty locked-vault results and recoverable backend errors authorized", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;

    const lockedVault = {
      id: "vault-1",
      name: "Personal",
      icon: "paw",
      color: "none",
      locked: true,
    };
    const empty = session.search({});
    port.receive({
      result: {
        vaults: [
          lockedVault,
        ],
        logins: [],
        theme: "system",
        truncated: false,
      },
    });
    await expect(empty).resolves.toMatchObject({
      kind: "success",
      result: {
        vaults: [
          lockedVault,
        ],
        logins: [],
      },
    });

    for (const vaults of [
      [
        {
          ...lockedVault,
          locked: false,
        },
      ],
      [],
    ]) {
      const pending = session.search({});
      port.receive({
        result: {
          vaults,
          logins: [],
          theme: "system",
          truncated: false,
        },
      });
      await expect(pending).resolves.toMatchObject({
        kind: "success",
        result: {
          vaults,
        },
      });
    }

    const backendFailure = session.search({});
    port.receive({
      error: {
        code: "request_timeout",
      },
    });
    await expect(backendFailure).resolves.toEqual({
      kind: "failure",
      code: "request_timeout",
    });
    // Simulate an untyped caller passing a numeric query.
    const invalidParams: SearchRequest["params"] = {};
    Object.assign(invalidParams, {
      query: 42,
    });
    const invalidRequest = session.search(invalidParams);
    await expect(invalidRequest).resolves.toEqual({
      kind: "failure",
      code: "invalid_request",
    });
    expect(session.getState()).toEqual({
      status: "authorized",
    });
    expect(port.disconnectCount).toBe(0);
  });

  test("authorization loss and integration unavailability disconnect with backend codes", async () => {
    for (const code of [
      "authorization_required",
      "browser_integration_unavailable",
    ] as const) {
      const port = new FakePort();
      const { session } = sessionWithPorts([
        port,
      ]);
      const authorization = session.authorize();
      port.receive(authorizedResponse);
      await authorization;
      const pending = session.search({});
      port.receive({
        error: {
          code,
        },
      });
      await expect(pending).resolves.toEqual({
        kind: "unavailable",
        state: {
          status: "disconnected",
          failure: {
            kind: "backend",
            code,
          },
        },
      });
      expect(port.disconnectCount).toBe(1);
    }
  });

  test("concurrent search reports request in progress without closing the connection", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;

    const pending = session.search({
      query: "first",
    });
    await expect(
      session.search({
        query: "second",
      }),
    ).resolves.toEqual({
      kind: "failure",
      code: "request_in_progress",
    });
    expect(port.sent).toHaveLength(2);
    expect(port.disconnectCount).toBe(0);
    port.receive({
      result: {
        vaults: [],
        logins: [],
        theme: "system",
        truncated: false,
      },
    });
    await expect(pending).resolves.toMatchObject({
      kind: "success",
    });
  });

  test("distinguishes backend and transport timeouts", async () => {
    jest.useFakeTimers();
    const backendPort = new FakePort();
    const backendSession = sessionWithPorts([
      backendPort,
    ]).session;
    const authorization = backendSession.authorize();
    backendPort.receive(authorizedResponse);
    await authorization;
    const backendSearch = backendSession.search({});
    backendPort.receive({
      error: {
        code: "request_timeout",
      },
    });
    await expect(backendSearch).resolves.toEqual({
      kind: "failure",
      code: "request_timeout",
    });
    expect(backendSession.getState().status).toBe("authorized");

    const transportPort = new FakePort();
    const transportSession = sessionWithPorts([
      transportPort,
    ]).session;
    const transportAuthorization = transportSession.authorize();
    transportPort.receive(authorizedResponse);
    await transportAuthorization;
    const transportSearch = transportSession.search({});
    jest.advanceTimersByTime(10_000);
    await expect(transportSearch).resolves.toEqual({
      kind: "unavailable",
      state: {
        status: "disconnected",
        failure: {
          kind: "transport",
          code: "timeout",
        },
      },
    });
  });

  test("disconnection, send failure, and malformed search responses disconnect", async () => {
    for (const failure of [
      "disconnect",
      "send",
      "malformed",
    ]) {
      const port = new FakePort();
      const { session } = sessionWithPorts([
        port,
      ]);
      const authorization = session.authorize();
      port.receive(authorizedResponse);
      await authorization;

      if (failure === "send") {
        port.sendError = new Error("private transport detail");
      }
      const pending = session.search({});
      if (failure === "disconnect") {
        port.remoteDisconnect();
      } else if (failure === "malformed") {
        port.receive({
          result: {
            logins: "invalid",
          },
        });
      }

      const code =
        failure === "send"
          ? "send_failed"
          : failure === "malformed"
            ? "invalid_response"
            : "disconnected";
      await expect(pending).resolves.toEqual({
        kind: "unavailable",
        state: {
          status: "disconnected",
          failure: {
            kind: "transport",
            code,
          },
        },
      });
      expect(port.disconnectCount).toBe(failure === "disconnect" ? 0 : 1);
    }
  });

  test("disconnect supersedes a pending search without exposing its result", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;
    const pending = session.search({});
    expect(session.disconnect()).toEqual({
      status: "disconnected",
    });
    await expect(pending).resolves.toEqual({
      kind: "superseded",
    });
    expect(session.getState()).toEqual({
      status: "disconnected",
    });
  });

  test("disconnect supersedes an already received successful search response", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;

    const pending = session.search({
      query: "mail",
    });
    port.receive({
      result: {
        vaults: [
          {
            id: "vault-1",
            name: "Personal",
            icon: "paw",
            color: "none",
            locked: false,
          },
        ],
        logins: [
          {
            vault_id: "vault-1",
            item_id: "item-1",
            title: "Mailbox",
            urls: [
              "https://mail.example.test",
            ],
            matches_origin: true,
            has_totp: false,
          },
        ],
        theme: "system",
        truncated: false,
      },
    });
    expect(session.disconnect()).toEqual({
      status: "disconnected",
    });

    await expect(pending).resolves.toEqual({
      kind: "superseded",
    });
    expect(session.getState()).toEqual({
      status: "disconnected",
    });
  });

  test("a stale search cannot invalidate a newer authorized connection", async () => {
    const first = new FakePort();
    const second = new FakePort();
    const { session } = sessionWithPorts([
      first,
      second,
    ]);
    const firstAuthorization = session.authorize();
    first.receive(authorizedResponse);
    await firstAuthorization;
    const stale = session.search({});
    first.remoteDisconnect();
    expect(session.getState().status).toBe("disconnected");
    const secondAuthorization = session.authorize();
    second.receive(authorizedResponse);
    await secondAuthorization;
    await expect(stale).resolves.toEqual({
      kind: "superseded",
    });
    expect(session.getState()).toEqual({
      status: "authorized",
    });
    expect(second.disconnectCount).toBe(0);
  });
});

describe("internal session messages", () => {
  test("accepts exact session commands and validated search parameters", () => {
    for (const message of [
      {
        type: "session.status",
      },
      {
        type: "session.authorize",
      },
      {
        type: "session.disconnect",
      },
      {
        type: "login.search",
        params: {},
      },
      {
        type: "login.search",
        params: {
          query: "mail",
          url: "https://mail.example.test",
        },
      },
    ]) {
      expect(isSessionMessage(message)).toBe(true);
    }
    for (const message of [
      null,
      [],
      {
        type: "session.status",
        extra: true,
      },
      {
        type: "session.search",
      },
      {
        type: 1,
      },
      {
        type: "login.search",
      },
      {
        type: "login.search",
        params: null,
      },
      {
        type: "login.search",
        params: {
          query: 42,
        },
      },
      {
        type: "login.search",
        params: {
          extra: true,
        },
      },
      {
        type: "login.search",
        params: {},
        extra: true,
      },
    ]) {
      expect(isSessionMessage(message)).toBe(false);
    }
  });

  test("ignores malformed commands and senders outside the popup", () => {
    const { session, created } = sessionWithPorts();
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "chrome-extension://extension-id/popup.html",
    );
    const respond = jest.fn();
    for (const [message, sender] of [
      [
        {
          type: "session.status",
          extra: true,
        },
        {
          id: "extension-id",
          url: "chrome-extension://extension-id/popup.html",
        },
      ],
      [
        {
          type: "session.authorize",
        },
        {
          id: "other-extension",
          url: "chrome-extension://extension-id/popup.html",
        },
      ],
      [
        {
          type: "session.authorize",
        },
        {
          id: "extension-id",
          url: "chrome-extension://extension-id/options.html",
        },
      ],
    ] as const) {
      expect(handler(message, sender, respond)).toBeUndefined();
    }
    expect(respond).not.toHaveBeenCalled();
    expect(created()).toBe(0);
  });

  test("answers status and disconnect synchronously", () => {
    const { session } = sessionWithPorts();
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "chrome-extension://extension-id/popup.html",
    );
    const respond = jest.fn();
    const sender = {
      id: "extension-id",
      url: "chrome-extension://extension-id/popup.html",
    };
    expect(
      handler(
        {
          type: "session.status",
        },
        sender,
        respond,
      ),
    ).toBeUndefined();
    expect(respond).toHaveBeenLastCalledWith({
      status: "disconnected",
    });
    expect(
      handler(
        {
          type: "session.disconnect",
        },
        sender,
        respond,
      ),
    ).toBeUndefined();
    expect(respond).toHaveBeenLastCalledWith({
      status: "disconnected",
    });
  });

  test("dispatches search and returns its typed outcome", async () => {
    const port = new FakePort();
    const { session } = sessionWithPorts([
      port,
    ]);
    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "chrome-extension://extension-id/popup.html",
    );
    const respond = jest.fn();
    expect(
      handler(
        {
          type: "login.search",
          params: {
            query: "mail",
          },
        },
        {
          id: "extension-id",
          url: "chrome-extension://extension-id/popup.html",
        },
        respond,
      ),
    ).toBe(true);
    port.receive({
      result: {
        vaults: [],
        logins: [],
        theme: "system",
        truncated: false,
      },
    });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(respond).toHaveBeenCalledWith({
      kind: "success",
      result: {
        vaults: [],
        logins: [],
        theme: "system",
        truncated: false,
      },
    });
    expect(port.sent[1]).toEqual({
      action: "login.search",
      params: {
        query: "mail",
      },
    });
  });

  test("rejects unauthorized search senders and tolerates a missing response recipient", async () => {
    const port = new FakePort();
    const { session, created } = sessionWithPorts([
      port,
    ]);
    const handler = createSessionMessageHandler(
      session,
      "extension-id",
      "chrome-extension://extension-id/popup.html",
    );
    const respond = jest.fn();
    expect(
      handler(
        {
          type: "login.search",
          params: {},
        },
        {
          id: "other-extension",
          url: "chrome-extension://extension-id/popup.html",
        },
        respond,
      ),
    ).toBeUndefined();
    expect(created()).toBe(0);
    expect(respond).not.toHaveBeenCalled();

    const authorization = session.authorize();
    port.receive(authorizedResponse);
    await authorization;
    const unhandled: unknown[] = [];
    // onUnhandled records unexpected promise rejections.
    const onUnhandled = (reason: unknown) => unhandled.push(reason);
    process.on("unhandledRejection", onUnhandled);
    // unavailableRecipient simulates a closed popup.
    const unavailableRecipient = jest.fn(() => {
      throw new Error("response recipient is unavailable");
    });
    try {
      expect(
        handler(
          {
            type: "login.search",
            params: {},
          },
          {
            id: "extension-id",
            url: "chrome-extension://extension-id/popup.html",
          },
          unavailableRecipient,
        ),
      ).toBe(true);
      port.receive({
        result: {
          vaults: [],
          logins: [],
          theme: "system",
          truncated: false,
        },
      });
      await new Promise((resolve) => setTimeout(resolve, 0));
      expect(unavailableRecipient).toHaveBeenCalledTimes(1);
      expect(session.getState()).toEqual({
        status: "authorized",
      });
      expect(unhandled).toEqual([]);
    } finally {
      process.off("unhandledRejection", onUnhandled);
    }
  });
});
