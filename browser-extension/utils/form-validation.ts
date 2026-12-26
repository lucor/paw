// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField, CredentialResult } from "./browser-protocol.ts";
import {
  concealedSelector,
  detectLoginForm,
  isRendered,
  type LoginForm,
  parseAutocomplete,
} from "./form-detection.ts";

// failed records only fixed validation codes on the short-circuited failure path.
function failed(code: string): false {
  console.debug("[Paw Fill]", code);
  return false;
}

// FillContext binds validation to the document captured before the start message.
export type FillContext = {
  originalDocument: Document;
  url: string;
  origin: string;
  expires: number;
  signal: AbortSignal;
};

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
 * FillPlan records the validated login, submission destinations and write order
 * before Paw requests credentials. A populated username is for validation
 * only. Revalidation must never replace an input reference.
 */
export type FillPlan = {
  context: FillContext;
  login: LoginForm;
  destinations: string[];
  targets: FillTarget[];
  populatedUsername?: FillTarget & {
    value: string;
  };
};

// focusedInputTypes lists the HTML input types allowed for each manual credential.
const focusedInputTypes: Record<CredentialField, readonly string[]> = {
  username: [
    "text",
    "email",
  ],
  password: [
    "password",
    "text",
  ],
  totp: [
    "text",
    "tel",
    "number",
    "password",
  ],
};

// focusedConstraints lists additional HTML value constraints that must stay unchanged.
const focusedConstraints = [
  "min",
  "max",
  "step",
  "minlength",
  "pattern",
  "multiple",
  "required",
];

// FocusedFillPlan records one selected input and its original form and constraints.
export type FocusedFillPlan = {
  context: FillContext;
  form: HTMLFormElement | null;
  destinations: string[];
  constraints: (string | null)[];
  targets: [
    FillTarget,
  ];
};

/**
 * isCurrentDocument checks the original document, URL, origin and deadline.
 * A document can have an opaque origin even when its URL uses HTTPS.
 */
export function isCurrentDocument({
  originalDocument,
  signal,
  url,
  origin,
  expires,
}: FillContext) {
  return (
    (!signal.aborted || failed("aborted")) &&
    (Date.now() < expires || failed("expired")) &&
    (window === window.top || failed("subframe")) &&
    (document === originalDocument || failed("document_changed")) &&
    (originalDocument.defaultView === window || failed("window_changed")) &&
    (originalDocument.visibilityState === "visible" ||
      failed("document_hidden")) &&
    (location.href === url || failed("url_changed")) &&
    (location.protocol === "https:" || failed("not_https")) &&
    (location.origin === origin || failed("location_origin")) &&
    (window.origin === origin || failed("window_origin"))
  );
}

/**
 * prepareFill checks submission safety and records the original automatic fill targets.
 * A populated username is retained for validation. Populated passwords or OTPs
 * block retrieval, as do mixed sections, unusable inputs and plans with no writes.
 */
export function prepareFill(
  context: FillContext,
  login: LoginForm,
): FillPlan | undefined {
  if (
    !isCurrentDocument(context) ||
    (login.form?.isConnected === false && !failed("form_detached"))
  )
    return;
  const destinations = submissionDestinations(context, login.form);
  if (!destinations) return;
  const targets: FillTarget[] = [];
  let populatedUsername: FillPlan["populatedUsername"];
  let section: string | undefined;
  for (const field of [
    "username",
    "password",
    "totp",
  ] as const) {
    const input = login[field];
    if (!input) continue;
    const hint = parseAutocomplete(input);
    if (!hint) {
      console.debug("[Paw Fill] invalid_hint");
      return;
    }
    if (section !== undefined && section !== hint.section) {
      console.debug("[Paw Fill] mixed_sections");
      return;
    }
    section = hint.section;
    const value = input.value;
    const mode = field === "username" && value ? "validate" : "write";
    if (!isEligible(context.originalDocument, input, mode)) return;
    const target = recordTarget(field, input);
    if (value) {
      if (field !== "username" && !failed("already_populated")) return;
      console.debug("[Paw Fill] retain_username");
      populatedUsername = {
        ...target,
        value,
      };
    } else {
      targets.push(target);
    }
  }
  if (
    (!targets.length && !failed("no_writes")) ||
    !hasSafeMethods(context, login.form, targets)
  )
    return;
  return {
    context,
    login,
    destinations,
    targets,
    populatedUsername,
  };
}

