// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { afterEach, describe, expect, jest, test } from "bun:test";
import { NativeMessagingClient } from "./native-messaging.ts";
import { AuthorizationSession } from "./session.ts";
import {
  createSessionMessageHandler,
  isSessionMessage,
} from "./session-messages.ts";
import { FakePort } from "./test-helpers/fake-port.js";

const authorizedResponse = {
  result: {
    authorized: true,
  },
};

function sessionWithPorts(ports = []) {
  let created = 0;
  const session = new AuthorizationSession(() => {
    const port = ports[created];
    created += 1;
    if (!port) {
      throw new Error("test port unavailable");
    }
    return new NativeMessagingClient(port);
  });
  return {
    session,
    created: () => created,
  };
}

afterEach(() => {
  jest.useRealTimers();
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
    const unhandled = [];
    const onUnhandled = (reason) => unhandled.push(reason);
    process.on("unhandledRejection", onUnhandled);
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
    ]) {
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
});

describe("internal session messages", () => {
  test("accepts only the three exact message shapes", () => {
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
    ]) {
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
});
