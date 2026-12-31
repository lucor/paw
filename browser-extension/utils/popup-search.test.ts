// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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
  newLoginRequest,
  searchBadges,
  searchFailureMessage,
  searchStatusMessage,
  searchTheme,
  vaultPresentation,
} from "./popup-search.ts";
import { isRequestFailure, isSessionMessage } from "./session-messages.ts";

// checkDraftDefaults verifies that invalid optional titles never discard the origin.
test("new login defaults require an origin and a valid title", function checkDraftDefaults() {
  const origin = "https://example.org";
  for (const title of [
    undefined,
    "  ",
    "x".repeat(4096),
  ]) {
    expect(newLoginRequest("v", origin, title).params).toEqual({
      vault_id: "v",
      url: origin,
    });
  }
  expect(newLoginRequest("v", undefined, "Private").params).toEqual({
    vault_id: "v",
  });
});

test("shared validators reject unsupported prototypes and malformed failures", () => {
  expect(
    isSessionMessage(
      Object.assign(Object.create(null), {
        type: "session.status",
      }),
    ),
  ).toBe(true);
  expect(
    isSessionMessage(
      Object.assign(new Date(), {
        type: "session.status",
      }),
    ),
  ).toBe(false);
  expect(
    isRequestFailure({
      kind: "failure",
      code: "timeout",
    }),
  ).toBe(true);
  expect(
    isRequestFailure({
      kind: "failure",
      code: "login_unavailable",
    }),
  ).toBe(true);
  expect(
    isRequestFailure({
      kind: "failure",
      code: "unknown",
    }),
  ).toBe(false);
  expect(
    isRequestFailure({
      kind: "failure",
      code: "timeout",
      extra: true,
    }),
  ).toBe(false);
  expect(
    isPopupSearchOutcome(
      Object.assign(new Date(), {
        kind: "failure",
        code: "timeout",
      }),
    ),
  ).toBe(false);
});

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
      locked: false,
    },
  ],
  logins,
  theme: "system",
  truncated: false,
  ...extra,
});

