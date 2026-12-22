// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"errors"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
)

// browserConsentMessageWidth gives the consent copy room to wrap in a compact dialog.
const browserConsentMessageWidth = 316

// browserConsent holds one dialog and a buffered result channel. The buffer lets
// the Fyne thread send a result without waiting for the agent.
type browserConsent struct {
	dialog *dialog.ConfirmDialog
	done   chan browserConsentResult
	escape *desktop.CustomShortcut
}

// browserConsentResult holds the GUI generation or an error code.
type browserConsentResult struct {
	generation uint64
	code       string
}

// authorizeBrowserForAgent sends the synchronous agent request to the Fyne
// thread and waits for a result. The context limits how long the agent waits
// for the GUI.
func (a *app) authorizeBrowserForAgent(ctx context.Context, generation uint64, browserName string) (uint64, string) {
	request := &browserConsent{done: make(chan browserConsentResult, 1)}
	fyne.Do(func() { a.beginBrowserConsent(ctx, request, generation, browserName) })
	select {
	case result := <-request.done:
		return result.generation, result.code
	case <-ctx.Done():
		code := browserContextCode(ctx)
		fyne.Do(func() { a.finishBrowserConsent(request, browserConsentResult{code: code}) })
		return 0, code
	}
}

// browserContextCode returns a browser error code for timeout or cancellation.
// Internal errors stay private.
func browserContextCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browser.CodeAuthorizationTimeout
	}
	return browser.CodeAuthorizationCancelled
}

// beginBrowserConsent runs on the Fyne thread and checks current vault state.
func (a *app) beginBrowserConsent(ctx context.Context, request *browserConsent, generation uint64, browserName string) {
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
	case code != "" && code != browser.CodeNoEligibleVault:
		request.done <- browserConsentResult{code: code}
		return
	case code == "" && generation != 0 && generation == a.browserGeneration:
		// Each login search must read the saved preference and current unlocked
		// vaults again. Earlier consent does not replace these checks.
		request.done <- browserConsentResult{generation: generation}
		return
	}

	a.win.Show()
	a.win.RequestFocus()
	if !eligible {
		// The user can unlock in Paw and click Connect again to request consent.
		request.done <- browserConsentResult{code: browser.CodeNoEligibleVault}
		return
	}

	message := newText(browserName+" wants to connect to Paw.\n\nAllow access to the names of browser-enabled vaults and to login data from those that are unlocked?", bodyStyle)
	// Resize the label first so its minimum height accounts for line wrapping.
	message.Resize(fyne.NewSize(browserConsentMessageWidth, message.MinSize().Height))
	content := container.NewGridWrap(fyne.NewSize(browserConsentMessageWidth, message.MinSize().Height), message)
	request.dialog = dialog.NewCustomConfirm(
		"Browser authorization",
		"Allow",
		"Deny",
		content,
		func(allowed bool) { a.resolveBrowserConsent(ctx, request, allowed) },
		a.win,
	)
	a.browserConsent = request
	request.escape = &desktop.CustomShortcut{KeyName: fyne.KeyEscape}
	a.win.Canvas().AddShortcut(request.escape, func(fyne.Shortcut) {
		a.finishBrowserConsent(request, browserConsentResult{code: browser.CodeAuthorizationCancelled})
	})
	request.dialog.Show()
}

// browserOperationBusy blocks consent while another interactive operation
// uses the GUI.
func (a *app) browserOperationBusy() bool {
	return a.syncRun != nil || a.attachmentBusy || a.pendingLock || a.deletingVault ||
		a.passwordChange != nil || a.cancelAgentUnlock != nil ||
		a.win.Canvas().Overlays().Top() != nil
}

// browserRequestContextCode returns the browser code for a timeout or cancellation.
func browserRequestContextCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browser.CodeRequestTimeout
	}
	return browser.CodeAuthorizationRequired
}

// browserRequestState checks shared GUI state and reads the current vault catalog once.
// It runs on the Fyne thread because it reads GUI-owned state. Every request
// repeats these checks because consent does not freeze vault settings or state.
func (a *app) browserRequestState(ctx context.Context, generation uint64) ([]model.VaultInfo, string) {
	if a.browserStopped || generation == 0 || generation != a.browserGeneration {
		return nil, browser.CodeAuthorizationRequired
	}
	if ctx.Err() != nil {
		return nil, browserRequestContextCode(ctx)
	}
	if a.browserConsent != nil || a.browserOperationBusy() {
		return nil, browser.CodeApplicationBusy
	}
	vaults, err := a.storage.Vaults()
	if ctx.Err() != nil {
		return nil, browserRequestContextCode(ctx)
	}
	if err != nil {
		a.invalidateBrowserAuthorization()
		return nil, browser.CodeIntegrationUnavailable
	}
	available, _ := a.browserVaultAvailability(vaults)
	if available {
		return vaults, ""
	}
	// Consent is useful only while a current catalog vault remains unlocked.
	a.invalidateBrowserAuthorization()
	return nil, browser.CodeAuthorizationRequired
}

// resolveBrowserConsent checks vault access again on the Fyne thread before
// accepting Allow.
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

// finishBrowserConsent finishes the pending dialog only if it is still current.
// It runs on the Fyne thread.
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

// cancelBrowserConsent dismisses a request when GUI state becomes invalid.
func (a *app) cancelBrowserConsent() {
	if request := a.browserConsent; request != nil {
		a.finishBrowserConsent(request, browserConsentResult{code: browser.CodeAuthorizationCancelled})
	}
}

// invalidateBrowserAuthorization changes the GUI generation when unlocked
// vaults disappear.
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

// browserVaultAvailability checks unlocked vaults in the current catalog.
// Any unlocked vault keeps existing consent valid. Initial consent also needs
// one unlocked vault with browser integration enabled.
func (a *app) browserVaultAvailability(vaults []model.VaultInfo) (available, eligible bool) {
	for _, info := range vaults {
		if a.unlockedVault[info.ID] != nil {
			available = true
			eligible = eligible || info.BrowserIntegrationEnabled
		}
	}
	return available, eligible
}

// browserVaultEligibility checks whether initial consent can start.
// It needs an unlocked vault with browser integration enabled. A catalog read
// error or no unlocked vaults clears consent; a preference change alone does not.
func (a *app) browserVaultEligibility() (bool, string) {
	vaults, err := a.storage.Vaults()
	if err != nil {
		a.invalidateBrowserAuthorization()
		return false, browser.CodeIntegrationUnavailable
	}
	available, eligible := a.browserVaultAvailability(vaults)
	if !available {
		a.invalidateBrowserAuthorization()
		return false, browser.CodeNoEligibleVault
	}
	return eligible, ""
}

// removeUnlockedVault keeps consent while another vault stays unlocked, even
// if browser integration is disabled for that vault.
func (a *app) removeUnlockedVault(vaultID string) {
	delete(a.unlockedVault, vaultID)
	if len(a.unlockedVault) == 0 {
		a.invalidateBrowserAuthorization()
	} else if a.browserConsent != nil || a.browserGeneration != 0 {
		a.browserVaultEligibility()
	}
}
