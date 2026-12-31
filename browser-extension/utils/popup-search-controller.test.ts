// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { afterEach, describe, expect, jest, test } from "bun:test";
import type { SearchResult } from "./browser-protocol.ts";
import { PopupSearchController } from "./popup-search-controller.ts";
import type { SearchOutcome } from "./session.ts";

// PendingSearch records a query until the test supplies its outcome.
type PendingSearch = {
  query: string;
  vaultID?: string;
  request: PromiseWithResolvers<SearchOutcome>;
};

// requestAt fails immediately if the controller skipped an expected search.
function requestAt(requests: PendingSearch[], index: number) {
  const pending = requests[index];
  if (!pending) throw new Error(`missing search at index ${index}`);
  return pending.request;
}

// success labels a response so tests can distinguish successive searches.
function success(title: string) {
  return {
    kind: "success" as const,
    result: {
      vaults: [],
      logins: [],
      theme: "system",
      truncated: false,
      title,
    } satisfies SearchResult & {
      title: string;
    },
  };
}

// setup records controller activity and lets tests complete searches in order.
function setup() {
  const requests: PendingSearch[] = [];
  const outcomes: {
    outcome: SearchOutcome;
    current: boolean;
  }[] = [];
  const failures: boolean[] = [];
  const searching: string[] = [];
  const controller = new PopupSearchController(
    (query, vaultID) => {
      const request = Promise.withResolvers<SearchOutcome>();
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

// settle lets the controller process a completed search.
async function settle() {
  await Promise.resolve();
  await Promise.resolve();
}

afterEach(() => {
  jest.useRealTimers();
});

describe("popup search concurrency", () => {
  test.each([
    [
      "missing",
      [],
    ],
    [
      "locked",
      [
        {
          id: "b",
          name: "Work",
          icon: "paw",
          color: "none",
          locked: true,
        },
      ],
    ],
  ] satisfies [
    string,
    SearchResult["vaults"],
  ][])(
    "ignores stale responses and retries across all vaults when the selection is %s",
    async (_availability, vaults) => {
      const state = setup();
      const { controller, requests, outcomes } = state;
      controller.enter();
      controller.setQuery("mail");
      controller.selectVault("a");
      requestAt(requests, 0).resolve(success("old"));
      await settle();
      expect(requests[1]).toMatchObject({
        query: "mail",
        vaultID: "a",
      });
      controller.selectVault("b");
      requestAt(requests, 1).resolve(success("stale"));
      await settle();
      expect(requests[2]).toMatchObject({
        query: "mail",
        vaultID: "b",
      });
      requestAt(requests, 2).resolve({
        kind: "success",
        result: {
          ...success("unavailable").result,
          vaults,
        },
      });
      await settle();
      expect(controller.selectedVault).toBe("");
      expect(requests[3]).toMatchObject({
        query: "mail",
        vaultID: "",
      });
      expect(outcomes).toHaveLength(0);
      requestAt(requests, 3).resolve(success("all"));
      await settle();
      expect(outcomes).toHaveLength(1);
      controller.selectVault("a");
      controller.leave();
      expect(controller.selectedVault).toBe("");
    },
  );

  test("retains a selected vault when it is the only one available", async () => {
    const { controller, requests } = setup();
    const available = {
      id: "a",
      name: "Personal",
      icon: "paw",
      color: "none",
      locked: false,
    } as const;
    controller.enter();
    requestAt(requests, 0).resolve(success("initial"));
    await settle();
    controller.selectVault(available.id);
    for (const [index, locked] of [
      true,
      false,
    ].entries()) {
      requestAt(requests, index + 1).resolve({
        kind: "success",
        result: {
          ...success("single").result,
          vaults: [
            available,
            ...(locked
              ? [
                  {
                    ...available,
                    id: "b",
                    locked: true,
                  },
                ]
              : []),
          ],
        },
      });
      await settle();
      expect(controller.selectedVault).toBe(available.id);
      controller.retry();
      expect(requests[index + 2]?.vaultID).toBe(available.id);
    }
  });

  test("starts an immediate empty search when entering each authorized view", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
    ]);
    requestAt(state.requests, 0).resolve(success("initial"));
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
    requestAt(state.requests, 0).resolve(success("initial"));
    await settle();
    state.controller.setQuery("paw");
    jest.advanceTimersByTime(249);
    expect(state.requests).toHaveLength(1);
    jest.advanceTimersByTime(1);
    expect(state.requests.map(({ query }) => query)).toEqual([
      "",
      "paw",
    ]);
    requestAt(state.requests, 1).resolve(success("text"));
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
    requestAt(state.requests, 0).resolve(success("stale"));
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
    requestAt(state.requests, 0).resolve(success("obsolete"));
    await settle();
    state.controller.setQuery("newest");
    jest.advanceTimersByTime(250);
    requestAt(state.requests, 1).resolve({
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
    requestAt(state.requests, 0).resolve({
      kind: "unavailable",
      state: {
        status: "disconnected",
      },
    });
    await settle();
    expect(state.outcomes).toHaveLength(1);
    expect(state.outcomes[0]?.outcome.kind).toBe("unavailable");
    expect(state.outcomes[0]?.current).toBe(false);
  });

  test("processes a superseded outcome from an obsolete query", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    state.controller.setQuery("latest");
    jest.advanceTimersByTime(250);
    requestAt(state.requests, 0).resolve({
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
    const requests: PendingSearch[] = [];
    const controller = new PopupSearchController(
      (query) => {
        const request = Promise.withResolvers<SearchOutcome>();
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
    requestAt(requests, 0).resolve({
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
    requestAt(state.requests, 0).resolve(success("late"));
    await settle();
    expect(state.requests).toHaveLength(1);
    expect(state.outcomes).toEqual([]);
  });

  test("retries a recoverable failure immediately on explicit request", async () => {
    jest.useFakeTimers();
    const state = setup();
    state.controller.enter();
    requestAt(state.requests, 0).resolve(success("initial"));
    await settle();
    state.controller.setQuery("retry me");
    jest.advanceTimersByTime(250);
    requestAt(state.requests, 1).resolve({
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
    requestAt(state.requests, 0).resolve(success("old lifecycle"));
    await settle();
    expect(state.outcomes).toEqual([]);
    expect(state.requests).toHaveLength(2);
    expect(state.requests[1]?.query).toBe("");
  });
});
