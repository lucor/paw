// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialResult } from "./browser-protocol.ts";
import {
  type FillPlan,
  type FocusedFillPlan,
  isCurrentDocument,
  validateFocusedFill,
  validateLoginForm,
} from "./form-validation.ts";

/**
 * fillFields validates the plan before writing and stops at the first failed
 * write or invalidated target.
 * Each event can run page handlers before the next write.
 */
export function fillFields(
  plan: FillPlan | FocusedFillPlan,
  credentials: CredentialResult,
): "filled" | "unsafe" | "partial" | "write_failed" | "cancelled" {
  const valid = validateFill(plan, credentials, 0);
  console.debug("[Paw Fill] before_write_valid", valid);
  if (!valid) return "unsafe";
  for (const [index, { input, field }] of plan.targets.entries()) {
    const value = credentials[field];
    // The deadline may have passed while the browser checked the layout.
    if (!isCurrentDocument(plan.context)) return "cancelled";
    if (!value) {
      console.debug("[Paw Fill] missing", field);
      return index === 0 ? "unsafe" : "partial";
    }
    console.debug("[Paw Fill] write", field);
    input.value = value;
    if (input.value !== value) {
      console.debug("[Paw Fill] write_rejected", field);
      return "write_failed";
    }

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
      // Only a rejected value is clearly reportable. Validation also covers security checks.
      if (input.value !== value) {
        console.debug("[Paw Fill] event_rejected", field, type);
        return "write_failed";
      }
      if (!validateFill(plan, credentials, index + 1)) {
        console.debug("[Paw Fill] event_invalidated", field, type);
        return "partial";
      }
    }
    console.debug("[Paw Fill] write_ok", field);
  }
  return "filled";
}

// validateFill checks the selected plan against the expected values at this point in the write.
function validateFill(
  plan: FillPlan | FocusedFillPlan,
  credentials: CredentialResult,
  written: number,
) {
  return "login" in plan
    ? validateLoginForm(plan, credentials, written)
    : validateFocusedFill(plan, credentials, written);
}
