// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { BrowserIdentification } from "./browser-name.ts";
import {
  ACTION_AUTHORIZE,
  ACTION_LOGIN_ADD_WEBSITE,
  ACTION_LOGIN_GET,
  ACTION_LOGIN_NEW,
  ACTION_LOGIN_SEARCH,
  ACTION_LOGIN_VIEW,
  ACTION_VAULT_OPEN,
  type CopyRequest,
  type CredentialResult,
  type FillRequest,
  type LoginAddWebsiteRequest,
  type LoginNewRequest,
  type LoginViewRequest,
  type NavigationRequest,
  type NavigationResponse,
  type ProtocolErrorCode,
  type SearchRequest,
  type SearchResult,
  type VaultOpenRequest,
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

type RequestOutcome<T> =
  | {
      kind: "success";
      result: T;
    }
  | {
      kind: "unavailable";
      state: SessionState;
    }
  | {
      kind: "failure";
      code: ProtocolErrorCode | NativeMessagingErrorCode;
    }
  | {
      kind: "superseded";
    };

/**
 * SearchOutcome represents the result of a session-owned login search.
 */
export type SearchOutcome = RequestOutcome<SearchResult>;

/**
 * CopyOutcome carries a single transient field to the requesting popup.
 */
export type CopyOutcome = RequestOutcome<CredentialResult>;

// NavigationOutcome reports navigation without exposing credentials.
export type NavigationOutcome = RequestOutcome<NavigationResponse["result"]>;

// FillGuard lets the session revalidate a pending fill against its original connection and target.
export interface FillGuard {
  // connection identifies the lifetime of the connection that started the fill.
  readonly connection: AbortSignal;
  // valid reports whether the fill operation is still current.
  valid(): boolean;
  // verifyTarget asynchronously checks whether the original fill target is still eligible.
  verifyTarget(): Promise<boolean>;
}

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
  private pending = new Map<string, Promise<void>>();
  // filling covers page verification before and after the native fill request.
  private filling?: AbortSignal;

  // constructor accepts a browser label and optional delivery to open popups.
  constructor(
    private readonly createClient: () => NativeMessagingClient,
    private readonly browserIdentification?: BrowserIdentification,
    private readonly notifyDisconnect?: () => Promise<unknown>,
  ) {}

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
    this.pending.clear();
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

  /**
   * search sends one login search over the current authorized connection.
   */
  search(params: SearchRequest["params"]): Promise<SearchOutcome> {
    return this.request({
      action: ACTION_LOGIN_SEARCH,
      params,
    });
  }

  /**
   * copy requests one field on the current connection without retrying.
   */
  copy(params: CopyRequest["params"]): Promise<CopyOutcome> {
    return this.request({
      action: ACTION_LOGIN_GET,
      params,
    });
  }

  // openVault uses only the existing authorized connection and never queues.
  openVault(params: VaultOpenRequest["params"]): Promise<NavigationOutcome> {
    return this.request({
      action: ACTION_VAULT_OPEN,
      params,
    });
  }

  // viewLogin uses the same exclusive connection as vault navigation.
  viewLogin(params: LoginViewRequest["params"]): Promise<NavigationOutcome> {
    return this.request({
      action: ACTION_LOGIN_VIEW,
      params,
    });
  }

  // addLoginWebsite requests an unsaved edit on the authorized connection.
  addLoginWebsite(
    params: LoginAddWebsiteRequest["params"],
  ): Promise<NavigationOutcome> {
    return this.request({
      action: ACTION_LOGIN_ADD_WEBSITE,
      params,
    });
  }

  // newLogin opens an editable draft over the authorized connection.
  newLogin(params: LoginNewRequest["params"]): Promise<NavigationOutcome> {
    return this.request({
      action: ACTION_LOGIN_NEW,
      params,
    });
  }

  // navigationPending blocks other requests even before a fill has a page target.
  private navigationPending(): boolean {
    return (
      this.pending.has(ACTION_VAULT_OPEN) ||
      this.pending.has(ACTION_LOGIN_NEW) ||
      this.pending.has(ACTION_LOGIN_VIEW) ||
      this.pending.has(ACTION_LOGIN_ADD_WEBSITE)
    );
  }

  // beginFill reserves the connection before the first asynchronous page check.
  beginFill(): AbortSignal | undefined {
    if (this.navigationPending() || this.filling) return;
    this.filling = this.connection;
    return this.filling;
  }

  // endFill releases the reservation once the page operation has finished.
  endFill(): void {
    this.filling = undefined;
  }

  /** connection gives a fill the signal for the exact connection it started with. */
  get connection(): AbortSignal | undefined {
    return this.getState().status === "authorized"
      ? this.client?.signal
      : undefined;
  }

  /** fill requests credentials through the shared queue and checks that the fill is still valid. */
  fill(
    params: FillRequest["params"],
    guard: FillGuard,
  ): Promise<RequestOutcome<CredentialResult>> {
    return this.request(
      {
        action: ACTION_LOGIN_GET,
        params,
      },
      guard,
    );
  }

  // request serializes native operations and keeps navigation exclusive.
  private request(request: NavigationRequest): Promise<NavigationOutcome>;
  private request(request: SearchRequest): Promise<SearchOutcome>;
  private request(request: CopyRequest): Promise<CopyOutcome>;
  private request(
    request: FillRequest,
    guard: FillGuard,
  ): Promise<RequestOutcome<CredentialResult>>;
  private async request(
    request: SearchRequest | CopyRequest | FillRequest | NavigationRequest,
    guard?: FillGuard,
  ): Promise<SearchOutcome | CopyOutcome | NavigationOutcome> {
    this.reconcileClosedClient();
    const client = this.client;
    const state = this.state;
    if (state.status !== "authorized" || !client || client.closed) {
      return {
        kind: "unavailable",
        state,
      };
    }

    // The protocol has no request IDs, so bind completion to both session
    // generation and client identity before applying results or failures.
    const attempt = this.attempt;
    // Reserve one slot per action before waiting. Only completion signals
    // survive here, so the session never caches a credential response.
    const navigation =
      request.action === ACTION_VAULT_OPEN ||
      request.action === ACTION_LOGIN_NEW ||
      request.action === ACTION_LOGIN_VIEW ||
      request.action === ACTION_LOGIN_ADD_WEBSITE;
    if (
      this.pending.has(request.action) ||
      this.navigationPending() ||
      (navigation && (this.pending.size > 0 || this.filling))
    ) {
      return {
        kind: "failure",
        code: "request_in_progress",
      };
    }
    const previous = this.pending.get(
      request.action === ACTION_LOGIN_GET
        ? ACTION_LOGIN_SEARCH
        : ACTION_LOGIN_GET,
    );
    const done = Promise.withResolvers<void>();
    this.pending.set(request.action, done.promise);
    try {
      if (previous) {
        await previous;
        if (!this.isCurrent(attempt, client) || client.closed) {
          return {
            kind: "superseded",
          };
        }
      }
      if (
        guard &&
        (guard.connection !== client.signal ||
          !guard.valid() ||
          !(await guard.verifyTarget()) ||
          !guard.valid())
      ) {
        console.debug("[Paw Fill] session_guard_rejected");
        return {
          kind: "superseded",
        };
      }
      if (guard) console.debug("[Paw Fill] session_request");
      const response = await client.request(request);
      if (!this.isCurrent(attempt, client)) {
        return {
          kind: "superseded",
        };
      }
      if ("error" in response) {
        if (
          response.error.code === "authorization_required" ||
          response.error.code === "browser_integration_unavailable"
        ) {
          return this.invalidateClient(attempt, client, {
            kind: "backend",
            code: response.error.code,
          });
        }
        return {
          kind: "failure",
          code: response.error.code,
        };
      }
      if (client.closed || this.state.status !== "authorized") {
        this.reconcileClosedClient();
        return {
          kind: "unavailable",
          state: this.state,
        };
      }
      if (guard && !guard.valid())
        return {
          kind: "superseded",
        };
      if (navigation && "opened" in response.result) {
        return {
          kind: "success",
          result: response.result,
        };
      }
      if (
        request.action === ACTION_LOGIN_SEARCH &&
        "logins" in response.result
      ) {
        return {
          kind: "success",
          result: response.result,
        };
      }
      if (
        request.action === ACTION_LOGIN_GET &&
        !("logins" in response.result) &&
        !("opened" in response.result) &&
        !("authorized" in response.result)
      ) {
        return {
          kind: "success",
          result: response.result,
        };
      }
      return this.invalidateClient(attempt, client, {
        kind: "transport",
        code: "invalid_response",
      });
    } catch (error) {
      if (!this.isCurrent(attempt, client)) {
        return {
          kind: "superseded",
        };
      }
      const code: NativeMessagingErrorCode =
        error instanceof NativeMessagingError ? error.code : "invalid_response";
      if (code === "invalid_request" || code === "request_in_progress") {
        return {
          kind: "failure",
          code,
        };
      }
      return this.invalidateClient(attempt, client, {
        kind: "transport",
        code,
      });
    } finally {
      if (this.pending.get(request.action) === done.promise)
        this.pending.delete(request.action);
      done.resolve();
    }
  }

  private isCurrent(attempt: number, client: NativeMessagingClient): boolean {
    return (
      this.attempt === attempt &&
      this.client === client &&
      this.state.status === "authorized"
    );
  }

  private invalidateClient(
    attempt: number,
    client: NativeMessagingClient,
    failure: AuthorizationFailure,
  ): RequestOutcome<never> {
    if (!this.isCurrent(attempt, client)) {
      return {
        kind: "superseded",
      };
    }
    this.attempt += 1;
    if (!client.closed) {
      client.close();
    }
    this.client = undefined;
    this.state = {
      status: "disconnected",
      failure,
    };
    return {
      kind: "unavailable",
      state: this.state,
    };
  }

  // runAuthorization opens a native connection and asks Paw for consent.
  private async runAuthorization(attempt: number): Promise<SessionState> {
    const browserName = this.browserIdentification?.name;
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
        params:
          browserName === undefined
            ? {}
            : {
                browser_name: browserName,
              },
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
      // Abort precedes request rejection. Leave reconciliation to the request or the next status read.
      client.signal.addEventListener(
        "abort",
        () => {
          if (this.client === client) {
            // There may be no open popup.
            void this.notifyDisconnect?.().catch(() => undefined);
          }
        },
        {
          once: true,
        },
      );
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
