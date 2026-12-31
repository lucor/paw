// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

const (
	aboutPageTitle          = "About Paw"
	aboutLicenseDescription = "Paw is free and open-source software, licensed under the GNU Affero General Public License v3.0 or later with the App Store Exception."
	aboutWebsiteURL         = "https://paw.pm"
	aboutLicenseURL         = "https://github.com/lucor/paw/blob/main/LICENSE"
	aboutExceptionURL       = "https://github.com/lucor/paw/blob/main/LICENSE-EXCEPTION"
	aboutThirdPartyURL      = "https://github.com/lucor/paw/blob/main/THIRD_PARTY_LICENSES"
	aboutSourceURL          = "https://github.com/lucor/paw"
	aboutIssueURL           = "https://github.com/lucor/paw/issues"
)

// NewAboutPawView builds the About page with Paw's shared secondary header and navigation rows.
func NewAboutPawView(window fyne.Window, back func()) fyne.CanvasObject {
	return newAboutPawView(back, func(target *url.URL) {
		if err := fyne.CurrentApp().OpenURL(target); err != nil {
			dialog.ShowError(err, window)
		}
	})
}

// showAboutPawView restores the previous screen when the user returns.
func (a *app) showAboutPawView(back fyne.CanvasObject) {
	if a.cancelAgentUnlock != nil {
		a.cancelAgentUnlock(errors.New("vault unlock cancelled"), true)
		back = a.win.Content()
	}
	a.clearUnlockPassword()
	// The desktop menu can interrupt enrollment. Back needs a fresh visit
	// because the previous row can no longer accept asynchronous results.
	if a.biometric != nil && a.biometric.current() {
		a.closeBiometricSetting()
		a.win.SetContent(NewAboutPawView(a.win, a.showVaultSettings))
		return
	}
	if back == nil {
		back = a.main
	}
	// restore returns to the previous screen and resumes any deferred availability check.
	restore := func() {
		a.win.SetContent(back)
		a.resumeVaultUnlock()
	}
	a.win.SetContent(NewAboutPawView(a.win, restore))
}

func newAboutPawView(back func(), openURL func(*url.URL)) fyne.CanvasObject {
	backButton := newIconButton("Back", icons.Back, back)
	backButton.Importance = widget.LowImportance
	header := newPageHeader(backButton, newText(aboutPageTitle, titleStyle), nil)

	logo := container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(64), widget.NewIcon(icons.Paw)))
	name := newText("Paw", itemTitleStyle)
	name.Alignment = fyne.TextAlignCenter
	version := newText("Version "+paw.Version(), captionStyle)
	version.Alignment = fyne.TextAlignCenter
	hero := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNameInnerPadding)), logo, name, version)
	description := newText(aboutLicenseDescription, bodyStyle)
	links := aboutLinkRows(openURL)
	content := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)),
		hero,
		description,
		widget.NewSeparator(),
		links,
	)
	return newSecondaryPage(header, nil, container.NewVScroll(content))
}

// aboutLinkRows builds the external links on the About page.
func aboutLinkRows(openURL func(*url.URL)) fyne.CanvasObject {
	links := []struct {
		label, target string
		icon          fyne.Resource
	}{
		{"Website", aboutWebsiteURL, icons.Globe},
		{"License", aboutLicenseURL, icons.Scale},
		{"App Store Exception", aboutExceptionURL, icons.Scale},
		{"Third-party licenses", aboutThirdPartyURL, icons.ScrollText},
		{"Source code", aboutSourceURL, icons.Code},
		{"Report an issue", aboutIssueURL, icons.Bug},
	}
	rows := make([]fyne.CanvasObject, 0, len(links)*2-1)
	for index, link := range links {
		if index > 0 {
			rows = append(rows, widget.NewSeparator())
		}
		target, _ := url.Parse(link.target)
		leading := navigationRowIcon(link.icon)
		rows = append(rows, newNavigationRowWithTrailingIcon(link.label, leading, icons.External, func() { openURL(target) }))
	}
	return container.NewVBox(rows...)
}
