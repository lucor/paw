// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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
  if (!validateFill(plan, credentials, 0)) return "unsafe";
  for (const [index, { input, field }] of plan.targets.entries()) {
    const value = credentials[field];
    // The deadline may have passed while the browser checked the layout.
    if (!isCurrentDocument(plan.context)) return "cancelled";
    if (!value) return index === 0 ? "unsafe" : "partial";
    input.value = value;
    if (input.value !== value) return "write_failed";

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
      if (input.value !== value) return "write_failed";
      if (!validateFill(plan, credentials, index + 1)) return "partial";
    }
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
