// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { afterEach, describe, expect, jest, test } from "bun:test";
import { PopupSearchController } from "./popup-search-controller.ts";

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return {
    promise,
    resolve,
    reject,
  };
}

function success(title) {
  return {
    kind: "success",
    result: {
      vaults: [],
      logins: [],
      has_locked_vaults: false,
      theme: "system",
      truncated: false,
      title,
    },
  };
}

function setup() {
  const requests = [];
  const outcomes = [];
  const failures = [];
  const searching = [];
  const controller = new PopupSearchController(
    (query, vaultID) => {
      const request = deferred();
      requests.push({
        vaultID,
        query,
        request,
      });
      return request.promise;
    },
    (query) => searching.push(query),
    (outcome, current) =>
      outcomes.push({
        outcome,
        current,
      }),
    () => failures.push(true),
  );
  return {
    controller,
    requests,
    outcomes,
    failures,
    searching,
  };
}

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
}

afterEach(() => {
  jest.useRealTimers();
});

describe("popup search concurrency", () => {
  test("ignores stale vault responses and retries missing selections across all vaults", async () => {
    const state = setup();
    const { controller, requests, outcomes } = state;
    controller.enter();
    controller.setQuery("mail");
    controller.selectVault("a");
    requests[0].request.resolve(success("old"));
    await settle();
    expect(requests[1]).toMatchObject({
      query: "mail",
      vaultID: "a",
    });
    controller.selectVault("b");
    requests[1].request.resolve(success("stale"));
    await settle();
    expect(requests[2]).toMatchObject({
      query: "mail",
      vaultID: "b",
    });
    requests[2].request.resolve(success("missing"));
    await settle();
    expect(controller.selectedVault).toBe("");
    expect(requests[3]).toMatchObject({
      query: "mail",
      vaultID: "",
    });
    expect(outcomes).toHaveLength(0);
    requests[3].request.resolve(success("all"));
    await settle();
    expect(outcomes).toHaveLength(1);
    controller.selectVault("a");
    controller.leave();
    expect(controller.selectedVault).toBe("");
  });
  test("starts an immediate empty search when entering each authorized view", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
    ]);
    state.requests[0].request.resolve(success("initial"));
    await settle();
    state.controller.leave();
    state.controller.enter();
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "",
    ]);
  });

  test("debounces text and sends the cleared query as an unfiltered search", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.requests[0].request.resolve(success("initial"));
    await settle();
    state.controller.setQuery("paw");
    jest.advanceTimersByTime(249);
    expect(state.requests).toHaveLength(1);
    jest.advanceTimersByTime(1);
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "paw",
    ]);
    state.requests[1].request.resolve(success("text"));
    await settle();
    state.controller.setQuery("");
    jest.advanceTimersByTime(250);
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "paw",
      "",
    ]);
  });

  test("keeps only the latest query while an earlier search is in flight", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("one");
    jest.advanceTimersByTime(250);
    state.controller.setQuery("two");
    jest.advanceTimersByTime(250);
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
    ]);
    state.requests[0].request.resolve(success("stale"));
    await settle();
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "two",
    ]);
  });

  test("suppresses obsolete results and recoverable failures", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("new");
    jest.advanceTimersByTime(250);
    state.requests[0].request.resolve(success("obsolete"));
    await settle();
    state.controller.setQuery("newest");
    jest.advanceTimersByTime(250);
    state.requests[1].request.resolve({
      kind: "failure",
      code: "timeout",
    });
    await settle();
    expect(state.outcomes).toEqual([]);
  });

  test("processes authorization loss from an obsolete query", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("new");
    jest.advanceTimersByTime(250);
    state.requests[0].request.resolve({
      kind: "unavailable",
      state: {
        status: "disconnected",
      },
    });
    await settle();
    expect(state.outcomes).toHaveLength(1);
    expect(state.outcomes[0].outcome.kind).toBe("unavailable");
    expect(state.outcomes[0].current).toBe(false);
  });

  test("processes a superseded outcome from an obsolete query", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("latest");
    jest.advanceTimersByTime(250);
    state.requests[0].request.resolve({
      kind: "superseded",
    });
    await settle();
    expect(state.outcomes).toEqual([
      {
        outcome: {
          kind: "superseded",
        },
        current: false,
      },
    ]);
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "latest",
    ]);
  });

  test("reenters the authorized view with a fresh initial search after reconciliation", async () => {
    jest.useFakeTimers();
    const requests = [];
    let controller;
    controller = new PopupSearchController(
      (query) => {
        const request = deferred();
        requests.push({
          query,
          request,
        });
        return request.promise;
      },
      () => {},
      (outcome) => {
        if (outcome.kind !== "superseded") {
          return;
        }
        controller.leave();
        void Promise.resolve({
          status: "authorized",
        }).then((state) => {
          if (state.status === "authorized") {
            controller.enter();
          }
        });
      },
      () => {},
    );
    controller.enter();
    controller.setQuery("obsolete");
    jest.advanceTimersByTime(250);
    requests[0].request.resolve({
      kind: "superseded",
    });
    await settle();
    await settle();
    expect(requests.map(({ query }) => query)).toEqual([
      "",
      "",
    ]);
  });

  test("disconnect invalidates pending results and cancels debounce work", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("pending");
    state.controller.leave();
    jest.advanceTimersByTime(500);
    state.requests[0].request.resolve(success("late"));
    await settle();
    expect(state.requests).toHaveLength(1);
    expect(state.outcomes).toEqual([]);
  });

  test("retries a recoverable failure immediately on explicit request", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.requests[0].request.resolve(success("initial"));
    await settle();
    state.controller.setQuery("retry me");
    jest.advanceTimersByTime(250);
    state.requests[1].request.resolve({
      kind: "failure",
      code: "timeout",
    });
    await settle();
    state.controller.retry();
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "retry me",
      "retry me",
    ]);
  });

  test("does not render a late result after leaving and reopening the view", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.leave();
    state.controller.enter();
    expect(state.requests).toHaveLength(1);
    state.requests[0].request.resolve(success("old lifecycle"));
    await settle();
    expect(state.outcomes).toEqual([]);
    expect(state.requests).toHaveLength(2);
    expect(state.requests[1].query).toBe("");
  });
});
