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
) {
  if (!validateFill(plan, credentials, 0)) return false;
  for (const [index, { input, field }] of plan.targets.entries()) {
    const value = credentials[field];
    // The deadline may have passed while the browser checked the layout.
    if (!value || !isCurrentDocument(plan.context)) return false;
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
      if (!validateFill(plan, credentials, index + 1)) return false;
    }
  }
  return true;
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
