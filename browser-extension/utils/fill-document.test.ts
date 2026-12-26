// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, spyOn, test } from "bun:test";
import type { CredentialField, CredentialResult } from "./browser-protocol.ts";
import { fillFields } from "./field-filling.ts";
import { detectLoginForm } from "./form-detection.ts";
import { prepareFill, validateLoginForm } from "./form-validation.ts";

// Field describes a simulated form control.
type Field = {
  type?: string;
  autocomplete?: string;
  maxLength?: number;
  value?: string;
  disabled?: boolean;
  readOnly?: boolean;
  hidden?: boolean;
  visibilityHidden?: boolean;
  otherForm?: boolean;
  formless?: boolean;
};

/**
 * fill runs detection, validation and filling against a fake form and reports its status,
 * credential requests and final values. Browser tests cover layout and events.
 */
async function fill(
  fields: Field[],
  credentials: CredentialResult,
  method: string | null = "post",
) {
  const location = new URL("https://accounts.example/login");
  // TestWindow supplies the viewport and top-level identity used by the script.
  class TestWindow extends EventTarget {
    top = this;
    origin = location.origin;
    innerWidth = 800;
    innerHeight = 600;
  }
  const window = new TestWindow();
  const form = {
    isConnected: true,
  };
  const document = {
    defaultView: window,
    visibilityState: "visible",
    // getElementsByTagName preserves the input order supplied by the test.
    getElementsByTagName: (): {
      value: string;
    }[] => inputs,
    // querySelectorAll models a form without submitters or action overrides.
    querySelectorAll: () => [],
  };
  // inputs models field ownership and visibility without a browser layout engine.
  const inputs = fields.map(
    ({
      type = "text",
      autocomplete = "",
      maxLength = -1,
      value = "",
      disabled = false,
      readOnly = false,
      hidden,
      visibilityHidden,
      otherForm,
      formless,
    }) => ({
      type,
      autocomplete,
      maxLength,
      form: formless ? null : otherForm ? {} : form,
      value,
      readOnly,
      ownerDocument: document,
      isConnected: true,
      // getAttribute supplies the raw autocomplete text for token parsing.
      getAttribute: () => autocomplete,
      // matches models the disabled state used by eligibility checks.
      matches: () => disabled,
      // closest simulates a hidden ancestor for both detection and validation.
      closest: () => (hidden ? form : null),
      // checkVisibility checks CSS visibility only when explicitly requested.
      checkVisibility: (options?: CheckVisibilityOptions) =>
        !hidden && !(visibilityHidden && options?.visibilityProperty),
      // getBoundingClientRect places each input inside the simulated viewport.
      getBoundingClientRect: () => ({
        left: 10,
        top: 10,
        width: 100,
        height: 20,
        right: 110,
        bottom: 30,
      }),
      // dispatchEvent models a page without handlers that change the form.
      dispatchEvent: () => true,
    }),
  );
  const requests: CredentialField[][] = [];
  const previous = Object.getOwnPropertyDescriptors(globalThis);
  let result = false;
  try {
    Object.assign(globalThis, {
      window,
      document,
      location,
      // Element supplies form attributes without relying on instance properties.
      Element: class {
        // getAttribute supplies the method and leaves the action unset.
        getAttribute(name: string) {
          return name === "method" ? method : null;
        }
      },
    });
    const page = globalThis.document;
    const login = detectLoginForm(page);
    const plan =
      login &&
      prepareFill(
        {
          originalDocument: page,
          signal: new AbortController().signal,
          url: location.href,
          origin: location.origin,
          expires: Date.now() + 10000,
        },
        login,
      );
    if (plan) {
      // The document also requests the retained username for an exact match.
      const requested = plan.targets.map((target) => target.field);
      if (plan.populatedUsername) requested.unshift("username");
      requests.push(requested);
      result =
        validateLoginForm(plan, credentials) &&
        fillFields(plan, credentials) === "filled";
    }
  } finally {
    for (const key of [
      "window",
      "document",
      "location",
      "Element",
    ] as const) {
      const descriptor = previous[key];
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete (globalThis as Record<string, unknown>)[key];
    }
  }
  return {
    result,
    requests,
    values: inputs.map((input) => input.value),
  };
}

// username permits WebAuthn after the username token in the login section.
const username = {
  autocomplete: "section-login username webauthn",
};
// password belongs to the same autocomplete section as username.
const password = {
  type: "password",
  autocomplete: "section-login current-password",
};
// credentials supplies synthetic values for all three supported roles.
const credentials = {
  username: "example",
  password: "synthetic",
  totp: "123456",
};

