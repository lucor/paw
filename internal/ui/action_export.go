// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

// exportToFile opens the active vault's dedicated export view.
func (a *app) exportToFile() {
	if a.vault == nil {
		return
	}
	a.closeBiometricSetting()
	a.closePasswordAudit()
	a.win.SetContent(NewExportCredentialsView(a.win, a.storage, a.vault, ExportCredentialsOptions{
		Back:                      a.showVaultSettings,
		PasswordEstimatorDisabled: a.passwordEstimatorDisabled(),
	}))
}
