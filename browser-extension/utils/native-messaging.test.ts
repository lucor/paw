// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { afterEach, describe, expect, jest, test } from "bun:test";
import {
  ACTION_AUTHORIZE,
  ACTION_LOGIN_GET,
  ACTION_LOGIN_SEARCH,
  type AuthorizationResponse,
  type AuthorizeRequest,
  type CopyRequest,
  type ProtocolErrorResponse,
  type SearchRequest,
} from "./browser-protocol.ts";
import {
  NativeMessagingClient,
  NativeMessagingError,
  type NativeMessagingErrorCode,
} from "./native-messaging.ts";
import { FakePort } from "./test-helpers/fake-port.ts";

// authorize requests access to Paw.
const authorize: AuthorizeRequest = {
  action: ACTION_AUTHORIZE,
  params: {},
};
// search requests all available logins.
const search: SearchRequest = {
  action: ACTION_LOGIN_SEARCH,
  params: {},
};
// copy requests a single password.
const copy: CopyRequest = {
  action: ACTION_LOGIN_GET,
  params: {
    vault_id: "vault",
    item_id: "item",
    mode: "copy",
    fields: [
      "password",
    ],
  },
};
// authorized represents a successful authorization.
const authorized: AuthorizationResponse = {
  result: {
    authorized: true,
  },
};
// searchResult represents an empty search response.
const searchResult = {
  result: {
    vaults: [],
    logins: [],
    theme: "system",
    truncated: false,
  },
};

// clientFor pairs a client with its controllable transport.
function clientFor(port = new FakePort()) {
  return {
    port,
    client: new NativeMessagingClient(port.asPort()),
  };
}

// expectCode checks the transport error and its stable code.
function expectCode(promise: Promise<unknown>, code: NativeMessagingErrorCode) {
  return expect(promise).rejects.toMatchObject({
    name: "NativeMessagingError",
    code,
  });
}

afterEach(() => {
  jest.useRealTimers();
});

