// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialResult } from "./browser-protocol.ts";
import {
  type FillPlan,
  isCurrentDocument,
  validateLoginForm,
} from "./form-validation.ts";

/**
 * fillFields stops at the first failed write or invalidated form.
 * Each event can run page handlers before the next write.
 */
export function fillFields(plan: FillPlan, credentials: CredentialResult) {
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
      if (!validateLoginForm(plan, credentials, index + 1)) return false;
    }
  }
  return true;
}
