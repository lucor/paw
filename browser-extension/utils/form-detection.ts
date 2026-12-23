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
 * external controls associated through the form attribute. An explicit email
 * can supply the username only when there are no primary candidates.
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
    : inputs.filter(
        (input) =>
          /^(text|email)$/.test(input.type) &&
          parseAutocomplete(input)?.purpose === "email",
      );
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

  if (initial && !primary.length) console.debug("[Paw Fill] email_only");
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
 * isCredentialCandidate skips passwords reserved for a later step only
 * when both structural and visual concealment agree. Other purposes and
 * invalid hints still participate in ambiguity and safety checks.
 */
function isCredentialCandidate(input: HTMLInputElement, initial: boolean) {
  if (input.type === "password") {
    const purpose = parseAutocomplete(input)?.purpose;
    const candidate =
      (purpose !== "" && purpose !== "current-password") ||
      !input.closest(concealedSelector) ||
      isRendered(input);
    if (initial && !candidate) console.debug("[Paw Fill] ignored_auxiliary");
    return candidate;
  }
  const hint = input.getAttribute("autocomplete") ?? "";
  return /(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:\s|$)/i.test(
    hint,
  );
}

/**
 * parseAutocomplete reads the section and purpose, allowing a final WebAuthn
 * token. Only ASCII whitespace separates tokens. An empty purpose permits
 * type-based detection. Unsupported token sequences return undefined.
 */
export function parseAutocomplete(input: HTMLInputElement) {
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