// current identifies a current password without an autocomplete section.
const current = {
  type: "password",
  autocomplete: "current-password",
};
// otp requires an explicit code hint even when a test changes the input type.
const otp = {
  autocomplete: "one-time-code",
};

// expectRequest requires a successful fill and one request in the given field order.
async function expectRequest(controls: Field[], ...fields: CredentialField[]) {
  const outcome = await fill(controls, credentials);
  expect(outcome.requests).toEqual([
    fields,
  ]);
  expect(outcome.result).toBe(true);
}

test("fill diagnostics report fixed codes and roles without credential values", async () => {
  const debug = spyOn(console, "debug").mockImplementation(() => {});
  try {
    await expectRequest(
      [
        current,
      ],
      "password",
    );
    await fill(
      [
        {
          ...current,
          maxLength: 1,
        },
      ],
      credentials,
    );
    expect(debug.mock.calls).toEqual([
      [
        "[Paw Fill] before_write_valid",
        true,
      ],
      [
        "[Paw Fill] write",
        "password",
      ],
      [
        "[Paw Fill] write_ok",
        "password",
      ],
      [
        "[Paw Fill]",
        "too_long",
      ],
    ]);
  } finally {
    debug.mockRestore();
  }
});

test("concealed passwords without a purpose or with current-password allow a username-only fill", async () => {
  // identifier and auxiliary share the default autocomplete section.
  const identifier = {
    autocomplete: "username webauthn",
  };
  // auxiliary models a password in a concealed part of the page.
  const auxiliary = {
    type: "password",
    hidden: true,
  };
  await expectRequest(
    [
      identifier,
      {
        ...current,
        visibilityHidden: true,
      },
    ],
    "username",
  );
  for (const autocomplete of [
    "",
    "on",
    "off",
    "current-password",
    "section-login CURRENT-PASSWORD webauthn",
  ]) {
    await expectRequest(
      [
        identifier,
        {
          ...auxiliary,
          autocomplete,
        },
      ],
      "username",
    );
  }
  for (const autocomplete of [
    "new-password",
    "current-password extra",
    "email",
    "username",
    "one-time-code",
  ]) {
    const outcome = await fill(
      [
        identifier,
        {
          ...auxiliary,
          autocomplete,
        },
      ],
      credentials,
    );
    expect(outcome.requests).toEqual([]);
  }
});

test("formless steps request only explicitly identified usernames and codes or password fields", async () => {
  await expectRequest(
    [
      {
        type: "email",
        autocomplete: "username",
        formless: true,
      },
      {
        formless: true,
      },
    ],
    "username",
  );
  await expectRequest(
    [
      {
        type: "email",
        formless: true,
      },
      {
        ...current,
        formless: true,
      },
    ],
    "password",
  );
  await expectRequest(
    [
      {
        ...otp,
        formless: true,
      },
    ],
    "totp",
  );
  await expectRequest(
    [
      {
        ...username,
        formless: true,
      },
      {
        ...password,
        formless: true,
      },
    ],
    "username",
    "password",
  );
});

test("credential candidates with and without a form cannot be combined", async () => {
  const outcome = await fill(
    [
      {
        ...username,
        formless: true,
      },
      password,
    ],
    credentials,
  );
  expect(outcome.requests).toEqual([]);
  expect(outcome.values).toEqual([
    "",
    "",
  ]);
});

test("standalone webauthn supplies only a fallback username", async () => {
  for (const type of [
    "text",
    "email",
  ]) {
    const identifier = {
      type,
      autocomplete: "\tWEBAUTHN ",
    };
    await expectRequest(
      [
        identifier,
      ],
      "username",
    );
    await expectRequest(
      [
        identifier,
        otp,
      ],
      "totp",
    );
    for (const other of [
      current,
      {
        autocomplete: "email",
      },
      {
        autocomplete: "tel",
      },
      {
        autocomplete: "tel-national",
      },
      identifier,
    ]) {
      const outcome = await fill(
        [
          identifier,
          other,
        ],
        credentials,
      );
      expect(outcome.requests).toEqual([]);
    }
  }
});

