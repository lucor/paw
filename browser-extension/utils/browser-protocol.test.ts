// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { describe, expect, test } from "bun:test";
import {
  ACTION_AUTHORIZE,
  ACTION_LOGIN_GET,
  ACTION_LOGIN_SEARCH,
  ACTION_LOGIN_VIEW,
  ACTION_VAULT_OPEN,
  type AuthorizeRequest,
  type CopyRequest,
  decodeResponse,
  type FillRequest,
  type LoginSummary,
  type LoginViewRequest,
  MAX_FAVICON_SIZE,
  MAX_LOGIN_RESULTS,
  MAX_REQUEST_SIZE,
  PROTOCOL_ERROR_CODES,
  type SearchRequest,
  type VaultOpenRequest,
  validateOutgoingRequest,
  validateRequest,
} from "./browser-protocol.ts";

// checkNewLogin verifies draft defaults, field isolation and encoded size.
test("login.new accepts only a vault and optional page defaults", function checkNewLogin() {
  const action = "login.new";
  const target = {
    vault_id: "v",
  };
  for (const params of [
    target,
    {
      ...target,
      title: "Sign in",
      url: "https://example.org:8443",
    },
  ]) {
    expect(
      validateOutgoingRequest({
        action,
        params,
      }),
    ).toBe(true);
  }
  for (const params of [
    {},
    {
      vault_id: 1,
    },
    {
      vault_id: "",
    },
    {
      ...target,
      title: null,
    },
    {
      ...target,
      title: " ",
    },
    {
      ...target,
      url: false,
    },
    {
      ...target,
      url: "https://example.org/",
    },
    {
      ...target,
      url: "http://example.org",
    },
    {
      ...target,
      item_id: "i",
    },
    {
      ...target,
      title: "é".repeat(MAX_REQUEST_SIZE / 2),
    },
  ]) {
    expect(
      validateOutgoingRequest({
        action,
        params,
      }),
    ).toBe(false);
  }
});

// checkWebsite verifies the origin-only request and credential-free reply.
test("login.add_website requires IDs and an HTTPS origin", function checkWebsite() {
  const request = {
    action: "login.add_website",
    params: {
      vault_id: "v",
      item_id: "i",
      url: "https://[::ffff:c000:201]:8443",
    },
  } as const;
  expect(validateOutgoingRequest(request)).toBe(true);
  for (const url of [
    "",
    "http://x",
    "https://user@x",
    "https://x/",
    "https://x/path",
    "https://x?",
    "https://x#",
    "https://x:65536",
  ]) {
    expect(
      validateRequest({
        ...request,
        params: {
          ...request.params,
          url,
        },
      }),
    ).toBe(false);
  }
  for (const params of [
    {
      vault_id: "v",
      item_id: "i",
    },
    {
      vault_id: "v",
      url: request.params.url,
    },
    {
      item_id: "i",
      url: request.params.url,
    },
    {
      ...request.params,
      extra: true,
    },
  ]) {
    expect(
      validateRequest({
        ...request,
        params,
      }),
    ).toBe(false);
  }
  const success = {
    result: {
      opened: true as const,
    },
  };
  expect(decodeResponse(request, success)).toEqual(success);
  expect(() =>
    decodeResponse(request, {
      result: {
        opened: true,
        password: "secret",
      },
    }),
  ).toThrow();
});

