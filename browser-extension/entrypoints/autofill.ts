// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { type Browser, browser } from "wxt/browser";
import { defineUnlistedScript } from "wxt/utils/define-unlisted-script";
import {
  type DocumentOutcome,
  type FillStart,
  hasOptionalFillField,
  isFillId,
} from "../utils/autofill-messages.ts";
import {
  type CredentialField,
  type CredentialResult,
  isObject,
} from "../utils/browser-protocol.ts";
import { fillFields } from "../utils/field-filling.ts";
import { detectLoginForm } from "../utils/form-detection.ts";
import {
  type FillPlan,
  type FocusedFillPlan,
  isCurrentDocument,
  prepareFill,
  prepareFocusedFill,
  validateFocusedFill,
  validateLoginForm,
} from "../utils/form-validation.ts";
import { REQUEST_TIMEOUT_MS } from "../utils/native-messaging.ts";

export default defineUnlistedScript({
  // main returns the random listener identity through WXT's injection result.
  main() {
    return listenForFill(browser.runtime);
  },
});

// isStart accepts only the matching instance and a valid optional manual field.
function isStart(value: unknown, instanceId: string): value is FillStart {
  return (
    isObject(value) &&
    hasOptionalFillField(value, 6) &&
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
 * listenForFill watches the original page and keeps its plan local. An abandoned injection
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

  /**
   * cancel releases the listener and request. Timers pass undefined, while
   * explicit cleanup passes null to avoid reporting a timeout.
   */
  function cancel(event?: Event | null) {
    if (event) {
      const reason = event.type;
      switch (reason) {
        case "focusout":
        case "pagehide":
        case "pageshow":
        case "popstate":
        case "hashchange":
        case "visibilitychange":
        case "freeze":
        case "resume":
        case "navigate":
          console.debug("[Paw Fill] cancel", reason);
      }
    } else if (event === undefined && !signal.aborted)
      console.debug("[Paw Fill] deadline");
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
    respond: (status: DocumentOutcome) => void,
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
      console.debug("[Paw Fill] invalid_deadline");
      cancel(null);
      respond("cancelled");
      return;
    }
    clearTimeout(timeout);
    timeout = setTimeout(cancel, remaining);
    void fillDocument(message)
      .then(respond)
      .catch(() => {
        console.debug("[Paw Fill] response_channel_closed");
      });
    return true;
  }

  /**
   * fillDocument retains the automatic or focused target throughout search and retrieval.
   * After delivery, only local checks can stop writes. A later failure
   * cannot undo values the page saw.
   */
  async function fillDocument({
    id,
    url,
    origin,
    expires,
    field,
  }: FillStart): Promise<DocumentOutcome> {
    console.debug("[Paw Fill] document_start", field ?? "automatic");
    let writing = false;
    try {
      const context = {
        originalDocument,
        signal,
        url,
        origin,
        expires,
      };
      if (!isCurrentDocument(context)) return "cancelled";
      let plan: FillPlan | FocusedFillPlan | undefined;
      if (field === undefined) {
        const login = detectLoginForm(originalDocument, true);
        if (!login) return "unrecognized";
        plan = prepareFill(context, login);
      } else {
        plan = prepareFocusedFill(context, field);
      }
      if (!isCurrentDocument(context)) return "cancelled";
      if (!plan) return "unsafe";
      // Leaving the input ends the operation even if focus later returns.
      if (!("login" in plan)) {
        plan.targets[0].input.addEventListener("focusout", cancel, {
          signal,
          capture: true,
        });
      }
      const fields: CredentialField[] = [];
      if ("login" in plan && plan.populatedUsername) fields.push("username");
      for (const target of plan.targets) fields.push(target.field);
      const cancelled = Promise.withResolvers<false>();
      // stopWaiting releases the response channel when the document leaves.
      function stopWaiting() {
        cancelled.resolve(false);
      }
      signal.addEventListener("abort", stopWaiting, {
        once: true,
      });
      // checkTarget answers only the background operation that started this plan.
      function checkTarget(
        message: unknown,
        sender: Browser.runtime.MessageSender,
        respond: (valid: boolean) => void,
      ) {
        if (
          sender.id !== runtime.id ||
          sender.tab !== undefined ||
          !isObject(message) ||
          message.type !== "fill.check" ||
          message.id !== id ||
          !plan
        )
          return;
        const valid =
          "login" in plan ? validateLoginForm(plan) : validateFocusedFill(plan);
        console.debug("[Paw Fill] preflight", valid);
        respond(valid);
      }
      runtime.onMessage.addListener(checkTarget);
      // removeCheck releases the temporary listener even if the request never settles.
      function removeCheck() {
        runtime.onMessage.removeListener(checkTarget);
      }
      signal.addEventListener("abort", removeCheck, {
        once: true,
      });
      console.debug("[Paw Fill] request", ...fields);
      const response: Promise<unknown> = runtime.sendMessage({
        type: "fill.credentials",
        id,
        fields,
      });
      const reply = await Promise.race([
        response,
        cancelled.promise,
      ]);
      if (!isCurrentDocument(context)) return "cancelled";
      if (reply === false) {
        console.debug("[Paw Fill] denied");
        return "denied";
      }
      if (!isObject(reply)) {
        console.debug("[Paw Fill] invalid_reply");
        return "failed";
      }
      if (field !== undefined && Object.keys(reply).length !== 1) {
        console.debug("[Paw Fill] unexpected_fields");
        return "failed";
      }
      const credentials: CredentialResult = {};
      for (const field of fields) {
        const value = reply[field];
        if (typeof value !== "string") {
          console.debug("[Paw Fill] missing", field);
          return "failed";
        }
        credentials[field] = value;
      }
      console.debug("[Paw Fill] credentials_received");
      writing = true;
      const result = fillFields(plan, credentials);
      console.debug("[Paw Fill] write_result", result);
      return isCurrentDocument(context) ? result : "cancelled";
    } catch {
      console.debug("[Paw Fill] document_exception_writing", writing);
      if (signal.aborted) return "cancelled";
      return writing ? "partial" : "failed";
    } finally {
      cancel(null);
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