test("telephone identifiers preserve the stored username", async () => {
  for (const type of [
    "text",
    "tel",
  ]) {
    for (const autocomplete of [
      "tel",
      "section-login TEL-NATIONAL webauthn",
    ]) {
      for (const username of [
        "test@example.org",
        "+44 20 7946 0123",
      ]) {
        const outcome = await fill(
          [
            {
              type,
              autocomplete,
            },
          ],
          {
            username,
          },
        );
        expect(outcome.requests).toEqual([
          [
            "username",
          ],
        ]);
        expect(outcome.result).toBe(true);
        expect(outcome.values).toEqual([
          username,
        ]);
      }
    }
  }
});

test("telephone identifiers cannot override a primary credential", async () => {
  // phone shares the form with the primary field.
  const phone = {
    autocomplete: "tel-national",
  };
  await expectRequest(
    [
      phone,
      current,
    ],
    "password",
  );
  for (const primary of [
    {
      ...username,
      disabled: true,
    },
    {
      type: "password",
      autocomplete: "new-password",
    },
  ]) {
    const outcome = await fill(
      [
        phone,
        primary,
      ],
      credentials,
    );
    expect(outcome.requests).toEqual([]);
    expect(outcome.result).toBe(false);
  }
});

test("explicit email supplies a username only without primary candidates", async () => {
  // email exercises section and WebAuthn parsing on a standalone login.
  const email = {
    autocomplete: "section-login EMAIL webauthn",
  };
  await expectRequest(
    [
      email,
    ],
    "username",
  );
  await expectRequest(
    [
      {
        ...email,
        type: "email",
        formless: true,
      },
    ],
    "username",
  );
  await expectRequest(
    [
      email,
      password,
    ],
    "username",
    "password",
  );
  for (const [primary, field] of [
    [
      username,
      "username",
    ],
    [
      current,
      "password",
    ],
    [
      otp,
      "totp",
    ],
  ] as const) {
    const result = await fill(
      [
        {
          ...email,
          otherForm: true,
        },
        primary,
      ],
      credentials,
    );
    expect(result.requests).toEqual([
      [
        field,
      ],
    ]);
    expect(result.values).toEqual([
      "",
      credentials[field],
    ]);
  }
});

// checkMismatchDiagnostics verifies that only exact matches can authorize writes.
test("retained username failures log only fixed labels and booleans", async function checkMismatchDiagnostics() {
  const debug = spyOn(console, "debug");
  try {
    const retained = "café";
    for (const username of [
      "CAFÉ",
      " café ",
      " CAFÉ ",
      "cafe\u0301",
      undefined,
    ]) {
      debug.mockClear();
      const supplied: CredentialResult = {
        password: credentials.password,
      };
      if (username !== undefined) supplied.username = username;
      const outcome = await fill(
        [
          {
            autocomplete: "username",
            hidden: true,
            readOnly: true,
            value: retained,
          },
          current,
        ],
        supplied,
      );
      expect(outcome.result).toBe(false);
      expect(outcome.values).toEqual([
        retained,
        "",
      ]);
      expect(debug.mock.calls).toEqual([
        [
          "[Paw Fill] retain_username",
        ],
        [
          "[Paw Fill]",
          "username_mismatch",
          "same_length",
          username === "CAFÉ",
          "case_insensitive_match",
          username === "CAFÉ",
          "trimmed_match",
          username === " café ",
          "trimmed_case_insensitive_match",
          username !== undefined && username !== "cafe\u0301",
          "nfc_match",
          username === "cafe\u0301",
        ],
      ]);
    }
  } finally {
    debug.mockRestore();
  }
});

test("a hidden or noneditable username can confirm the account but cannot be filled", async () => {
  for (const state of [
    {
      disabled: true,
    },
    {
      readOnly: true,
    },
    {
      hidden: true,
    },
  ]) {
    // email needs an explicit hint when hidden because positional detection skips it.
    const email = {
      ...state,
      type: "email",
      autocomplete: state.hidden ? "username" : "",
      value: credentials.username,
    };
    const result = await fill(
      [
        email,
        current,
      ],
      credentials,
    );
    expect(result.result).toBe(true);
    expect(result.requests).toEqual([
      [
        "username",
        "password",
      ],
    ]);
    expect(result.values).toEqual([
      credentials.username,
      credentials.password,
    ]);
    const mismatch = await fill(
      [
        email,
        current,
      ],
      {
        ...credentials,
        username: credentials.username.toUpperCase(),
      },
    );
    expect(mismatch.result).toBe(false);
    expect(mismatch.requests).toEqual(result.requests);
    expect(mismatch.values).toEqual([
      credentials.username,
      "",
    ]);

    for (const controls of [
      [
        email,
      ],
      [
        {
          ...email,
          value: "",
        },
        current,
      ],
      [
        email,
        {
          ...current,
          ...state,
        },
      ],
      [
        email,
        {
          ...otp,
          ...state,
        },
      ],
    ]) {
      expect((await fill(controls, credentials)).requests).toEqual([]);
    }
  }
});

