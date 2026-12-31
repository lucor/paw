// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { describe, expect, test } from "bun:test";
import {
  isPopupSessionState,
  presentSessionState,
} from "./popup-presentation.ts";

describe("popup session presentation", () => {
  test("presents disconnected, authorizing, and authorized states", () => {
    expect(
      presentSessionState(
        {
          status: "disconnected",
        },
        false,
      ),
    ).toMatchObject({
      heading: "Not connected to Paw",
      showConnect: true,
      showCheckStatus: false,
      showDisconnect: false,
    });
    expect(
      presentSessionState(
        {
          status: "authorizing",
        },
        false,
      ),
    ).toMatchObject({
      heading: "Confirm access in Paw",
      detail: "Choose Allow or Deny in Paw.",
      showConnect: false,
      showCheckStatus: true,
      showDisconnect: false,
    });
    expect(
      presentSessionState(
        {
          status: "authorizing",
        },
        true,
      ).showCheckStatus,
    ).toBe(false);
    expect(
      presentSessionState(
        {
          status: "authorized",
        },
        false,
      ),
    ).toMatchObject({
      detail: "",
      showDisconnect: true,
      showConnect: false,
    });
    expect(
      presentSessionState(
        {
          status: "authorized",
        },
        false,
      ).heading,
    ).toBeUndefined();
  });

  test("maps backend and transport failures to actionable safe messages", () => {
    const cases: [
      string,
      string,
    ][] = [
      [
        "browser_integration_unavailable",
        "Open Paw and try again. If it’s already open, check Browser integration in your vault settings.",
      ],
      [
        "no_eligible_unlocked_vault",
        "In Paw, unlock a vault with Browser integration enabled, then select Connect.",
      ],
      [
        "authorization_denied",
        "Access denied. Select Connect to request access again.",
      ],
      [
        "authorization_required",
        "Your connection to Paw ended. Select Connect to continue.",
      ],
      [
        "authorization_cancelled",
        "The authorization request was cancelled. Connect again when you’re ready.",
      ],
      [
        "authorization_timeout",
        "Paw did not respond in time. Try connecting again.",
      ],
      [
        "application_busy",
        "Paw is busy. Wait a moment, then try again.",
      ],
    ];
    for (const [code, expected] of cases) {
      const presentation = presentSessionState(
        {
          status: "disconnected",
          failure: {
            kind: "backend",
            code,
          },
        },
        false,
      );
      expect(presentation.error).toBe(expected);
      expect(presentation.showConnect).toBe(true);
    }

    expect(
      presentSessionState(
        {
          status: "disconnected",
          failure: {
            kind: "transport",
            code: "timeout",
          },
        },
        false,
      ).error,
    ).toContain("connection to Paw timed out");
    expect(
      presentSessionState(
        {
          status: "disconnected",
          failure: {
            kind: "transport",
            code: "disconnected",
          },
        },
        false,
      ).error,
    ).toContain("connection to Paw closed");
    for (const code of [
      "connection_failed",
      "send_failed",
    ] as const) {
      expect(
        presentSessionState(
          {
            status: "disconnected",
            failure: {
              kind: "transport",
              code,
            },
          },
          false,
        ).error,
      ).toBe(
        "Could not communicate with Paw. Make sure it’s open, then try again.",
      );
    }
  });

  test("uses a generic safe message for unknown failure codes", () => {
    const presentation = presentSessionState(
      {
        status: "disconnected",
        failure: {
          kind: "backend",
          code: "future_private_code",
        },
      },
      false,
    );
    expect(presentation.error).toBe(
      "Paw could not complete the request. Try connecting again.",
    );
    expect(presentation.error).not.toContain("future_private_code");
  });

  test("rejects missing, malformed, or unrecognized session responses", () => {
    for (const response of [
      undefined,
      null,
      [],
      {},
      {
        status: "connected",
      },
      {
        status: "authorized",
        extra: true,
      },
      {
        status: "disconnected",
        failure: {
          kind: "backend",
          code: 2,
        },
      },
      {
        status: "disconnected",
        failure: {
          kind: "backend",
          code: "authorization_denied",
          message: "private detail",
        },
      },
    ]) {
      expect(isPopupSessionState(response)).toBe(false);
    }
    expect(
      isPopupSessionState({
        status: "disconnected",
        failure: {
          kind: "backend",
          code: "future_code",
        },
      }),
    ).toBe(true);
  });
});