describe("NativeMessagingClient", () => {
  test("sends and validates a successful response", async () => {
    const { client, port } = clientFor();
    const result = client.request(authorize);
    expect(port.sent).toEqual([
      authorize,
    ]);
    port.receive(authorized);
    expect(await result).toEqual(authorized);
    expect(client.closed).toBe(false);
  });

  test("allows sequential requests on one connection", async () => {
    const { client, port } = clientFor();
    const first = client.request(search);
    port.receive(searchResult);
    await expect(first).resolves.toEqual(searchResult);
    const second = client.request(authorize);
    port.receive(authorized);
    await expect(second).resolves.toEqual(authorized);
    expect(port.sent).toHaveLength(2);
  });

  test("rejects concurrent requests without disturbing the pending request", async () => {
    const { client, port } = clientFor();
    const pending = client.request(search);
    await expectCode(client.request(authorize), "request_in_progress");
    expect(client.closed).toBe(false);
    expect(port.sent).toHaveLength(1);
    port.receive(searchResult);
    await expect(pending).resolves.toEqual(searchResult);
  });

  test("rejects invalid and oversized requests without sending or closing", async () => {
    const { client, port } = clientFor();
    const invalidSearch: SearchRequest = {
      action: ACTION_LOGIN_SEARCH,
      params: {},
    };
    Object.defineProperty(invalidSearch.params, "query", {
      value: 42,
      enumerable: false,
    });
    await expectCode(
      client.request({
        ...authorize,
        // Add an unexpected property to exercise the runtime validator.
        params: Object.assign({}, authorize.params, {
          extra: true,
        }),
      }),
      "invalid_request",
    );
    await expectCode(client.request(invalidSearch), "invalid_request");
    await expectCode(
      client.request({
        action: ACTION_LOGIN_SEARCH,
        params: {
          query: "x".repeat(5000),
        },
      }),
      "invalid_request",
    );
    expect(port.sent).toHaveLength(0);
    expect(client.closed).toBe(false);
  });

  test("snapshots the submitted request for sending and response validation", async () => {
    const { client, port } = clientFor();
    const request = structuredClone(copy);
    const pending = client.request(request);
    request.params.fields[0] = "username";
    expect(port.sent[0]).toEqual(copy);
    port.receive({
      result: {
        password: "secret",
      },
    });
    await expect(pending).resolves.toEqual({
      result: {
        password: "secret",
      },
    });
  });

  test("preserves a valid backend protocol error before immediate disconnection", async () => {
    jest.useFakeTimers();
    const { client, port } = clientFor();
    const pending = client.request(authorize);
    const response: ProtocolErrorResponse = {
      error: {
        code: "browser_integration_unavailable",
      },
    };
    port.receive(response);
    expect(client.closed).toBe(false);
    port.remoteDisconnect();
    await expect(pending).resolves.toEqual(response);
    expect(client.closed).toBe(true);
    expect(jest.getTimerCount()).toBe(0);
    expect(port.onMessage.listeners.size).toBe(0);
    expect(port.onDisconnect.listeners.size).toBe(0);
  });

  test("cleans up after malformed, incompatible, or unsolicited responses", async () => {
    jest.useFakeTimers();
    for (const response of [
      null,
      {
        result: {
          authorized: true,
        },
      },
      {
        result: {
          username: "not requested",
        },
      },
    ]) {
      const { client, port } = clientFor();
      const pending = client.request(copy);
      port.receive(response);
      await expectCode(pending, "invalid_response");
      expect(client.closed).toBe(true);
      expect(port.disconnectCount).toBe(1);
      expect(jest.getTimerCount()).toBe(0);
      expect(port.onMessage.listeners.size).toBe(0);
      expect(port.onDisconnect.listeners.size).toBe(0);
    }
    const idle = clientFor();
    idle.port.receive(authorized);
    expect(idle.client.closed).toBe(true);
    expect(idle.port.disconnectCount).toBe(1);
    expect(idle.port.onMessage.listeners.size).toBe(0);
    expect(idle.port.onDisconnect.listeners.size).toBe(0);
  });

  test("uses ordinary and authorization deadlines and closes permanently on timeout", async () => {
    jest.useFakeTimers();
    const ordinary = clientFor();
    const ordinaryPending = ordinary.client.request(search);
    jest.advanceTimersByTime(9_999);
    expect(ordinary.client.closed).toBe(false);
    jest.advanceTimersByTime(1);
    await expectCode(ordinaryPending, "timeout");
    expect(ordinary.client.closed).toBe(true);
    expect(jest.getTimerCount()).toBe(0);
    expect(ordinary.port.onMessage.listeners.size).toBe(0);
    expect(ordinary.port.onDisconnect.listeners.size).toBe(0);
    await expectCode(ordinary.client.request(search), "disconnected");

    const auth = clientFor();
    const authPending = auth.client.request(authorize);
    jest.advanceTimersByTime(10_000);
    expect(auth.client.closed).toBe(false);
    jest.advanceTimersByTime(119_999);
    expect(auth.client.closed).toBe(false);
    jest.advanceTimersByTime(1);
    await expectCode(authPending, "timeout");
    expect(auth.client.closed).toBe(true);
  });

  test("ignores late responses after timeout or explicit closure", async () => {
    jest.useFakeTimers();
    const timed = clientFor();
    const pending = timed.client.request(search);
    jest.advanceTimersByTime(10_000);
    await expectCode(pending, "timeout");
    timed.port.receive(searchResult);
    expect(timed.client.closed).toBe(true);

    const closed = clientFor();
    const pendingAfterClose = closed.client.request(search);
    closed.client.close();
    await expectCode(pendingAfterClose, "disconnected");
    closed.port.receive(searchResult);
    expect(closed.client.closed).toBe(true);
  });

  test("disconnects and cleans up after synchronous send failure", async () => {
    jest.useFakeTimers();
    const port = new FakePort();
    port.sendError = new Error("private browser detail");
    const { client } = clientFor(port);
    await expectCode(client.request(search), "send_failed");
    expect(client.closed).toBe(true);
    expect(port.disconnectCount).toBe(1);
    expect(jest.getTimerCount()).toBe(0);
    expect(port.onMessage.listeners.size).toBe(0);
    expect(port.onDisconnect.listeners.size).toBe(0);
  });

  test("cleans up after remote disconnection while idle or pending", async () => {
    jest.useFakeTimers();
    const idle = clientFor();
    idle.port.remoteDisconnect();
    expect(idle.client.closed).toBe(true);
    expect(idle.port.disconnectCount).toBe(0);
    expect(idle.port.onMessage.listeners.size).toBe(0);
    expect(idle.port.onDisconnect.listeners.size).toBe(0);

    const active = clientFor();
    const pending = active.client.request(search);
    active.port.remoteDisconnect();
    await expectCode(pending, "disconnected");
    expect(active.client.closed).toBe(true);
    expect(active.port.disconnectCount).toBe(0);
    expect(jest.getTimerCount()).toBe(0);
    expect(active.port.onMessage.listeners.size).toBe(0);
    expect(active.port.onDisconnect.listeners.size).toBe(0);
  });

  test("explicit closure is idempotent and settles pending work once", async () => {
    jest.useFakeTimers();
    const { client, port } = clientFor();
    const pending = client.request(search);
    const settled = jest.fn();
    void pending.catch(settled);
    client.close();
    client.close();
    await expectCode(pending, "disconnected");
    expect(settled).toHaveBeenCalledTimes(1);
    expect(port.disconnectCount).toBe(1);
    expect(port.onMessage.listeners.size).toBe(0);
    expect(port.onDisconnect.listeners.size).toBe(0);
    expect(jest.getTimerCount()).toBe(0);
  });

  test("preserves a valid response followed immediately by disconnection", async () => {
    const { client, port } = clientFor();
    const pending = client.request(authorize);
    port.receive(authorized);
    port.remoteDisconnect();
    await expect(pending).resolves.toEqual(authorized);
    expect(client.closed).toBe(true);
  });

  test("clears the timer after a response and removes listeners on close", async () => {
    jest.useFakeTimers();
    const { client, port } = clientFor();
    const pending = client.request(search);
    expect(jest.getTimerCount()).toBe(1);
    port.receive(searchResult);
    await pending;
    expect(jest.getTimerCount()).toBe(0);
    expect(port.onMessage.listeners.size).toBe(1);
    client.close();
    expect(port.onMessage.listeners.size).toBe(0);
    expect(port.onDisconnect.listeners.size).toBe(0);
    expect(jest.getTimerCount()).toBe(0);
  });

  test("rejects requests after closure", async () => {
    const { client, port } = clientFor();
    client.close();
    await expectCode(client.request(search), "disconnected");
    expect(port.sent).toHaveLength(0);
  });

  test("exports a typed local error distinct from protocol responses", () => {
    const error = new NativeMessagingError("timeout");
    expect(error).toBeInstanceOf(Error);
    expect(error.code).toBe("timeout");
    expect(error.message).toBe("timeout");
  });
});