test("single-field steps request only the matching credential", async () => {
  await expectRequest(
    [
      username,
    ],
    "username",
  );
  await expectRequest(
    [
      current,
    ],
    "password",
  );
  await expectRequest(
    [
      otp,
    ],
    "totp",
  );
  await expectRequest(
    [
      {
        ...otp,
        type: "password",
      },
    ],
    "totp",
  );
});

test.each([
  "get",
  "GeT",
])(
  "automatic fill rejects the whole plan for form method %p",
  async (method) => {
    const outcome = await fill(
      [
        {
          autocomplete: "username",
        },
        current,
        otp,
      ],
      credentials,
      method,
    );
    expect(outcome.result).toBe(false);
    expect(outcome.requests).toEqual([]);
    expect(outcome.values).toEqual([
      "",
      "",
      "",
    ]);
  },
);

test("automatic fill allows password and code writes without an explicit GET", async () => {
  for (const method of [
    null,
    "",
    "post",
    "DiAlOg",
    "put",
    "post ",
    " get ",
  ]) {
    const outcome = await fill(
      [
        current,
        otp,
      ],
      credentials,
      method,
    );
    expect(outcome.result).toBe(true);
    expect(outcome.requests).toEqual([
      [
        "password",
        "totp",
      ],
    ]);
    expect(outcome.values).toEqual([
      credentials.password,
      credentials.totp,
    ]);
  }
});

test("a GET form can receive a username-only fill", async () => {
  const outcome = await fill(
    [
      username,
    ],
    credentials,
    "get",
  );
  expect(outcome.result).toBe(true);
  expect(outcome.requests).toEqual([
    [
      "username",
    ],
  ]);
  expect(outcome.values).toEqual([
    credentials.username,
  ]);
});

test("a GET form cannot receive a code-only fill", async () => {
  const outcome = await fill(
    [
      otp,
    ],
    credentials,
    "get",
  );
  expect(outcome.result).toBe(false);
  expect(outcome.requests).toEqual([]);
  expect(outcome.values).toEqual([
    "",
  ]);
});

test("generic hidden text is ignored on either side of the password", async () => {
  // hidden represents unrelated text without any credential hint.
  const hidden = {
    hidden: true,
  };
  await expectRequest(
    [
      hidden,
      current,
    ],
    "password",
  );
  await expectRequest(
    [
      hidden,
      {},
      current,
    ],
    "username",
    "password",
  );
  await expectRequest(
    [
      current,
      {
        hidden: true,
      },
    ],
    "password",
  );
  await expectRequest(
    [
      {},
      current,
      {
        hidden: true,
      },
    ],
    "username",
    "password",
  );
});

test("text and email fallbacks precede the password", async () => {
  await expectRequest(
    [
      {
        type: "email",
      },
      current,
    ],
    "username",
    "password",
  );
  await expectRequest(
    [
      {},
      {
        type: "password",
      },
    ],
    "username",
    "password",
  );
});

test("only standalone true behaves like on and off for positional usernames", async () => {
  for (const autocomplete of [
    "",
    "on",
    "off",
    "true",
    " \tTrUe\r\n",
  ]) {
    await expectRequest(
      [
        {
          autocomplete,
        },
        current,
      ],
      "username",
      "password",
    );
  }
  for (const autocomplete of [
    "false",
    "unknown",
    "true webauthn",
    "section-login true",
  ]) {
    await expectRequest(
      [
        {
          autocomplete,
        },
        current,
      ],
      "password",
    );
  }
});

test("a masked code can accompany a password without competing with it", async () => {
  await expectRequest(
    [
      current,
      {
        ...otp,
        type: "password",
      },
    ],
    "password",
    "totp",
  );
  await expectRequest(
    [
      {
        autocomplete: "username",
      },
      current,
      otp,
    ],
    "username",
    "password",
    "totp",
  );
});

