// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { type Browser, browser } from "wxt/browser";
import {
  ACTION_AUTHORIZE,
  type BrowserRequest,
  type BrowserResponse,
  decodeResponse,
  validateOutgoingRequest,
} from "./browser-protocol.ts";

export const REQUEST_TIMEOUT_MS = 10_000;
// Go allows five seconds for ordinary requests and two minutes for consent;
// these longer transport deadlines leave room for host startup and browser overhead.
const AUTHORIZATION_TIMEOUT_MS = 130_000;

/**
 * NativeMessagingError represents a local Native Messaging transport failure.
 */
export class NativeMessagingError extends Error {
  constructor(readonly code: NativeMessagingErrorCode) {
    super(code);
    this.name = "NativeMessagingError";
  }
}

/**
 * NativeMessagingErrorCode defines stable local transport failure codes.
 */
export type NativeMessagingErrorCode =
  | "invalid_request"
  | "request_in_progress"
  | "disconnected"
  | "timeout"
  | "send_failed"
  | "invalid_response";

type PendingRequest = {
  request: BrowserRequest;
  resolve: (response: BrowserResponse) => void;
  reject: (error: NativeMessagingError) => void;
  timer: ReturnType<typeof setTimeout>;
};

/**
 * NativeMessagingClient sends one browser protocol request at a time over an
 * owned WebExtension Port.
 */
export class NativeMessagingClient {
  private pending: PendingRequest | undefined;
  private isClosed = false;
  private readonly lifetime = new AbortController();

  get signal(): AbortSignal {
    return this.lifetime.signal;
  }

  private readonly onMessage = (message: unknown): void => {
    const pending = this.pending;
    if (this.isClosed) {
      return;
    }
    if (!pending) {
      this.teardown(new NativeMessagingError("invalid_response"));
      return;
    }
    try {
      const response = decodeResponse(pending.request, message);
      clearTimeout(pending.timer);
      this.pending = undefined;
      pending.resolve(response);
    } catch {
      this.teardown(new NativeMessagingError("invalid_response"));
    }
  };

  private readonly onDisconnect = (): void => {
    // Access lastError in the callback so Chrome's connection error is consumed.
    const lastError = browser?.runtime?.lastError;
    void lastError;
    this.teardown(new NativeMessagingError("disconnected"), false);
  };

  constructor(private readonly port: Browser.runtime.Port) {
    port.onMessage.addListener(this.onMessage);
    port.onDisconnect.addListener(this.onDisconnect);
  }

  /**
   * closed reports whether this client has permanently closed its Port.
   */
  get closed(): boolean {
    return this.isClosed;
  }

  /**
   * request sends a validated request and resolves with its validated
   * protocol response.
   */
  request(request: BrowserRequest): Promise<BrowserResponse> {
    if (this.isClosed) {
      return Promise.reject(new NativeMessagingError("disconnected"));
    }
    if (this.pending) {
      return Promise.reject(new NativeMessagingError("request_in_progress"));
    }

    let snapshot: BrowserRequest;
    try {
      if (!validateOutgoingRequest(request)) {
        return Promise.reject(new NativeMessagingError("invalid_request"));
      }
      snapshot = structuredClone(request);
      if (!validateOutgoingRequest(snapshot)) {
        return Promise.reject(new NativeMessagingError("invalid_request"));
      }
    } catch {
      return Promise.reject(new NativeMessagingError("invalid_request"));
    }

    const timeout =
      snapshot.action === ACTION_AUTHORIZE
        ? AUTHORIZATION_TIMEOUT_MS
        : REQUEST_TIMEOUT_MS;

    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        // The protocol has no request IDs, so a late reply could be mistaken
        // for the next request's response if this connection stayed open.
        this.teardown(new NativeMessagingError("timeout"));
      }, timeout);
      const pending: PendingRequest = {
        request: snapshot,
        resolve,
        reject,
        timer,
      };
      this.pending = pending;
      try {
        this.port.postMessage(snapshot);
      } catch {
        this.teardown(new NativeMessagingError("send_failed"));
      }
    });
  }

  /**
   * close permanently closes the owned Port and rejects any pending request.
   */
  close(): void {
    this.teardown(new NativeMessagingError("disconnected"));
  }

  private teardown(error: NativeMessagingError, disconnect = true): void {
    if (this.isClosed) {
      return;
    }
    this.isClosed = true;
    this.lifetime.abort();
    const pending = this.pending;
    this.pending = undefined;
    if (pending) {
      clearTimeout(pending.timer);
      pending.reject(error);
    }
    this.port.onMessage.removeListener(this.onMessage);
    this.port.onDisconnect.removeListener(this.onDisconnect);
    if (disconnect) {
      try {
        this.port.disconnect();
      } catch {
        // The Port is already unusable; teardown remains complete.
      }
    }
  }
}
