// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField, CredentialResult } from "./browser-protocol.ts";
import {
  detectLoginForm,
  type LoginForm,
  parseAutocomplete,
} from "./form-detection.ts";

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
 * FillPlan records the validated form, submission destinations and write order
 * before Paw requests credentials. Revalidation must never replace a target.
 */
export type FillPlan = {
  context: FillContext;
  login: LoginForm;
  destinations: string[];
  targets: FillTarget[];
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
 * prepareFill checks submission safety and records the original automatic fill targets.
 * Mixed sections, populated fields and unusable targets block retrieval.
 */
export function prepareFill(
  context: FillContext,
  login: LoginForm,
): FillPlan | undefined {
  if (!isCurrentDocument(context) || !login.form.isConnected) return;
  const destinations = submissionDestinations(context, login.form);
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
    if (input.value || !isEligible(context.originalDocument, input)) return;
    targets.push(recordTarget(field, input));
  }
  if (!targets.length || !hasSafeMethods(context, login.form, targets)) return;
  return {
    context,
    login,
    destinations,
    targets,
  };
}

// prepareFocusedFill checks submission safety and records only the active input.
export function prepareFocusedFill(
  context: FillContext,
  field: CredentialField,
): FocusedFillPlan | undefined {
  const { originalDocument } = context;
  const input = originalDocument.activeElement;
  if (
    !(input instanceof HTMLInputElement) ||
    input.getRootNode() !== originalDocument ||
    !focusedInputTypes[field].includes(input.type) ||
    input.value ||
    !isEligible(originalDocument, input)
  )
    return;
  const form = input.form;
  const destinations = form ? submissionDestinations(context, form) : [];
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

// isEligible requires a visible, editable input in the original document.
function isEligible(originalDocument: Document, input: HTMLInputElement) {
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
function submissionDestinations(
  { originalDocument, url, origin }: FillContext,
  form: HTMLFormElement,
): string[] | undefined {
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
 * hasSafeMethods reports whether the form's methods permit filling the targets.
 * The form method applies when submitting without a submitter or with a
 * submitter that omits formmethod. Each associated override must also be safe.
 */
function hasSafeMethods(
  { originalDocument }: FillContext,
  form: HTMLFormElement | null,
  targets: readonly FillTarget[],
) {
  if (!form || targets.every(({ field }) => field === "username")) return true;

  // Named form controls can shadow form properties and methods.
  if (!isSafeMethod(Element.prototype.getAttribute.call(form, "method")))
    return false;
  const submitters = originalDocument.querySelectorAll<
    HTMLInputElement | HTMLButtonElement
  >("input[formmethod],button[formmethod]");
  for (const button of submitters) {
    if (
      button.form === form &&
      (button.type === "submit" || button.type === "image") &&
      !isSafeMethod(button.getAttribute("formmethod"))
    )
      return false;
  }
  return true;
}

// isSafeMethod allows POST and dialog. Missing form methods and invalid values default to GET.
function isSafeMethod(attribute: string | null) {
  const method = attribute?.toLowerCase();
  return method === "post" || method === "dialog";
}

/**
 * validateLoginForm rejects unsafe methods, changed destinations and ambiguous or replaced controls.
 * Detection runs again only to compare references. Writes always use the original targets.
 * Without credentials it checks the empty targets before account selection.
 */
export function validateLoginForm(
  plan: FillPlan,
  credentials?: CredentialResult,
  written = 0,
) {
  const { context, login } = plan;
  if (!isCurrentDocument(context) || !login.form.isConnected) return false;
  const live = detectLoginForm(context.originalDocument);
  if (
    !live ||
    live.form !== login.form ||
    live.username !== login.username ||
    live.password !== login.password ||
    live.totp !== login.totp ||
    live.submit !== login.submit
  )
    return false;
  if (
    !hasUnchangedDestinations(context, login.form, plan.destinations) ||
    !hasSafeMethods(context, login.form, plan.targets)
  )
    return false;

  for (const [index, target] of plan.targets.entries()) {
    if (!isUnchangedTarget(context, target, login.form)) return false;
    // value is absent during the preflight check of the empty form.
    const value = credentials?.[target.field];
    if (credentials && !canWriteValue(target, value)) return false;
    // Earlier writes must survive page handlers. Later fields must still be empty.
    const expected = index < written ? value : "";
    if (target.input.value !== expected) return false;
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
    input.getRootNode() === context.originalDocument &&
    context.originalDocument.activeElement === input &&
    focusedConstraints.every(
      (name, index) => input.getAttribute(name) === plan.constraints[index],
    ) &&
    (!form || hasUnchangedDestinations(context, form, plan.destinations)) &&
    hasSafeMethods(context, form, plan.targets) &&
    (!credentials || canWriteValue(target, value)) &&
    input.value === (written ? value : "")
  );
}

// hasUnchangedDestinations checks that all original submission URLs remain valid and unchanged.
function hasUnchangedDestinations(
  context: FillContext,
  form: HTMLFormElement,
  original: string[],
) {
  const destinations = submissionDestinations(context, form);
  return (
    destinations !== undefined &&
    destinations.length === original.length &&
    destinations.every((destination, index) => destination === original[index])
  );
}

/**
 * isUnchangedTarget requires the original input to remain eligible and keep
 * its form association and recorded constraints.
 */
function isUnchangedTarget(
  context: FillContext,
  target: FillTarget,
  form: HTMLFormElement | null,
) {
  const { input } = target;
  return (
    input.form === form &&
    input.type === target.type &&
    input.getAttribute("autocomplete") === target.autocomplete &&
    input.maxLength === target.maxLength &&
    isEligible(context.originalDocument, input)
  );
}

/**
 * canWriteValue checks limits such as field length before writing.
 * This helps avoid filling only some fields. The value is checked again after the write.
 */
function canWriteValue(target: FillTarget, value: string | undefined) {
  if (typeof value !== "string" || !value || /[\r\n]/.test(value)) return false;
  if (target.type === "email" && value.trim() !== value) return false;
  if (target.type === "number" && !/^\d+$/.test(value)) return false;
  return target.maxLength < 0 || value.length <= target.maxLength;
}