// prepareFocusedFill checks submission safety and records only the active input.
export function prepareFocusedFill(
  context: FillContext,
  field: CredentialField,
): FocusedFillPlan | undefined {
  const { originalDocument } = context;
  const input = originalDocument.activeElement;
  if (!(input instanceof HTMLInputElement)) {
    console.debug("[Paw Fill] focus_not_input");
    return;
  }
  if (
    (input.getRootNode() !== originalDocument && !failed("focus_wrong_root")) ||
    (!focusedInputTypes[field].includes(input.type) &&
      !failed("focus_wrong_type")) ||
    (input.value && !failed("focus_populated")) ||
    !isEligible(originalDocument, input)
  )
    return;
  const form = input.form;
  console.debug("[Paw Fill] focused_form", !!form);
  const destinations = submissionDestinations(context, form);
  const targets: FocusedFillPlan["targets"] = [
    recordTarget(field, input),
  ];
  if (!destinations || !hasSafeMethods(context, form, targets)) return;
  return {
    context,
    form,
    destinations,
    constraints: focusedConstraints.map((name) => input.getAttribute(name)),
    targets,
  };
}

// recordTarget captures the input reference and the constraints common to both fills.
function recordTarget(
  field: CredentialField,
  input: HTMLInputElement,
): FillTarget {
  return {
    field,
    input,
    type: input.type,
    autocomplete: input.getAttribute("autocomplete"),
    maxLength: input.maxLength,
  };
}

/**
 * isEligible requires every input to remain in the original document.
 * Only write targets need to be visible and editable because Paw compares
 * a retained username without interacting with the input.
 */
