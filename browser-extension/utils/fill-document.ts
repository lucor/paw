// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField, CredentialResult } from "./browser-protocol.ts";

/**
 * FillTarget pairs one requested credential with its original input.
 * The input must keep its type, autocomplete attribute and length limit.
 */
type FillTarget = {
  field: CredentialField;
  input: HTMLInputElement;
  type: string;
  autocomplete: string | null;
  maxLength: number;
};

/**
 * LoginForm holds the original form and its unambiguous credential fields.
 * An absent field needs no credential. The submit control is present only
 * when exactly one control can submit the form.
 */
type LoginForm = {
  form: HTMLFormElement;
  username?: HTMLInputElement;
  password?: HTMLInputElement;
  totp?: HTMLInputElement;
  submit?: HTMLInputElement | HTMLButtonElement;
};

/**
 * FillPlan records the validated form, submission destinations and write order
 * before Paw requests credentials. Revalidation must never replace a target.
 */
type FillPlan = {
  login: LoginForm;
  destinations: string[];
  targets: FillTarget[];
};

/**
 * fillDocument fills one login in the isolated world and returns only success
 * or failure. The page can read values already written, even if a later check
 * fails. All helpers must stay inside this function because executeScript
 * serializes it without its surrounding scope.
 */
export async function fillDocument(
  operationId: string,
  url: string,
  origin: string,
  expires: number,
): Promise<boolean> {
  const originalDocument = document;
  const lifetime = new AbortController();
  const { signal } = lifetime;
  const timeout = setTimeout(cancel, Math.max(0, expires - Date.now()));

  try {
    watchDocument();
    if (!isCurrentDocument()) return false;

    const login = detectLoginForm(originalDocument);
    if (!login) return false;
    const plan = prepareFill(login);
    if (!plan || !isCurrentDocument()) return false;

    const credentials = await getCredentials(plan.targets);
    if (!credentials || !validateLoginForm(plan, credentials)) return false;

    return fillFields(plan, credentials);
  } catch {
    // Return only failure status because browser errors can contain page details.
    return false;
  } finally {
    clearTimeout(timeout);
    cancel();
  }

  // cancel stops the wait for credentials and removes the page listeners.
  function cancel() {
    lifetime.abort();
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

  /**
   * isCurrentDocument checks the original document, URL, origin and deadline.
   * A document can have an opaque origin even when its URL uses HTTPS.
   */
  function isCurrentDocument() {
    return (
      !signal.aborted &&
      Date.now() < expires &&
      window === window.top &&
      document === originalDocument &&
      originalDocument.defaultView === window &&
      originalDocument.visibilityState === "visible" &&
      location.href === url &&
      location.protocol === "https:" &&
      location.origin === origin &&
      window.origin === origin
    );
  }

  /**
   * detectLoginForm returns one login or undefined if any field is ambiguous,
   * incompatible or belongs to a competing form. Document order includes
   * external controls associated through the form attribute.
   */
  function detectLoginForm(page: Document): LoginForm | undefined {
    const inputs = Array.from(page.getElementsByTagName("input"));
    const candidates = inputs.filter(isCredentialCandidate);
    const form = candidates[0]?.form;
    if (!form) return;

    const login: LoginForm = {
      form,
    };
    for (const input of candidates) {
      if (input.form !== form) return;
      const field = credentialField(input);
      if (!field || login[field]) return;
      login[field] = input;
    }

    const username = findUsernameField(login, inputs);
    if (username === false) return;
    return {
      ...login,
      username,
      submit: findSubmitButton(page, form),
    };
  }

  /**
   * credentialField returns the role of a credential candidate. Invalid hints,
   * incompatible types and new passwords must block the whole login.
   */
  function credentialField(
    input: HTMLInputElement,
  ): CredentialField | undefined {
    const purpose = parseAutocomplete(input)?.purpose;
    if (purpose === "username" && /^(text|email)$/.test(input.type))
      return "username";
    if (
      input.type === "password" &&
      (purpose === "" || purpose === "current-password")
    )
      return "password";
    if (
      purpose === "one-time-code" &&
      /^(text|tel|number|password)$/.test(input.type)
    )
      return "totp";
  }

  /**
   * findUsernameField prefers an explicit username. Without one, only a single
   * non-hidden text or email input before the password qualifies. A result of
   * false blocks unsafe guesses. A result of undefined means no username is needed.
   */
  function findUsernameField(login: LoginForm, inputs: HTMLInputElement[]) {
    if (login.username || !login.password) return login.username;
    let username: HTMLInputElement | undefined;
    const passwordIndex = inputs.indexOf(login.password);
    for (const [index, input] of inputs.entries()) {
      if (input.form !== login.form || !/^(text|email)$/.test(input.type))
        continue;
      if (input.closest("[hidden]")) continue;
      const purpose = parseAutocomplete(input)?.purpose;
      if (purpose === undefined) return false;
      if (purpose !== "" && purpose !== "email") continue;
      if (username || index > passwordIndex) return false;
      username = input;
    }
    return username;
  }

  /**
   * findSubmitButton returns the only submitter or undefined if there are none
   * or several. The form's elements collection omits image inputs.
   */
  function findSubmitButton(page: Document, form: HTMLFormElement) {
    let submit: LoginForm["submit"];
    for (const button of page.querySelectorAll<
      HTMLInputElement | HTMLButtonElement
    >("input,button")) {
      if (
        button.form !== form ||
        (button.type !== "submit" && button.type !== "image")
      )
        continue;
      if (submit) return;
      submit = button;
    }
    return submit;
  }

  /**
   * isCredentialCandidate includes invalid credential hints so a competing
   * form or a password change cannot be mistaken for a single login.
   */
  function isCredentialCandidate(input: HTMLInputElement) {
    const hint = input.getAttribute("autocomplete") ?? "";
    return (
      input.type === "password" ||
      /(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:\s|$)/i.test(
        hint,
      )
    );
  }

  /**
   * parseAutocomplete reads the section and purpose, allowing a final WebAuthn
   * token. Only ASCII whitespace separates tokens. An empty purpose permits
   * type-based detection. Unsupported token sequences return undefined.
   */
  function parseAutocomplete(input: HTMLInputElement) {
    const tokens = (input.getAttribute("autocomplete") ?? "")
      .toLowerCase()
      .split(/[\t\n\f\r ]+/)
      .filter(Boolean);
    if (
      !tokens.length ||
      (tokens.length === 1 && (tokens[0] === "on" || tokens[0] === "off"))
    ) {
      return {
        section: "",
        purpose: "",
      };
    }

    let section = "";
    if (tokens[0]?.startsWith("section-")) {
      if (tokens[0] === "section-") return;
      section = tokens[0];
      tokens.shift();
    }
    if (tokens.at(-1) === "webauthn") tokens.pop();
    const purpose = tokens[0];
    if (
      tokens.length !== 1 ||
      !purpose ||
      purpose === "on" ||
      purpose === "off" ||
      purpose === "webauthn" ||
      purpose.startsWith("section-")
    )
      return;
    return {
      section,
      purpose,
    };
  }

  /**
   * prepareFill checks destinations and saves the original field constraints.
   * Mixed sections, populated fields and unusable targets block retrieval.
   */
  function prepareFill(login: LoginForm): FillPlan | undefined {
    if (!login.form.isConnected) return;
    const destinations = submissionDestinations(login.form);
    if (!destinations) return;
    const targets: FillTarget[] = [];
    let section: string | undefined;
    for (const field of [
      "username",
      "password",
      "totp",
    ] as const) {
      const input = login[field];
      if (!input) continue;
      const hint = parseAutocomplete(input);
      if (!hint || (section !== undefined && section !== hint.section)) return;
      section = hint.section;
      if (input.value || !isEligible(input)) return;
      targets.push({
        field,
        input,
        type: input.type,
        autocomplete: input.getAttribute("autocomplete"),
        maxLength: input.maxLength,
      });
    }
    if (!targets.length) return;
    return {
      login,
      destinations,
      targets,
    };
  }

  // isEligible requires a visible, editable input in the original document.
  function isEligible(input: HTMLInputElement) {
    return (
      input.isConnected &&
      input.ownerDocument === originalDocument &&
      !input.matches(":disabled") &&
      !input.readOnly &&
      !input.closest("[hidden],[inert],[aria-hidden=true i]") &&
      input.checkVisibility({
        opacityProperty: true,
        visibilityProperty: true,
        contentVisibilityAuto: true,
      }) &&
      intersectsViewport(input.getBoundingClientRect())
    );
  }

  // intersectsViewport reports whether any input area is inside the viewport.
  function intersectsViewport(rect: DOMRect) {
    return (
      rect.width > 0 &&
      rect.height > 0 &&
      rect.right > 0 &&
      rect.bottom > 0 &&
      rect.left < window.innerWidth &&
      rect.top < window.innerHeight
    );
  }

  /**
   * submissionDestinations returns the form action and all associated overrides.
   * Every destination must use HTTPS and match the original origin, even when
   * the form has several submit buttons.
   */
  function submissionDestinations(form: HTMLFormElement): string[] | undefined {
    // Named form controls can shadow form properties and methods.
    const action = Element.prototype.getAttribute.call(form, "action");
    const urls = [
      action ? new URL(action, originalDocument.baseURI).href : url,
    ];
    const submitters = originalDocument.querySelectorAll<
      HTMLInputElement | HTMLButtonElement
    >("input[formaction],button[formaction]");
    for (const button of submitters) {
      if (button.form === form) urls.push(button.formAction);
    }
    for (const destination of urls) {
      const parsed = new URL(destination);
      if (parsed.protocol !== "https:" || parsed.origin !== origin) return;
    }
    return urls;
  }

  /**
   * validateLoginForm rejects changed destinations, replacement controls and new ambiguity.
   * Detection runs again only to compare references. Writes always use the original targets.
   */
  function validateLoginForm(
    plan: FillPlan,
    credentials: CredentialResult,
    written = 0,
  ) {
    const { login } = plan;
    if (!isCurrentDocument() || !login.form.isConnected) return false;
    const live = detectLoginForm(originalDocument);
    if (
      !live ||
      live.form !== login.form ||
      live.username !== login.username ||
      live.password !== login.password ||
      live.totp !== login.totp ||
      live.submit !== login.submit
    )
      return false;
    const destinations = submissionDestinations(login.form);
    if (!destinations || destinations.length !== plan.destinations.length)
      return false;
    for (const [index, destination] of destinations.entries()) {
      if (destination !== plan.destinations[index]) return false;
    }

    for (const [index, target] of plan.targets.entries()) {
      if (!isUnchangedTarget(target, login.form)) return false;
      const value = credentials[target.field];
      if (!canWriteValue(target, value)) return false;
      // Earlier writes must survive page handlers. Later fields must still be empty.
      const expected = index < written ? value : "";
      if (target.input.value !== expected) return false;
    }
    return true;
  }

  /**
   * isUnchangedTarget requires the original input to remain eligible and keep
   * its form association and recorded constraints.
   */
  function isUnchangedTarget(target: FillTarget, form: HTMLFormElement) {
    const { input } = target;
    return (
      input.form === form &&
      input.type === target.type &&
      input.getAttribute("autocomplete") === target.autocomplete &&
      input.maxLength === target.maxLength &&
      isEligible(input)
    );
  }

  /**
   * canWriteValue checks limits such as field length before writing.
   * This helps avoid filling only some fields. The value is checked again after the write.
   */
  function canWriteValue(target: FillTarget, value: string | undefined) {
    if (typeof value !== "string" || !value || /[\r\n]/.test(value))
      return false;
    if (target.type === "email" && value.trim() !== value) return false;
    if (target.type === "number" && !/^\d+$/.test(value)) return false;
    return target.maxLength < 0 || value.length <= target.maxLength;
  }

  /**
   * getCredentials requests only the planned fields for this operation.
   * Cancellation ends the wait with false even if the background never replies.
   */
  function getCredentials(targets: FillTarget[]) {
    // API describes the extension runtime without importing WXT into the injected function.
    type API = typeof import("wxt/browser").browser;
    // globals exposes the browser-specific runtime names in the isolated world.
    const globals = globalThis as typeof globalThis & {
      browser?: API;
      chrome: API;
    };
    const { runtime } = globals.browser ?? globals.chrome;
    // fields limits the request to credentials with validated targets.
    const fields: CredentialField[] = [];
    for (const target of targets) fields.push(target.field);
    const response = runtime.sendMessage({
      type: "fill.credentials",
      id: operationId,
      fields,
    }) as Promise<CredentialResult | false>;
    // cancelled lets the injected function finish without a background reply.
    const cancelled = new Promise<false>(watchCancellation);

    // watchCancellation handles both earlier cancellation and future aborts.
    function watchCancellation(resolve: (value: false) => void) {
      if (signal.aborted) return resolve(false);
      signal.addEventListener("abort", stopWaiting, {
        once: true,
      });

      // stopWaiting ends the request without exposing credentials.
      function stopWaiting() {
        resolve(false);
      }
    }
    return Promise.race([
      response,
      cancelled,
    ]);
  }

  /**
   * fillFields stops at the first failed write or invalidated form.
   * Each event can run page handlers before the next write.
   */
  function fillFields(plan: FillPlan, credentials: CredentialResult) {
    for (const [index, { input, field }] of plan.targets.entries()) {
      const value = credentials[field];
      // The deadline may have passed while the browser checked the layout.
      if (!value || !isCurrentDocument()) return false;
      input.value = value;
      if (input.value !== value) return false;

      // Page code can change fields during an event. Stop if that happens.
      for (const type of [
        "input",
        "change",
      ]) {
        input.dispatchEvent(
          new Event(type, {
            bubbles: true,
            composed: type === "input",
          }),
        );
        if (!validateLoginForm(plan, credentials, index + 1)) return false;
      }
    }
    return true;
  }
}
