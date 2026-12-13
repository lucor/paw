// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"errors"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"go.lucor.dev/paw/internal/browser"
)

// browserConsent owns one dialog and its single buffered result on the Fyne thread.
type browserConsent struct {
	dialog *dialog.ConfirmDialog
	done   chan browserConsentResult
	escape *desktop.CustomShortcut
}

// browserConsentResult carries either the GUI generation or an error code.
type browserConsentResult struct {
	generation uint64
	code       string
}

// authorizeBrowserForAgent bridges the synchronous agent request to the Fyne
// thread. Its context bounds the wait even if Fyne cannot service the queue.
func (a *app) authorizeBrowserForAgent(ctx context.Context, generation uint64) (uint64, string) {
	request := &browserConsent{done: make(chan browserConsentResult, 1)}
	fyne.Do(func() { a.beginBrowserConsent(ctx, request, generation) })
	select {
	case result := <-request.done:
		return result.generation, result.code
	case <-ctx.Done():
		code := browserContextCode(ctx)
		fyne.Do(func() { a.finishBrowserConsent(request, browserConsentResult{code: code}) })
		return 0, code
	}
}

// browserContextCode translates cancellation without exposing internal errors.
func browserContextCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browser.CodeAuthorizationTimeout
	}
	return browser.CodeAuthorizationCancelled
}

// beginBrowserConsent runs on the Fyne thread and checks current vault state.
func (a *app) beginBrowserConsent(ctx context.Context, request *browserConsent, generation uint64) {
	if ctx.Err() != nil {
		request.done <- browserConsentResult{code: browserContextCode(ctx)}
		return
	}
	if a.browserStopped {
		request.done <- browserConsentResult{code: browser.CodeIntegrationUnavailable}
		return
	}
	if a.browserConsent != nil || a.browserOperationBusy() {
		request.done <- browserConsentResult{code: browser.CodeApplicationBusy}
		return
	}
	eligible, code := a.browserVaultEligibility()
	switch {
	case code != "":
		request.done <- browserConsentResult{code: code}
		return
	case generation != 0 && generation == a.browserGeneration:
		// Future login operations must independently check persisted
		// preferences and unlocked vaults on every request.
		request.done <- browserConsentResult{generation: generation}
		return
	case !eligible:
		request.done <- browserConsentResult{code: browser.CodeNoEligibleVault}
		return
	}

	request.dialog = dialog.NewConfirm(
		"Browser integration",
		"Allow this browser connection to access logins in unlocked vaults with browser integration enabled?",
		func(allowed bool) { a.resolveBrowserConsent(ctx, request, allowed) },
		a.win,
	)
	request.dialog.SetConfirmText("Allow")
	request.dialog.SetDismissText("Deny")
	a.browserConsent = request
	request.escape = &desktop.CustomShortcut{KeyName: fyne.KeyEscape}
	a.win.Canvas().AddShortcut(request.escape, func(fyne.Shortcut) {
		a.finishBrowserConsent(request, browserConsentResult{code: browser.CodeAuthorizationCancelled})
	})
	a.win.Show()
	a.win.RequestFocus()
	request.dialog.Show()
}

// browserOperationBusy rejects consent while another interactive operation owns the GUI.
func (a *app) browserOperationBusy() bool {
	return a.syncRun != nil || a.attachmentBusy || a.pendingLock || a.deletingVault ||
		a.passwordChange != nil || a.cancelAgentUnlock != nil ||
		a.win.Canvas().Overlays().Top() != nil
}

// resolveBrowserConsent rechecks eligibility on the Fyne thread before accepting Allow.
func (a *app) resolveBrowserConsent(ctx context.Context, request *browserConsent, allowed bool) {
	if a.browserConsent != request {
		return
	}
	// Fyne already hid the dialog before invoking the confirmation callback.
	request.dialog = nil
	result := browserConsentResult{}
	switch {
	case ctx.Err() != nil:
		result.code = browserContextCode(ctx)
	case !allowed:
		result.code = browser.CodeAuthorizationDenied
	case a.browserOperationBusy():
		result.code = browser.CodeApplicationBusy
	default:
		eligible, code := a.browserVaultEligibility()
		switch {
		case code != "":
			result.code = code
		case !eligible:
			result.code = browser.CodeNoEligibleVault
		default:
			if a.browserGeneration == 0 {
				a.browserGeneration++
			}
			result.generation = a.browserGeneration
		}
	}
	a.finishBrowserConsent(request, result)
}

// finishBrowserConsent completes only the currently owned dialog on the Fyne thread.
func (a *app) finishBrowserConsent(request *browserConsent, result browserConsentResult) {
	if a.browserConsent != request {
		return
	}
	// Hide invokes the dialog callback too. Clear ownership first so neither
	// that callback nor a queued Allow can complete the request again.
	a.browserConsent = nil
	a.win.Canvas().RemoveShortcut(request.escape)
	if request.dialog != nil {
		request.dialog.Hide()
	}
	request.done <- result
}

// cancelBrowserConsent dismisses a pending request when GUI state becomes invalid.
func (a *app) cancelBrowserConsent() {
	if request := a.browserConsent; request != nil {
		a.finishBrowserConsent(request, browserConsentResult{code: browser.CodeAuthorizationCancelled})
	}
}

// invalidateBrowserAuthorization advances the GUI generation when unlocked vaults disappear.
func (a *app) invalidateBrowserAuthorization() {
	a.browserGeneration++
	a.cancelBrowserConsent()
}

// stopBrowserAuthorization prevents further consent after the GUI stops.
func (a *app) stopBrowserAuthorization() {
	if !a.browserStopped {
		a.browserStopped = true
		a.invalidateBrowserAuthorization()
	}
}

// browserVaultEligibility reads persisted metadata and intersects it with the
// GUI's unlocked vaults. Catalog failures and loss of all available unlocked
// vaults invalidate consent. A preference change alone does not.
func (a *app) browserVaultEligibility() (bool, string) {
	vaults, err := a.storage.Vaults()
	if err != nil {
		a.invalidateBrowserAuthorization()
		return false, browser.CodeIntegrationUnavailable
	}
	var available, eligible bool
	for _, info := range vaults {
		if a.unlockedVault[info.ID] != nil {
			available = true
			eligible = eligible || info.BrowserIntegrationEnabled
		}
	}
	if !available {
		a.invalidateBrowserAuthorization()
		return false, browser.CodeNoEligibleVault
	}
	return eligible, ""
}

// removeUnlockedVault keeps consent alive when another available vault
// remains unlocked, even if that vault has browser integration disabled.
func (a *app) removeUnlockedVault(vaultID string) {
	delete(a.unlockedVault, vaultID)
	if len(a.unlockedVault) == 0 {
		a.invalidateBrowserAuthorization()
	} else if a.browserConsent != nil || a.browserGeneration != 0 {
		a.browserVaultEligibility()
	}
}
