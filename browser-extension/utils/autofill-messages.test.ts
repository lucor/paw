// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { expect, test } from "bun:test";
import {
  buildFillParams,
  type FillCommand,
  isCredentialRequest,
  isFillCommand,
  isTargetDocument,
} from "./autofill-messages.ts";
import type { FillRequest } from "./browser-protocol.ts";
import { tabDefaults } from "./test-helpers/tab.ts";

// origin identifies the page allowed to receive credentials.
const origin = "https://accounts.example:8443";
// command binds the popup selection to a tab and login.
const command: FillCommand = {
  type: "login.fill",
  tabId: 17,
  windowId: 3,
  url: `${origin}/login?step=2`,
  vault_id: "vault",
  item_id: "login",
};
// request selects the fields needed by the document.
const request: {
  type: string;
  id: string;
  fields: FillRequest["params"]["fields"];
} = {
  type: "fill.credentials",
  id: "operation",
  fields: [
    "username",
    "totp",
  ],
};

test("the popup chooses the login and can authorize one manual field", () => {
  expect(isFillCommand(command)).toBe(true);
  expect(
    isFillCommand({
      ...command,
      fields: request.fields,
    }),
  ).toBe(false);
  for (const field of [
    "username",
    "password",
    "totp",
  ]) {
    expect(
      isFillCommand({
        ...command,
        field,
      }),
    ).toBe(true);
    expect(
      isFillCommand({
        ...command,
        field,
        extra: true,
      }),
    ).toBe(false);
  }
  for (const field of [
    "seed",
    "",
    null,
    undefined,
    [
      "password",
    ],
  ]) {
    expect(
      isFillCommand({
        ...command,
        field,
      }),
    ).toBe(false);
  }
  expect(
    isFillCommand({
      ...command,
      tabId: 1.5,
    }),
  ).toBe(false);
  expect(isCredentialRequest(request)).toBe(true);
  expect(
    isCredentialRequest({
      ...request,
      item_id: "other",
    }),
  ).toBe(false);
  expect(
    isCredentialRequest({
      ...request,
      url: command.url,
    }),
  ).toBe(false);
  expect(
    isCredentialRequest({
      type: request.type,
      fields: request.fields,
      other: "id",
    }),
  ).toBe(false);
});

test("redemption checks the exact tab URL and sender origin independently of sender URL", () => {
  const sender = {
    frameId: 0,
    tab: {
      id: command.tabId,
      windowId: command.windowId,
      url: command.url,
      active: true,
      ...tabDefaults,
    },
    origin,
    url: command.url,
  };
  expect(isTargetDocument(sender, command, origin)).toBe(true);
  expect(
    isTargetDocument(
      {
        ...sender,
        tab: undefined,
      },
      command,
      origin,
    ),
  ).toBe(false);
  for (const url of [
    `${command.url}#previous`,
    `${origin}/other`,
    undefined,
  ]) {
    expect(
      isTargetDocument(
        {
          ...sender,
          url,
        },
        command,
        origin,
      ),
    ).toBe(true);
  }
  expect(
    isTargetDocument(
      {
        ...sender,
        documentLifecycle: "active",
      },
      command,
      origin,
    ),
  ).toBe(true);
  expect(
    isTargetDocument(
      {
        ...sender,
        tab: {
          ...sender.tab,
          url: origin,
        },
      },
      command,
      origin,
    ),
  ).toBe(false);
  expect(
    isTargetDocument(
      {
        ...sender,
        origin: "https://accounts.example",
      },
      command,
      origin,
    ),
  ).toBe(false);
});

test("native fill uses the bound login, canonical origin and only validated fields", () => {
  expect(buildFillParams(command, origin, request.fields)).toEqual({
    mode: "fill",
    vault_id: command.vault_id,
    item_id: command.item_id,
    url: origin,
    fields: request.fields,
  });
  expect(
    buildFillParams(command, origin, [
      "password",
      "password",
    ]),
  ).toBeUndefined();
  expect(
    buildFillParams(command, origin, [
      "totp_seed",
    ]),
  ).toBeUndefined();
});