// checkLoginView verifies the ID-only request and credential-free response.
test("login.view accepts only saved IDs and navigation success", function checkLoginView() {
  const request: LoginViewRequest = {
    action: ACTION_LOGIN_VIEW,
    params: {
      vault_id: "v",
      item_id: "i",
    },
  };
  expect(validateOutgoingRequest(request)).toBe(true);
  for (const params of [
    null,
    {
      vault_id: "v",
    },
    {
      item_id: "i",
    },
    {
      ...request.params,
      item_id: "",
    },
    {
      ...request.params,
      vault_id: "",
    },
    {
      ...request.params,
      item_id: 1,
    },
    {
      ...request.params,
      url: "https://example.org",
    },
    {
      ...request.params,
      fields: [],
    },
  ]) {
    expect(
      validateOutgoingRequest({
        ...request,
        params,
      }),
    ).toBe(false);
  }
  const success = {
    result: {
      opened: true as const,
    },
  };
  expect(decodeResponse(request, success)).toEqual(success);
  for (const result of [
    {
      opened: false,
    },
    {
      authorized: true,
    },
    {
      username: "secret",
    },
    {
      opened: true,
      password: "extra",
    },
  ]) {
    expect(() =>
      decodeResponse(request, {
        result,
      }),
    ).toThrow();
  }
});

test("vault.open accepts only a vault ID and an explicit navigation success", () => {
  const request: VaultOpenRequest = {
    action: ACTION_VAULT_OPEN,
    params: {
      vault_id: "target",
    },
  };
  expect(validateOutgoingRequest(request)).toBe(true);
  for (const params of [
    {},
    {
      vault_id: "",
    },
    {
      vault_id: null,
    },
    {
      vault_id: 1,
    },
    {
      vault_id: "target",
      password: "extra",
    },
  ]) {
    expect(
      validateOutgoingRequest({
        ...request,
        params,
      }),
    ).toBe(false);
  }
  const success = {
    result: {
      opened: true as const,
    },
  };
  expect(decodeResponse(request, success)).toEqual(success);
  expect(() => decodeResponse(authorize, success)).toThrow();
  for (const result of [
    {},
    {
      opened: false,
    },
    {
      opened: "true",
    },
    {
      authorized: true,
    },
    {
      opened: true,
      password: "extra",
    },
  ]) {
    expect(() =>
      decodeResponse(request, {
        result,
      }),
    ).toThrow();
  }
});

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
    vault_id: "opaque:vault",
    item_id: "opaque/item",
    mode: "copy",
    fields: [
      "password",
    ],
  },
};
// fill requests all three supported fields for one URL.
const fill: FillRequest = {
  action: ACTION_LOGIN_GET,
  params: {
    vault_id: "vault",
    item_id: "item",
    mode: "fill",
    url: "https://example.test/",
    fields: [
      "username",
      "password",
      "totp",
    ],
  },
};

// searchResult builds a response fixture with valid or malformed login entries.
function searchResult<T = LoginSummary>(logins: T[] = []) {
  return {
    vaults: [
      {
        id: "v",
        name: "Personal",
        icon: "paw" as const,
        color: "none" as const,
        locked: false,
      },
      {
        id: "vault",
        name: "Personal",
        icon: "paw" as const,
        color: "none" as const,
        locked: false,
      },
    ],
    logins,
    theme: "future-theme",
    truncated: false,
  };
}

