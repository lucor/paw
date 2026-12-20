// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * EventPort represents the listener set exposed by a WebExtension Port event.
 */
export class EventPort {
  listeners = new Set();

  addListener(listener) {
    this.listeners.add(listener);
  }

  removeListener(listener) {
    this.listeners.delete(listener);
  }

  emit(...args) {
    for (const listener of this.listeners) {
      listener(...args);
    }
  }
}

/**
 * FakePort represents a controllable Native Messaging Port for tests.
 */
export class FakePort {
  onMessage = new EventPort();
  onDisconnect = new EventPort();
  sent = [];
  disconnectCount = 0;
  sendError;

  postMessage(message) {
    if (this.sendError) {
      throw this.sendError;
    }
    this.sent.push(message);
  }

  disconnect() {
    this.disconnectCount += 1;
  }

  receive(message) {
    this.onMessage.emit(message);
  }

  remoteDisconnect() {
    this.onDisconnect.emit();
  }
}
