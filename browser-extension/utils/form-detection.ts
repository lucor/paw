// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField } from "./browser-protocol.ts";

/**
 * LoginForm holds unambiguous credential fields and their shared form association.
 * JavaScript-managed login steps may have no HTML form.
 * An absent field needs no credential. The submit control is present only
 * when exactly one control can submit the form.
 */
export type LoginForm = {
  form: HTMLFormElement | null;
  username?: HTMLInputElement;
  password?: HTMLInputElement;
  totp?: HTMLInputElement;
  submit?: HTMLInputElement | HTMLButtonElement;
};

/**
 * detectLoginForm returns one login or undefined if any field is ambiguous,
 * incompatible or belongs to a competing form. Document order includes
 * external controls associated through the form attribute. A single identifier
 * can supply the username when no primary candidates exist.
 */
export function detectLoginForm(
  page: Document,
  initial = false,
): LoginForm | undefined {
  const inputs = Array.from(page.getElementsByTagName("input"));
  const primary = inputs.filter((input) =>
    isCredentialCandidate(input, initial),
  );
  const candidates = primary.length
    ? primary
    : inputs.filter(isIdentifierCandidate);
  const first = candidates[0];
  if (!first) {
    console.debug("[Paw Fill] no_candidates");
    return;
  }
  const { form } = first;
  if (initial)
    console.debug("[Paw Fill] candidates_form", candidates.length, !!form);

  const login: LoginForm = {
    form,
  };
  for (const input of candidates) {
    if (input.form !== form) {
      console.debug("[Paw Fill] competing_forms");
      return;
    }
    const field = primary.length ? credentialField(input) : "username";
    if (!field) {
      console.debug("[Paw Fill] incompatible_role");
      return;
    }
    if (login[field]) {
      console.debug("[Paw Fill] duplicate", field);
      return;
    }
    if (initial) console.debug("[Paw Fill] role", field);
    login[field] = input;
  }

  if (initial && !primary.length) console.debug("[Paw Fill] identifier_only");
  const username = findUsernameField(login, inputs);
  if (username === false) {
    console.debug("[Paw Fill] ambiguous_username");
    return;
  }
  if (initial && username && !login.username)
    console.debug("[Paw Fill] fallback_username");
  return {
    ...login,
    username,
    submit: form ? findSubmitButton(page, form) : undefined,
  };
}

// isIdentifierCandidate matches explicit identifier hints on compatible inputs.
function isIdentifierCandidate(input: HTMLInputElement) {
  const purpose = parseAutocomplete(input)?.purpose;
  if (purpose === "email" || purpose === "webauthn")
    return /^(text|email)$/.test(input.type);
  return (
    (purpose === "tel" || purpose === "tel-national") &&
    /^(text|tel)$/.test(input.type)
  );
}

/**
 * credentialField returns the role of a credential candidate. Invalid hints,
 * incompatible types and new passwords must block the whole login.
 */
function credentialField(input: HTMLInputElement): CredentialField | undefined {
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
 * findUsernameField prefers an explicit username. Only an HTML form provides
 * the scope for a positional fallback before the password. A result of
 * false blocks unsafe guesses. A result of undefined means no username is needed.
 */
function findUsernameField(login: LoginForm, inputs: HTMLInputElement[]) {
  if (login.username || !login.form || !login.password) return login.username;
  let username: HTMLInputElement | undefined;
  const passwordIndex = inputs.indexOf(login.password);
  for (const [index, input] of inputs.entries()) {
    if (input.form !== login.form || !/^(text|email)$/.test(input.type))
      continue;
    if (input.closest("[hidden]")) continue;
    const purpose = parseAutocomplete(input)?.purpose;
    // Standalone webauthn is valid only for identifier-only steps.
    if (purpose === undefined || purpose === "webauthn") return false;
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

// concealedSelector matches controls or ancestors excluded from filling.
export const concealedSelector = "[hidden],[inert],[aria-hidden=true i]";

// isRendered checks visual presentation independently of viewport position.
export function isRendered(input: HTMLInputElement) {
  return input.checkVisibility({
    opacityProperty: true,
    visibilityProperty: true,
    contentVisibilityAuto: true,
  });
}

/**
 * isCredentialCandidate skips ordinary passwords hidden by layout, CSS
 * visibility or combined structural and visual concealment. Other purposes
 * and invalid hints still participate in ambiguity and safety checks.
 */
function isCredentialCandidate(input: HTMLInputElement, initial: boolean) {
  if (input.type === "password") {
    const purpose = parseAutocomplete(input)?.purpose;
    if (purpose !== "" && purpose !== "current-password") return true;
    /**
     * CSS visibility can hide a later step even when the box remains.
     * Opacity alone leaves the password interactive, so keep it for validation.
     */
    const auxiliary =
      !input.checkVisibility({
        visibilityProperty: true,
      }) ||
      (input.closest(concealedSelector) && !isRendered(input));
    if (initial && auxiliary) console.debug("[Paw Fill] ignored_auxiliary");
    return !auxiliary;
  }
  const hint = input.getAttribute("autocomplete") ?? "";
  return /(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:\s|$)/i.test(
    hint,
  );
}

/**
 * parseAutocomplete reads the section and purpose. WebAuthn can stand alone
 * or follow a purpose. Only ASCII whitespace separates tokens. An empty purpose permits
 * type-based detection. Unsupported token sequences return undefined.
 */
export function parseAutocomplete(input: HTMLInputElement) {
  const tokens = (input.getAttribute("autocomplete") ?? "")
    .toLowerCase()
    .split(/[\t\n\f\r ]+/)
    .filter(Boolean);
  // Some forms use standalone "true" like "on" without naming a field purpose.
  if (
    !tokens.length ||
    (tokens.length === 1 &&
      (tokens[0] === "on" || tokens[0] === "off" || tokens[0] === "true"))
  ) {
    return {
      section: "",
      purpose: "",
    };
  }

  if (tokens.length === 1 && tokens[0] === "webauthn") {
    return {
      section: "",
      purpose: "webauthn",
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