describe("outgoing browser protocol", () => {
  test("accepts only nonempty vault filters and consistent complete catalogs", () => {
    const selected = {
      ...search,
      params: {
        vault_id: "v",
      },
    };
    expect(validateRequest(selected)).toBe(true);
    for (const vault_id of [
      "",
      null,
      2,
    ]) {
      expect(
        validateRequest({
          ...search,
          params: {
            vault_id,
          },
        }),
      ).toBe(false);
    }
    const result = searchResult();
    const [vault] = result.vaults;
    expect(
      decodeResponse(selected, {
        result,
      }),
    ).toEqual({
      result,
    });
    for (const vaults of [
      undefined,
      null,
      [
        vault,
        vault,
      ],
      [
        {
          ...vault,
          id: "",
        },
      ],
      [
        {
          ...vault,
          icon: "../paw",
        },
      ],
      [
        {
          ...vault,
          color: "toString",
        },
      ],
      [
        {
          ...vault,
          extra: true,
        },
      ],
      [
        {
          ...vault,
          locked: undefined,
        },
      ],
      [
        {
          ...vault,
          locked: null,
        },
      ],
      [
        {
          ...vault,
          name: "é".repeat(262144),
        },
      ],
    ]) {
      expect(() =>
        decodeResponse(search, {
          result: {
            ...result,
            vaults,
          },
        }),
      ).toThrow();
    }
    const login = {
      vault_id: "v",
      item_id: "i",
      title: "Mail",
      urls: [],
      matches_origin: false,
      has_totp: false,
    };
    for (const invalid of [
      {
        ...login,
        vault_id: "absent",
      },
      {
        ...login,
        vault_name: "Personal",
      },
    ]) {
      expect(() =>
        decodeResponse(search, {
          result: searchResult([
            invalid,
          ]),
        }),
      ).toThrow();
    }
    if (!vault) throw new Error("missing fixture vault");
    const selectedResult = {
      ...result,
      vaults: [
        ...result.vaults,
        {
          ...vault,
          id: "locked",
          locked: true,
        },
      ],
      logins: [
        login,
      ],
    };
    expect(
      decodeResponse(selected, {
        result: selectedResult,
      }),
    ).toEqual({
      result: selectedResult,
    });
    const lockedCatalog = {
      ...result,
      vaults: [
        {
          ...vault,
          locked: true,
        },
      ],
    };
    expect(
      decodeResponse(search, {
        result: lockedCatalog,
      }),
    ).toEqual({
      result: lockedCatalog,
    });
    expect(() =>
      decodeResponse(search, {
        result: {
          ...lockedCatalog,
          logins: [
            login,
          ],
        },
      }),
    ).toThrow();
    const otherLogin = {
      ...login,
      item_id: "j",
      vault_id: "vault",
    };
    const mixedResult = searchResult([
      login,
      otherLogin,
    ]);
    expect(
      decodeResponse(search, {
        result: mixedResult,
      }),
    ).toEqual({
      result: mixedResult,
    });
    for (const result of [
      searchResult([
        otherLogin,
      ]),
      mixedResult,
    ]) {
      expect(() =>
        decodeResponse(selected, {
          result,
        }),
      ).toThrow();
    }
  });
  test("accepts authorization, search, copy, and fill requests", () => {
    for (const request of [
      authorize,
      search,
      copy,
      fill,
    ]) {
      expect(validateOutgoingRequest(request)).toBe(true);
    }
  });

  test("accepts empty and optional search strings", () => {
    expect(
      validateRequest({
        action: ACTION_LOGIN_SEARCH,
        params: {
          query: "",
          url: "",
        },
      }),
    ).toBe(true);
    expect(
      validateRequest({
        action: ACTION_LOGIN_SEARCH,
        params: {
          query: "páw",
        },
      }),
    ).toBe(true);
  });

  test("accepts null-prototype request objects", () => {
    const request = Object.create(null);
    request.action = ACTION_AUTHORIZE;
    request.params = Object.create(null);
    expect(validateRequest(request)).toBe(true);
  });

  test("rejects malformed actions, parameters, properties, and credential selections", () => {
    const invalid = [
      null,
      [],
      {
        action: "future.action",
        params: {},
      },
      {
        action: ACTION_AUTHORIZE,
        params: {
          extra: true,
        },
      },
      {
        action: ACTION_LOGIN_SEARCH,
        params: {
          query: null,
        },
      },
      {
        action: ACTION_LOGIN_SEARCH,
        params: new Date(),
      },
      {
        action: ACTION_LOGIN_SEARCH,
        params: new Map(),
      },
      {
        ...authorize,
        id: "removed",
      },
      {
        action: ACTION_LOGIN_SEARCH,
        params: {},
        extra: true,
      },
      {
        ...copy,
        params: {
          ...copy.params,
          vault_id: "",
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          fields: [
            "other",
          ],
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          fields: [
            "password",
            "password",
          ],
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          fields: [
            "password",
            "username",
          ],
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          url: "",
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          url: "https://example.com",
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          url: null,
        },
      },
      {
        ...fill,
        params: {
          ...fill.params,
          item_id: "",
        },
      },
      {
        ...fill,
        params: {
          ...fill.params,
          url: "",
        },
      },
      {
        ...fill,
        params: {
          ...fill.params,
          fields: [],
        },
      },
      {
        ...fill,
        params: {
          ...fill.params,
          fields: [
            "totp",
            "totp",
          ],
        },
      },
      {
        ...copy,
        params: {
          ...copy.params,
          fields: Array(1),
        },
      },
    ];
    for (const request of invalid) {
      expect(validateOutgoingRequest(request)).toBe(false);
    }
  });

  test("enforces JSON UTF-8 byte limit without truncation", () => {
    const empty = {
      action: ACTION_LOGIN_SEARCH,
      params: {
        query: "",
      },
    };
    const overhead = new TextEncoder().encode(JSON.stringify(empty)).byteLength;
    const exact = {
      action: ACTION_LOGIN_SEARCH,
      params: {
        query: "x".repeat(MAX_REQUEST_SIZE - overhead),
      },
    };
    expect(validateOutgoingRequest(exact)).toBe(true);
    exact.params.query += "x";
    expect(validateOutgoingRequest(exact)).toBe(false);
    const multibyte = {
      action: ACTION_LOGIN_SEARCH,
      params: {
        query: "界".repeat(1400),
      },
    };
    expect(
      new TextEncoder().encode(JSON.stringify(multibyte)).byteLength,
    ).toBeGreaterThan(MAX_REQUEST_SIZE);
    expect(validateOutgoingRequest(multibyte)).toBe(false);
  });
});

