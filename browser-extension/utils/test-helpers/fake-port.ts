// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import type { Browser } from "wxt/browser";
import type { BrowserRequest } from "../browser-protocol.ts";

// EventPort represents the listener set exposed by a WebExtension Port event.
export class EventPort<Args extends unknown[] = unknown[]> {
  listeners = new Set<(...args: Args) => void>();

  // addListener subscribes a listener once.
  addListener(listener: (...args: Args) => void) {
    this.listeners.add(listener);
  }

  // removeListener stops delivery to a listener.
  removeListener(listener: (...args: Args) => void) {
    this.listeners.delete(listener);
  }

  // emit delivers the event to all registered listeners.
  emit(...args: Args) {
    for (const listener of this.listeners) {
      listener(...args);
    }
  }
}

// ClientPort lists the port operations used by the native messaging client.
type ClientPort = Pick<
  Browser.runtime.Port,
  "name" | "disconnect" | "postMessage"
> & {
  onMessage: Pick<
    Browser.runtime.Port["onMessage"],
    "addListener" | "removeListener"
  >;
  onDisconnect: Pick<
    Browser.runtime.Port["onDisconnect"],
    "addListener" | "removeListener"
  >;
};

// FakePort represents a controllable Native Messaging Port for tests.
export class FakePort {
  name = "test";
  onMessage = new EventPort<
    [
      unknown,
      Browser.runtime.Port,
    ]
  >();
  onDisconnect = new EventPort<
    [
      Browser.runtime.Port,
    ]
  >();
  sent: BrowserRequest[] = [];
  disconnectCount = 0;
  sendError?: Error;

  /**
   * asPort exposes the transport to the client. The fake events only support
   * listeners because the client does not use declarative event rules.
   */
  asPort(this: ClientPort): Browser.runtime.Port {
    return this as Browser.runtime.Port;
  }

  // postMessage records a request unless the test simulates a send failure.
  postMessage(message: BrowserRequest) {
    if (this.sendError) {
      throw this.sendError;
    }
    this.sent.push(message);
  }

  // disconnect counts local attempts to close the port.
  disconnect() {
    this.disconnectCount += 1;
  }

  // receive delivers a host message without assuming it is valid.
  receive(message: unknown) {
    this.onMessage.emit(message, this.asPort());
  }

  // remoteDisconnect simulates the host closing the connection.
  remoteDisconnect() {
    this.onDisconnect.emit(this.asPort());
  }
}
