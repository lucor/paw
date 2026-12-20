// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField } from "./browser-protocol.ts";

/**
 * LoginForm holds the original form and its unambiguous credential fields.
 * An absent field needs no credential. The submit control is present only
 * when exactly one control can submit the form.
 */
export type LoginForm = {
  form: HTMLFormElement;
  username?: HTMLInputElement;
  password?: HTMLInputElement;
  totp?: HTMLInputElement;
  submit?: HTMLInputElement | HTMLButtonElement;
};

/**
 * detectLoginForm returns one login or undefined if any field is ambiguous,
 * incompatible or belongs to a competing form. Document order includes
 * external controls associated through the form attribute.
 */
export function detectLoginForm(page: Document): LoginForm | undefined {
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
