// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  ACTION_AUTHORIZE,
  type ProtocolErrorCode,
} from "./browser-protocol.ts";
import {
  type NativeMessagingClient,
  NativeMessagingError,
  type NativeMessagingErrorCode,
} from "./native-messaging.ts";

/**
 * AuthorizationFailure represents a safe, stable authorization failure.
 */
export type AuthorizationFailure =
  | {
      kind: "backend";
      code: ProtocolErrorCode;
    }
  | {
      kind: "transport";
      code: NativeMessagingErrorCode | "connection_failed";
    };

/**
 * SessionState represents the in-memory Native Messaging authorization state.
 */
export type SessionState =
  | {
      status: "disconnected";
      failure?: AuthorizationFailure;
    }
  | {
      status: "authorizing";
    }
  | {
      status: "authorized";
    };

/**
 * AuthorizationSession owns one Native Messaging client and its authorization
 * attempt independently of any popup message response.
 */
export class AuthorizationSession {
  private client: NativeMessagingClient | undefined;
  private state: SessionState = {
    status: "disconnected",
  };
  private attempt = 0;

  constructor(private readonly createClient: () => NativeMessagingClient) {}

  /**
   * getState returns the current session state and reconciles remote closure.
   */
  getState(): SessionState {
    this.reconcileClosedClient();
    return this.state;
  }

  /**
   * authorize starts one authorization request or returns the current state.
   */
  authorize(): Promise<SessionState> {
    this.reconcileClosedClient();
    if (
      this.state.status === "authorizing" ||
      this.state.status === "authorized"
    ) {
      return Promise.resolve(this.state);
    }

    // State changes before client creation or request work can begin.
    this.state = {
      status: "authorizing",
    };
    const attempt = this.attempt + 1;
    this.attempt = attempt;
    return this.runAuthorization(attempt);
  }

  /**
   * disconnect closes an authorized session and clears prior failure state.
   */
  disconnect(): SessionState {
    this.reconcileClosedClient();
    if (this.state.status === "authorizing") {
      return this.state;
    }
    this.attempt += 1;
    this.client?.close();
    this.client = undefined;
    this.state = {
      status: "disconnected",
    };
    return this.state;
  }

  private async runAuthorization(attempt: number): Promise<SessionState> {
    let client: NativeMessagingClient;
    try {
      client = this.createClient();
      this.client = client;
    } catch {
      return this.fail(attempt, undefined, {
        kind: "transport",
        code: "connection_failed",
      });
    }

    try {
      const response = await client.request({
        action: ACTION_AUTHORIZE,
        params: {},
      });
      if (this.attempt !== attempt) {
        return this.state;
      }
      if ("error" in response) {
        return this.fail(attempt, client, {
          kind: "backend",
          code: response.error.code,
        });
      }
      if (client.closed) {
        return this.fail(attempt, client, {
          kind: "transport",
          code: "disconnected",
        });
      }
      this.state = {
        status: "authorized",
      };
      return this.state;
    } catch (error) {
      const code: NativeMessagingErrorCode =
        error instanceof NativeMessagingError ? error.code : "invalid_response";
      return this.fail(attempt, client, {
        kind: "transport",
        code,
      });
    }
  }

  private fail(
    attempt: number,
    client: NativeMessagingClient | undefined,
    failure: AuthorizationFailure,
  ): SessionState {
    if (this.attempt !== attempt) {
      return this.state;
    }

    if (client && !client.closed) {
      client.close();
    }
    this.client = undefined;
    this.state = {
      status: "disconnected",
      failure,
    };
    return this.state;
  }

  private reconcileClosedClient(): void {
    if (this.client?.closed) {
      const authorizing = this.state.status === "authorizing";
      this.client = undefined;
      if (authorizing) {
        // Keep this attempt current until its rejected request records the
        // transport code; a newer explicit attempt will supersede it.
        this.state = {
          status: "disconnected",
          failure: {
            kind: "transport",
            code: "disconnected",
          },
        };
      } else {
        this.attempt += 1;
        this.state = {
          status: "disconnected",
        };
      }
    }
  }
}
