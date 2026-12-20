// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { type Browser, browser } from "wxt/browser";
import { defineUnlistedScript } from "wxt/utils/define-unlisted-script";
import { type FillStart, isFillId } from "../utils/autofill-messages.ts";
import {
  type CredentialField,
  type CredentialResult,
  isObject,
} from "../utils/browser-protocol.ts";
import { fillFields } from "../utils/field-filling.ts";
import { detectLoginForm } from "../utils/form-detection.ts";
import {
  isCurrentDocument,
  prepareFill,
  validateLoginForm,
} from "../utils/form-validation.ts";
import { REQUEST_TIMEOUT_MS } from "../utils/native-messaging.ts";

export default defineUnlistedScript({
  // main returns the random listener identity through WXT's injection result.
  main() {
    return listenForFill(browser.runtime);
  },
});

// isStart rejects unrelated messages without claiming their response channel.
function isStart(value: unknown, instanceId: string): value is FillStart {
  return (
    isObject(value) &&
    Object.keys(value).length === 6 &&
    value.type === "fill.start" &&
    value.instanceId === instanceId &&
    isFillId(value.id) &&
    typeof value.url === "string" &&
    typeof value.origin === "string" &&
    typeof value.expires === "number" &&
    Number.isSafeInteger(value.expires)
  );
}

/**
 * listenForFill watches the original page immediately. An abandoned injection
 * cannot wait longer than one operation, even if the background disappears.
 */
function listenForFill(runtime: typeof browser.runtime) {
  const instanceId = crypto.randomUUID();
  const originalDocument = document;
  const lifetime = new AbortController();
  const { signal } = lifetime;
  const limit = Date.now() + REQUEST_TIMEOUT_MS;
  let timeout = setTimeout(cancel, REQUEST_TIMEOUT_MS);
  let consumed = false;
  watchDocument();
  runtime.onMessage.addListener(start);
  return instanceId;

  // cancel releases both the waiting listener and any pending credential request.
  function cancel() {
    clearTimeout(timeout);
    runtime.onMessage.removeListener(start);
    lifetime.abort();
  }

  /**
   * start consumes the matching message synchronously. Returning true keeps
   * the browser response channel open only for this instance.
   */
  function start(
    message: unknown,
    sender: Browser.runtime.MessageSender,
    respond: (status: boolean) => void,
  ) {
    if (
      consumed ||
      signal.aborted ||
      sender.id !== runtime.id ||
      sender.tab !== undefined ||
      !isStart(message, instanceId)
    )
      return;
    consumed = true;
    runtime.onMessage.removeListener(start);
    const remaining = message.expires - Date.now();
    if (remaining <= 0 || message.expires > limit) {
      cancel();
      respond(false);
      return;
    }
    clearTimeout(timeout);
    timeout = setTimeout(cancel, remaining);
    void fillDocument(message)
      .then(respond)
      .catch(() => {
        // Navigation can close the response channel.
      });
    return true;
  }

  /**
   * fillDocument returns only status. After credential delivery, only local
   * checks can stop writes. A later failure cannot undo values the page saw.
   */
  async function fillDocument({ id, url, origin, expires }: FillStart) {
    try {
      const context = {
        originalDocument,
        signal,
        url,
        origin,
        expires,
      };
      if (!isCurrentDocument(context)) return false;
      const login = detectLoginForm(originalDocument);
      if (!login) return false;
      const plan = prepareFill(context, login);
      if (!plan || !isCurrentDocument(context)) return false;
      const fields: CredentialField[] = [];
      for (const target of plan.targets) fields.push(target.field);
      const cancelled = Promise.withResolvers<false>();
      // stopWaiting releases the response channel when the document leaves.
      function stopWaiting() {
        cancelled.resolve(false);
      }
      signal.addEventListener("abort", stopWaiting, {
        once: true,
      });
      const response: Promise<unknown> = runtime.sendMessage({
        type: "fill.credentials",
        id,
        fields,
      });
      const reply = await Promise.race([
        response,
        cancelled.promise,
      ]);
      if (!isObject(reply)) return false;
      const credentials: CredentialResult = {};
      for (const field of fields) {
        const value = reply[field];
        if (typeof value !== "string") return false;
        credentials[field] = value;
      }
      return (
        validateLoginForm(plan, credentials) && fillFields(plan, credentials)
      );
    } catch {
      return false;
    } finally {
      cancel();
    }
  }

  /**
   * watchDocument listens for page changes that cancel the fill.
   * The current URL alone cannot tell us whether the tab left the page and came back.
   */
  function watchDocument() {
    for (const event of [
      "pagehide",
      "pageshow",
      "popstate",
      "hashchange",
      "visibilitychange",
      "freeze",
      "resume",
    ]) {
      window.addEventListener(event, cancel, {
        capture: true,
        signal,
      });
    }
    (
      window as Window & {
        navigation?: EventTarget;
      }
    ).navigation?.addEventListener("navigate", cancel, {
      signal,
    });
  }
}