function isEligible(
  originalDocument: Document,
  input: HTMLInputElement,
  mode: "write" | "validate" = "write",
) {
  return (
    (input.isConnected || failed("detached")) &&
    (input.ownerDocument === originalDocument || failed("owner_document")) &&
    (mode === "validate" ||
      ((!input.matches(":disabled") || failed("disabled")) &&
        (!input.readOnly || failed("readonly")) &&
        (!input.closest(concealedSelector) || failed("concealed")) &&
        (isRendered(input) || failed("not_rendered")) &&
        (intersectsViewport(input.getBoundingClientRect()) ||
          failed("outside_viewport"))))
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
 * A formless step has no HTML destinations. Every declared destination must
 * use HTTPS. Exact origin matching authorizes the document that receives the
 * credentials, where page scripts can already read the inserted values.
 */
function submissionDestinations(
  { originalDocument, url }: FillContext,
  form: HTMLFormElement | null,
): string[] | undefined {
  if (!form) return [];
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
    if (parsed.protocol !== "https:" && !failed("unsafe_destination")) return;
  }
  return urls;
}

/**
 * hasSafeMethods blocks password and code writes if the form or any associated
 * submitter explicitly declares GET, which can put credentials in the URL.
 */
function hasSafeMethods(
  { originalDocument }: FillContext,
  form: HTMLFormElement | null,
  targets: readonly FillTarget[],
) {
  if (!form || targets.every(({ field }) => field === "username")) return true;

  // Named form controls can shadow form properties and methods.
  if (!isSafeMethod(Element.prototype.getAttribute.call(form, "method")))
    return failed("unsafe_method");
  const submitters = originalDocument.querySelectorAll<
    HTMLInputElement | HTMLButtonElement
  >("input[formmethod],button[formmethod]");
  for (const button of submitters) {
    if (
      button.form === form &&
      (button.type === "submit" || button.type === "image") &&
      !isSafeMethod(button.getAttribute("formmethod"))
    )
      return failed("unsafe_override");
  }
  return true;
}

/**
 * isSafeMethod checks the declared attribute. Missing or invalid methods can
 * default to GET, but Paw never submits the form or predicts how scripts send it.
 */
function isSafeMethod(attribute: string | null) {
  return attribute?.toLowerCase() !== "get";
}

/**
 * validateLoginForm rejects unsafe methods, changed destinations and ambiguous or replaced controls.
 * Detection runs again only to compare references. Writes always use the original targets.
 * A retained username must keep its original value and match the credential
 * exactly once credentials are available.
 */
export function validateLoginForm(
  plan: FillPlan,
  credentials?: CredentialResult,
  written = 0,
) {
  const { context, login, populatedUsername } = plan;
  if (
    !isCurrentDocument(context) ||
    (login.form?.isConnected === false && !failed("form_detached"))
  )
    return false;
  const live = detectLoginForm(context.originalDocument);
  if (
    !live ||
    (live.form !== login.form && !failed("form_identity")) ||
    (live.username !== login.username && !failed("username_identity")) ||
    (live.password !== login.password && !failed("password_identity")) ||
    (live.totp !== login.totp && !failed("totp_identity")) ||
    (live.submit !== login.submit && !failed("submit_identity"))
  )
    return false;
  if (
    !hasUnchangedDestinations(context, login.form, plan.destinations) ||
    !hasSafeMethods(context, login.form, plan.targets)
  )
    return false;

  if (populatedUsername) {
    if (!isUnchangedTarget(context, populatedUsername, login.form, "validate"))
      return false;
    const retained = populatedUsername.value;
    if (populatedUsername.input.value !== retained)
      return failed("username_changed");
    if (credentials && credentials.username !== retained) {
      const username = credentials.username;
      console.debug(
        "[Paw Fill]",
        "username_mismatch",
        "same_length",
        username?.length === retained.length,
        "case_insensitive_match",
        username?.toLowerCase() === retained.toLowerCase(),
        "trimmed_match",
        username?.trim() === retained.trim(),
        "trimmed_case_insensitive_match",
        username?.trim().toLowerCase() === retained.trim().toLowerCase(),
        "nfc_match",
        username?.normalize("NFC") === retained.normalize("NFC"),
      );
      return false;
    }
  }

  for (const [index, target] of plan.targets.entries()) {
    if (!isUnchangedTarget(context, target, login.form)) return false;
    // value is absent during the preflight check of the empty form.
    const value = credentials?.[target.field];
    if (credentials && !canWriteValue(target, value)) return false;
    // Earlier writes must survive page handlers. Later fields must still be empty.
    const expected = index < written ? value : "";
    if (target.input.value !== expected) return failed("value_changed");
  }
  return true;
}

// validateFocusedFill rechecks the focused input and its form before and during writes.
export function validateFocusedFill(
  plan: FocusedFillPlan,
  credentials?: CredentialResult,
  written = 0,
) {
  const {
    context,
    form,
    targets: [target],
  } = plan;
  const { input, field } = target;
  // value is checked against input constraints once Paw returns credentials.
  const value = credentials?.[field];
  return (
    isCurrentDocument(context) &&
    isUnchangedTarget(context, target, form) &&
    (input.getRootNode() === context.originalDocument ||
      failed("root_changed")) &&
    (context.originalDocument.activeElement === input ||
      failed("focus_changed")) &&
    focusedConstraints.every(
      (name, index) =>
        input.getAttribute(name) === plan.constraints[index] ||
        failed("constraint_changed"),
    ) &&
    hasUnchangedDestinations(context, form, plan.destinations) &&
    hasSafeMethods(context, form, plan.targets) &&
    (!credentials || canWriteValue(target, value)) &&
    (input.value === (written ? value : "") || failed("focused_value_changed"))
  );
}

// hasUnchangedDestinations checks that all original submission URLs remain valid and unchanged.
function hasUnchangedDestinations(
  context: FillContext,
  form: HTMLFormElement | null,
  original: string[],
) {
  const destinations = submissionDestinations(context, form);
  return (
    destinations !== undefined &&
    (destinations.length === original.length || failed("destination_count")) &&
    destinations.every(
      (destination, index) =>
        destination === original[index] || failed("destination_changed"),
    )
  );
}

/**
 * isUnchangedTarget requires the original input to remain eligible and keep
 * its form association and recorded constraints. The original plan determines
 * its role even if the page changes its visibility or editability.
 */
function isUnchangedTarget(
  context: FillContext,
  target: FillTarget,
  form: HTMLFormElement | null,
  mode: "write" | "validate" = "write",
) {
  const { input } = target;
  return (
    (input.form === form || failed("form_changed")) &&
    (input.type === target.type || failed("type_changed")) &&
    (input.getAttribute("autocomplete") === target.autocomplete ||
      failed("autocomplete_changed")) &&
    (input.maxLength === target.maxLength || failed("maxlength_changed")) &&
    isEligible(context.originalDocument, input, mode)
  );
}

/**
 * canWriteValue checks limits such as field length before writing.
 * This helps avoid filling only some fields. The value is checked again after the write.
 */
function canWriteValue(target: FillTarget, value: string | undefined) {
  if (typeof value !== "string" || !value) return failed("missing_credential");
  if (/[\r\n]/.test(value)) return failed("line_break");
  if (target.type === "email" && value.trim() !== value)
    return failed("email_format");
  if (target.type === "number" && !/^\d+$/.test(value))
    return failed("number_format");
  return (
    target.maxLength < 0 ||
    value.length <= target.maxLength ||
    failed("too_long")
  );
}