test("explicit username wins over generic controls and hidden metadata", async () => {
  const outcome = await fill(
    [
      {
        type: "hidden",
      },
      {},
      {
        autocomplete: "username",
      },
      current,
      {
        hidden: true,
      },
      {
        type: "search",
      },
    ],
    credentials,
  );
  expect(outcome.requests).toEqual([
    [
      "username",
      "password",
    ],
  ]);
  expect(outcome.values).toEqual([
    "",
    "",
    credentials.username,
    credentials.password,
    "",
    "",
  ]);
});

test("only fields associated with the login form can supply a fallback username", async () => {
  const outcome = await fill(
    [
      {
        otherForm: true,
      },
      current,
    ],
    credentials,
  );
  expect(outcome.requests).toEqual([
    [
      "password",
    ],
  ]);
  expect(outcome.values).toEqual([
    "",
    credentials.password,
  ]);
});

test("ambiguous, incompatible and password creation fields block retrieval", async () => {
  for (const controls of [
    [
      username,
      username,
    ],
    [
      username,
      {
        ...username,
        hidden: true,
      },
    ],
    [
      {},
      {},
      current,
    ],
    [
      current,
      {},
    ],
    [
      current,
      {
        type: "password",
      },
    ],
    [
      current,
      {
        ...current,
        autocomplete: "new-password",
      },
    ],
    [
      otp,
      otp,
    ],
    [
      {
        ...otp,
        type: "email",
      },
      current,
    ],
    [
      current,
      {
        ...otp,
        otherForm: true,
      },
    ],
    [
      {
        type: "number",
        maxLength: 6,
      },
    ],
  ]) {
    const outcome = await fill(controls, credentials);
    expect(outcome.requests).toEqual([]);
    expect(outcome.result).toBe(false);
  }
});

test("a section with explicit purposes requests only the original fields in order", async () => {
  const { result, requests, values } = await fill(
    [
      username,
      password,
    ],
    credentials,
  );
  expect(result).toBe(true);
  expect(requests).toEqual([
    [
      "username",
      "password",
    ],
  ]);
  expect(values).toEqual([
    credentials.username,
    credentials.password,
  ]);
});

test("section matching ignores ASCII whitespace and token case", async () => {
  // account uses mixed case and ASCII whitespace within the login section.
  const account = {
    autocomplete: " \tSECTION-Login  USERNAME\n WebAuthn  ",
  };
  await expectRequest(
    [
      account,
      password,
    ],
    "username",
    "password",
  );
  // other must remain distinct from the login section despite leading whitespace.
  const other = {
    ...password,
    autocomplete: "\n section-OTHER\r\f  current-password \t",
  };
  const outcome = await fill(
    [
      account,
      other,
    ],
    credentials,
  );
  expect(outcome.result).toBe(false);
  expect(outcome.requests).toHaveLength(0);
});

test("invalid autocomplete tokens and mixed sections prevent credential retrieval", async () => {
  for (const autocomplete of [
    "section-login webauthn",
    "section-login username email",
    "section-login on",
    "true extra",
    "true username",
    "section-other username",
    "section- username",
    "username webauthn webauthn",
  ]) {
    const { result, requests } = await fill(
      [
        {
          autocomplete,
        },
        password,
      ],
      credentials,
    );
    expect(result).toBe(false);
    expect(requests).toHaveLength(0);
  }
});

test("username hints match whole tokens regardless of case and HTML whitespace", async () => {
  const { result, requests } = await fill(
    [
      {
        autocomplete: "\tUSERNAME\nwebauthn ",
      },
    ],
    credentials,
  );
  expect(result).toBe(true);
  expect(requests).toEqual([
    [
      "username",
    ],
  ]);

  for (const autocomplete of [
    "usernames",
    "my-username",
    "username\u00a0webauthn",
  ]) {
    const rejected = await fill(
      [
        {
          autocomplete,
        },
      ],
      credentials,
    );
    expect(rejected.result).toBe(false);
    expect(rejected.requests).toHaveLength(0);
  }
});

test("a value that would be truncated or sanitized prevents all writes", async () => {
  for (const value of [
    "too long",
    "a\nb",
  ]) {
    const { result, requests, values } = await fill(
      [
        username,
        {
          ...password,
          maxLength: 4,
        },
      ],
      {
        ...credentials,
        password: value,
      },
    );
    expect(requests).toHaveLength(1);
    expect(result).toBe(false);
    expect(values).toEqual([
      "",
      "",
    ]);
  }
});