describe("incoming browser protocol", () => {
  test("validates authorization results and rejects false or malformed values", () => {
    expect(
      decodeResponse(authorize, {
        result: {
          authorized: true,
        },
      }),
    ).toEqual({
      result: {
        authorized: true,
      },
    });
    for (const response of [
      {
        result: {
          authorized: false,
        },
      },
      {
        result: {},
      },
      {
        result: {
          authorized: "true",
        },
      },
    ]) {
      expect(() => decodeResponse(authorize, response)).toThrow(
        "invalid browser response",
      );
    }
  });

  test("preserves ordered summaries, empty URLs, optional values, and arbitrary theme strings", () => {
    const summary = {
      vault_id: "vault",
      item_id: "item",
      title: "Login",
      subtitle: "Work",
      urls: [],
      matches_origin: true,
      has_totp: true,
    };
    const { subtitle, ...summaryWithoutSubtitle } = summary;
    const result = searchResult([
      summary,
      {
        ...summaryWithoutSubtitle,
        item_id: "second",
      },
    ]);
    const decoded = decodeResponse(search, {
      result,
    });
    expect(decoded).toEqual({
      result,
    });
    expect(
      decodeResponse(search, {
        result: searchResult(),
      }),
    ).toEqual({
      result: searchResult(),
    });
  });

  test("rejects search credentials, malformed summaries, and more than 100 logins", () => {
    const summary = {
      vault_id: "v",
      item_id: "i",
      title: "T",
      urls: [],
      matches_origin: false,
      has_totp: false,
    };
    const decoded = decodeResponse(search, {
      result: searchResult(
        Array.from(
          {
            length: MAX_LOGIN_RESULTS,
          },
          (_, index) => ({
            ...summary,
            item_id: String(index),
          }),
        ),
      ),
    });
    if (!("result" in decoded && "logins" in decoded.result))
      throw new Error("missing search result");
    expect(decoded.result.logins).toHaveLength(MAX_LOGIN_RESULTS);
    for (const result of [
      searchResult([
        {
          ...summary,
          has_totp: undefined,
        },
      ]),
      searchResult([
        {
          ...summary,
          has_totp: 30,
        },
      ]),
      searchResult([
        {
          ...summary,
          totp: "123456",
        },
      ]),
      {
        ...searchResult([
          summary,
        ]),
        password: "secret",
      },
      searchResult([
        {
          ...summary,
          password: "secret",
        },
      ]),
      searchResult(Array(1)),
      searchResult([
        {
          ...summary,
          urls: Array(1),
        },
      ]),
      searchResult(
        Array.from(
          {
            length: MAX_LOGIN_RESULTS + 1,
          },
          (_, index) => ({
            ...summary,
            item_id: String(index),
          }),
        ),
      ),
      {
        ...searchResult(),
        unknown: true,
      },
    ]) {
      expect(() =>
        decodeResponse(search, {
          result,
        }),
      ).toThrow("invalid browser response");
    }
  });

  test("validates PNG and SVG favicon bytes and limits", () => {
    const summary = {
      vault_id: "v",
      item_id: "i",
      title: "T",
      urls: [],
      matches_origin: false,
      has_totp: false,
    };
    for (const format of [
      "png",
      "svg",
    ]) {
      expect(
        decodeResponse(search, {
          result: searchResult([
            {
              ...summary,
              favicon: {
                format,
                data: "aW1hZ2U=",
              },
            },
          ]),
        }),
      ).toBeTruthy();
    }
    expect(
      decodeResponse(search, {
        result: searchResult([
          {
            ...summary,
            favicon: {
              format: "png",
              data: btoa("x".repeat(MAX_FAVICON_SIZE)),
            },
          },
        ]),
      }),
    ).toBeTruthy();
    const cases = [
      {
        format: "png",
        data: "",
      },
      {
        format: "gif",
        data: "aW1hZ2U=",
      },
      {
        format: "svg",
        data: "%%%",
      },
      {
        format: "png",
        data: "aW1hZ2U",
      },
      {
        format: "png",
        data: "aW1h Z2U=",
      },
      {
        format: "png",
        data: "Zh==",
      },
      {
        format: "png",
        data: "aW1h=2U=",
      },
      {
        format: "png",
        data: btoa("x".repeat(MAX_FAVICON_SIZE + 1)),
      },
    ];
    for (const favicon of cases) {
      expect(() =>
        decodeResponse(search, {
          result: searchResult([
            {
              ...summary,
              favicon,
            },
          ]),
        }),
      ).toThrow("invalid browser response");
    }
  });

  test("preserves partial credentials exactly and rejects empty or unsolicited values", () => {
    const response = {
      result: {
        username: "  Jöhn\n",
        totp: "001234",
      },
    };
    expect(decodeResponse(fill, response)).toEqual(response);
    expect(
      decodeResponse(copy, {
        result: {
          password: "  pass 🔐\n",
        },
      }),
    ).toEqual({
      result: {
        password: "  pass 🔐\n",
      },
    });
    for (const result of [
      {},
      {
        password: "",
      },
      {
        username: "user",
      },
      {
        password: "x",
        username: "user",
      },
      {
        password: "x",
        extra: "y",
      },
    ]) {
      expect(() =>
        decodeResponse(copy, {
          result,
        }),
      ).toThrow("invalid browser response");
    }
  });

  test("accepts every stable protocol error code", () => {
    for (const code of PROTOCOL_ERROR_CODES) {
      expect(
        decodeResponse(authorize, {
          error: {
            code,
          },
        }),
      ).toEqual({
        error: {
          code,
        },
      });
    }
  });

  test("rejects invalid and mixed response envelopes and action mismatches", () => {
    const invalid = [
      null,
      [],
      {},
      {
        result: null,
      },
      {
        result: [],
      },
      {
        error: {
          code: "unknown",
        },
      },
      {
        error: {
          code: "invalid_request",
          message: "private",
        },
      },
      {
        result: {
          authorized: true,
        },
        error: {
          code: "invalid_request",
        },
      },
      {
        id: 1,
        result: {
          authorized: true,
        },
      },
      {
        result: {
          authorized: true,
        },
        extra: true,
      },
      {
        result: {
          vaults: [],
          logins: [],
          theme: "dark",
          truncated: false,
        },
      },
      {
        result: {
          username: "u",
        },
      },
    ];
    for (const response of invalid) {
      expect(() => decodeResponse(authorize, response)).toThrow(
        "invalid browser response",
      );
    }
  });
});
