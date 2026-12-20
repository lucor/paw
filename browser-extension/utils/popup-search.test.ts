// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, test } from "bun:test";
import type {
  LoginSummary,
  SearchResult,
  SearchVault,
} from "./browser-protocol.ts";
import {
  extractPageOrigin,
  faviconDataURL,
  groupSearchResults,
  isPopupSearchOutcome,
  navigableWebsites,
  searchEmptyMessage,
  searchFailureMessage,
  searchTheme,
  vaultPresentation,
} from "./popup-search.ts";

// login builds a summary with optional field overrides.
const login = (
  title: string,
  matches_origin: boolean,
  extra: Partial<LoginSummary> = {},
): LoginSummary => ({
  vault_id: "private-vault-id",
  item_id: "private-item-id",
  title,
  urls: [],
  matches_origin,
  has_totp: false,
  ...extra,
});

// result builds a search result for the supplied logins.
const result = (
  logins: LoginSummary[] = [],
  extra: Partial<SearchResult> = {},
): SearchResult => ({
  vaults: [
    {
      id: "private-vault-id",
      name: "Personal",
      icon: "paw",
      color: "none",
    },
  ],
  logins,
  has_locked_vaults: false,
  theme: "system",
  truncated: false,
  ...extra,
});

describe("popup search presentation", () => {
  test("shows a single header or a selector and only annotates rows across vaults", () => {
    const [first] = result().vaults;
    if (!first) throw new Error("missing fixture vault");
    const second: SearchVault = {
      ...first,
      id: "second",
      name: "Work and shared infrastructure accounts for engineering",
      icon: "house",
    };
    const single = vaultPresentation(
      [
        first,
      ],
      "",
    );
    expect(single.header).toEqual(first);
    expect(single.options).toHaveLength(0);
    expect(single.rows.size).toBe(0);
    const both = [
      first,
      second,
    ];
    const all = vaultPresentation(both, "");
    expect(all.header).toEqual({
      id: "",
      name: "All vaults",
      icon: "vault",
      color: "none",
    });
    if (!all.header) throw new Error("missing vault header");
    expect(all.options).toEqual([
      all.header,
      ...both,
    ]);
    expect(all.rows.get(first.id)).toEqual(first);
    expect(all.rows.get(second.id)).toEqual(second);
    const groups = groupSearchResults(
      result(
        [
          login("Shared", true),
          login("Shared", false, {
            vault_id: second.id,
          }),
        ],
        {
          vaults: both,
        },
      ),
      "https://site.test",
    );
    expect(
      groups.map((group) => {
        const [item] = group.logins;
        if (!item) throw new Error("empty login group");
        return all.rows.get(item.vault_id);
      }),
    ).toEqual(both);
    const filtered = vaultPresentation(both, second.id);
    expect(filtered.header).toEqual(second);
    expect(filtered.options).toEqual(all.options);
    expect(filtered.rows.size).toBe(0);
    expect(vaultPresentation([], "").header).toBeUndefined();
    expect(vaultPresentation(both, "unavailable")).toEqual(all);
    expect(
      vaultPresentation(
        [
          first,
        ],
        second.id,
      ),
    ).toEqual(single);
  });

  test("filters navigable websites and preserves valid destinations in order", () => {
    const destinations = [
      "https://example.com/path?query=value#section",
      "http://example.test:8080/local/path?q=1#top",
      "https://localhost:8443/dev",
      "http:example.test/unchanged-path",
    ];
    expect(navigableWebsites(destinations)).toEqual(destinations);
    expect(navigableWebsites([])).toEqual([]);
    expect(
      navigableWebsites([
        "/relative/path",
        "example.com",
        "https://",
        "http://[invalid",
        "javascript:alert(1)",
        "data:text/html,hello",
        "file:///tmp/page",
        "chrome://settings",
        "https://user:password@example.com/private",
      ]),
    ).toEqual([]);
    expect(
      navigableWebsites([
        "https://first.example/path",
        "javascript:alert(1)",
        "http://second.example:8080/path?q=2#fragment",
      ]),
    ).toEqual([
      "https://first.example/path",
      "http://second.example:8080/path?q=2#fragment",
    ]);
  });

  test("extracts only HTTPS origins and strips credentials and URL details", () => {
    expect(
      extractPageOrigin(
        "https://person:secret@example.com:8443/path?q=private#fragment",
      ),
    ).toBe("https://example.com:8443");
    expect(extractPageOrigin(undefined)).toBeUndefined();
    expect(extractPageOrigin("not a url")).toBeUndefined();
    expect(extractPageOrigin("http://example.com/path")).toBeUndefined();
    expect(extractPageOrigin("file:///private/page")).toBeUndefined();
    expect(extractPageOrigin("chrome://settings")).toBeUndefined();
  });

  test("groups contextual matches without changing Paw order", () => {
    const matches = login("First match", true);
    const other = login("Other", false);
    const lastMatch = login("Last match", true);
    expect(
      groupSearchResults(
        result([
          matches,
          other,
          lastMatch,
        ]),
        "https://site.test",
      ),
    ).toEqual([
      {
        heading: "For this website",
        logins: [
          matches,
          lastMatch,
        ],
      },
      {
        heading: "Other logins",
        logins: [
          other,
        ],
      },
    ]);
    expect(
      groupSearchResults(
        result([
          other,
        ]),
        "https://site.test",
      ),
    ).toEqual([
      {
        logins: [
          other,
        ],
      },
    ]);
    expect(
      groupSearchResults(
        result([
          matches,
          other,
        ]),
        undefined,
      ),
    ).toEqual([
      {
        logins: [
          matches,
          other,
        ],
      },
    ]);
    expect(groupSearchResults(result(), "https://site.test")).toEqual([]);
  });

  test("selects favicon MIME types and uses fallback when data is absent", () => {
    expect(faviconDataURL(undefined)).toBeUndefined();
    expect(
      faviconDataURL({
        format: "png",
        data: "YWJj",
      }),
    ).toBe("data:image/png;base64,YWJj");
    expect(
      faviconDataURL({
        format: "svg",
        data: "PHN2Zz4=",
      }),
    ).toBe("data:image/svg+xml;base64,PHN2Zz4=");
  });

  test("presents empty results and independent locked and truncated notices", () => {
    const emptyWithNotices = result([], {
      has_locked_vaults: true,
      truncated: true,
    });
    expect(searchEmptyMessage("", emptyWithNotices)).toBe(
      "No logins available.",
    );
    expect(searchEmptyMessage("needle", emptyWithNotices)).toBe(
      "No matching logins.",
    );
    expect(emptyWithNotices.has_locked_vaults).toBe(true);
    expect(emptyWithNotices.truncated).toBe(true);
    expect(
      searchEmptyMessage(
        "needle",
        result([
          login("Match", false),
        ]),
      ),
    ).toBe(undefined);
  });

  test("uses Paw theme preferences with a system fallback", () => {
    expect(searchTheme("light")).toBe("light");
    expect(searchTheme("dark")).toBe("dark");
    expect(searchTheme("system")).toBe("system");
    expect(searchTheme("")).toBe("system");
    expect(searchTheme("future-theme")).toBe("system");
  });

  test("validates search outcomes before display", () => {
    expect(
      isPopupSearchOutcome({
        kind: "success",
        result: result(),
      }),
    ).toBe(true);
    expect(
      isPopupSearchOutcome({
        kind: "unavailable",
        state: {
          status: "disconnected",
        },
      }),
    ).toBe(true);
    expect(
      isPopupSearchOutcome({
        kind: "failure",
        code: "request_in_progress",
      }),
    ).toBe(true);
    expect(
      isPopupSearchOutcome({
        kind: "superseded",
      }),
    ).toBe(true);
    for (const malformed of [
      undefined,
      null,
      {
        kind: "success",
        result: {
          logins: [
            {
              password: "secret",
            },
          ],
        },
      },
      {
        kind: "success",
        result: result(),
        extra: true,
      },
      {
        kind: "unavailable",
        state: {
          status: "unknown",
        },
      },
      {
        kind: "failure",
        code: "private-backend-detail",
      },
      {
        kind: "superseded",
        extra: true,
      },
    ]) {
      expect(isPopupSearchOutcome(malformed)).toBe(false);
    }
  });

  test("maps common recoverable failures to safe copy", () => {
    expect(searchFailureMessage("request_in_progress")).toContain("busy");
    expect(searchFailureMessage("request_timeout")).toContain("in time");
    expect(searchFailureMessage("invalid_request")).toContain("process");
    expect(searchFailureMessage("response_too_large")).toContain("Refine");
    expect(searchFailureMessage("unknown")).not.toContain("unknown");
  });
});