describe("popup search presentation", () => {
  test("counts only locked catalog entries outside individual vaults", () => {
    const catalog = result().vaults;
    const [personal] = catalog;
    if (!personal) throw new Error("missing fixture vault");
    const work = {
      ...personal,
      id: "work",
      locked: true,
    };
    const mixed = result([], {
      vaults: [
        personal,
        work,
      ],
    });
    expect(searchBadges(mixed, "").locked).toEqual({
      label: "1 locked",
      title: "1 vault is locked. Unlock it in Paw to access its logins.",
    });
    expect(searchBadges(mixed, personal.id).locked).toBeUndefined();
    mixed.vaults.push({
      ...work,
      id: "shared",
    });
    expect(searchBadges(mixed, "").locked).toEqual({
      label: "2 locked",
      title: "2 vaults are locked. Unlock them in Paw to access their logins.",
    });
    expect(
      searchBadges(
        result([], {
          vaults: [
            work,
          ],
        }),
        "",
      ).locked,
    ).toBeUndefined();
  });

  test("labels a truncated prefix without assuming a total or a fixed limit", () => {
    for (const count of [
      0,
      1,
      42,
      100,
    ]) {
      const response = result(
        Array.from(
          {
            length: count,
          },
          (_, i) => login(String(i), false),
        ),
      );
      expect(searchBadges(response, "").truncated).toBeUndefined();
      response.truncated = true;
      const badge = searchBadges(response, "work").truncated;
      expect(badge?.label).toBe(count ? `${count}+ results` : "More results");
      expect(badge?.title).toBe(
        count === 0
          ? "More results are available. Refine your search."
          : count === 1
            ? "Showing the first 1 login. Refine your search."
            : `Showing the first ${count} logins. Refine your search.`,
      );
    }
  });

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
      locked: false,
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
    const lockedFirst = {
      ...first,
      id: "locked-first",
      locked: true,
    };
    const lockedSecond = {
      ...second,
      id: "locked-second",
      locked: true,
    };
    const withLocked = [
      lockedFirst,
      first,
      lockedSecond,
      second,
    ];
    for (const [selection, expected] of [
      [
        "",
        all,
      ],
      [
        second.id,
        filtered,
      ],
    ] as const) {
      expect(vaultPresentation(withLocked, selection)).toEqual({
        ...expected,
        options: [
          all.header,
          ...both,
          lockedFirst,
          lockedSecond,
        ],
      });
    }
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

  test("prompts for a choice only with multiple unfiltered website matches", () => {
    const origin = "https://site.test";
    const multiple = result(
      [
        login("First", true),
        login("Second", true),
      ],
      {
        truncated: true,
      },
    );
    expect(searchStatusMessage("", multiple, origin)).toBe(
      "Multiple logins found. Choose one.",
    );
    expect(searchStatusMessage("first", multiple, origin)).toBeUndefined();
    expect(searchStatusMessage("", multiple, origin, "v")).toBeUndefined();
    expect(searchStatusMessage("", multiple)).toBeUndefined();
  });

  test("keeps menu order and selects by ID when vault names match", () => {
    const [first] = result().vaults;
    if (!first) throw new Error("missing fixture vault");
    const second = {
      ...first,
      id: "second",
    };
    const locked = {
      ...first,
      id: "locked",
      locked: true,
    };
    const menu = vaultPresentation(
      [
        locked,
        first,
        second,
      ],
      second.id,
    );
    expect(menu.options.map((vault) => vault.id)).toEqual([
      "",
      first.id,
      second.id,
      locked.id,
    ]);
    expect(menu.header).toBe(second);
  });

  test("includes locked vaults in the selector and only selects unlocked vaults", () => {
    const { vaults } = result();
    const [available] = vaults;
    if (!available) throw new Error("missing fixture vault");
    const locked = {
      ...available,
      id: "locked",
      name: "Work",
      icon: "house" as const,
      locked: true,
    };
    const catalog = [
      available,
      locked,
    ];
    const all = vaultPresentation(catalog, "");
    if (!all.header) throw new Error("missing vault header");
    expect(all.header.name).toBe("All vaults");
    expect(all.options).toEqual([
      all.header,
      available,
      locked,
    ]);
    expect(all.rows.size).toBe(0);
    const selected = vaultPresentation(catalog, available.id);
    expect(selected.header).toEqual(available);
    expect(selected.options).toEqual(all.options);
    expect(vaultPresentation(vaults, available.id).options).toEqual([]);
    expect(vaultPresentation(catalog, locked.id)).toEqual(all);

    const lockedOnly = vaultPresentation(
      [
        locked,
      ],
      "",
    );
    expect(lockedOnly.header).toEqual(locked);
    expect(lockedOnly.options).toEqual([]);
    expect(lockedOnly.rows.size).toBe(0);

    const allLocked = vaultPresentation(
      [
        {
          ...available,
          locked: true,
        },
        locked,
      ],
      available.id,
    );
    expect(allLocked.header).toEqual(all.header);
    expect(allLocked.options.slice(1).map((vault) => vault.locked)).toEqual([
      true,
      true,
    ]);
    expect(allLocked.rows.size).toBe(0);
  });

  test("filters navigable websites and preserves valid destinations in order", () => {
    const destinations = [
      "HTTPS://Example.COM:443/path?query=value#section",
      "https://localhost:8443/dev",
    ];
    expect(navigableWebsites(destinations)).toEqual(destinations);
    expect(navigableWebsites([])).toEqual([]);
    expect(
      navigableWebsites([
        "/relative/path",
        "example.com",
        "https://",
        "https://[invalid",
        "http://[invalid",
        "http://localhost:8080/login",
        "http://example.test:8080/local/path?q=1#top",
        "http:example.test/unchanged-path",
        "javascript:alert(1)",
        "data:text/html,hello",
        "file:///tmp/page",
        "chrome://settings",
        "https://user@example.com/private",
        "https://:password@example.com/private",
        "https://user:password@example.com/private",
      ]),
    ).toEqual([]);
    expect(
      navigableWebsites([
        "https://first.example/path",
        "javascript:alert(1)",
        "http://localhost:8080/login",
        "https://second.example:8443/path?q=2#fragment",
      ]),
    ).toEqual([
      "https://first.example/path",
      "https://second.example:8443/path?q=2#fragment",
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

  test("reports a complete empty website group only for unfiltered HTTPS searches", () => {
    const origin = "https://site.test";
    const message = "No available login for this website.";
    const unrelated = result([
      login("Other", false),
    ]);
    expect(searchStatusMessage("", result(), origin)).toBe(message);
    expect(searchStatusMessage("", unrelated, origin)).toBe(message);
    expect(
      searchStatusMessage(
        "",
        {
          ...unrelated,
          truncated: true,
        },
        origin,
      ),
    ).toBe(message);
    expect(
      searchStatusMessage(
        "",
        result([], {
          truncated: true,
        }),
        origin,
      ),
    ).toBeUndefined();
    expect(
      searchStatusMessage(
        "",
        result([
          login("Match", true),
        ]),
        origin,
      ),
    ).toBeUndefined();
    expect(
      searchStatusMessage("", unrelated, extractPageOrigin("http://site.test")),
    ).toBeUndefined();
    expect(searchStatusMessage("other", unrelated, origin)).toBeUndefined();
    expect(
      searchStatusMessage("", unrelated, origin, "private-vault-id"),
    ).toBeUndefined();
    expect(searchStatusMessage("other", result(), origin)).toBe(
      "No matching logins.",
    );
    expect(searchStatusMessage("", result(), origin, "private-vault-id")).toBe(
      "No logins available.",
    );
  });

  test("explains how to unlock the sole locked vault even with a search query", () => {
    const locked = result([], {
      vaults: result().vaults.map((vault) => ({
        ...vault,
        locked: true,
      })),
    });
    expect(searchStatusMessage("", locked)).toBe(
      "This vault is locked. Unlock it in Paw.",
    );
    expect(searchStatusMessage("", locked, "https://site.test")).toBe(
      "This vault is locked. Unlock it in Paw.",
    );
    expect(searchStatusMessage("needle", locked)).toBe(
      "This vault is locked. Unlock it in Paw.",
    );
  });

  test("presents empty results with a mixed vault catalog and truncated results", () => {
    const emptyWithNotices = result([], {
      vaults: [
        ...result().vaults,
        {
          id: "work",
          name: "Work",
          icon: "house",
          color: "none",
          locked: true,
        },
      ],
      truncated: true,
    });
    expect(searchStatusMessage("", emptyWithNotices)).toBe(
      "No logins available.",
    );
    expect(searchStatusMessage("needle", emptyWithNotices)).toBe(
      "No matching logins.",
    );
    expect(emptyWithNotices.vaults.some((vault) => vault.locked)).toBe(true);
    expect(emptyWithNotices.truncated).toBe(true);
    expect(
      searchStatusMessage(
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
    expect(searchFailureMessage("request_in_progress")).toBe(
      "Another action is in progress. Try again.",
    );
    expect(searchFailureMessage("application_busy")).toBe(
      "Paw is busy. Try again.",
    );
    expect(searchFailureMessage("request_timeout")).toContain("in time");
    expect(searchFailureMessage("invalid_request")).toContain("process");
    expect(searchFailureMessage("response_too_large")).toContain("Refine");
    expect(searchFailureMessage("unknown")).not.toContain("unknown");
  });
});
