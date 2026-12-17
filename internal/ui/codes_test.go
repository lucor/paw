// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestCodesViewCountCopyNavigationAndClear(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(codeCountLabel(count), func(t *testing.T) {
			application := fynetest.NewTempApp(t)
			window := fynetest.NewTempWindow(t, nil)
			opener := &testCodeEntryOpener{}
			entries := make([]codesEntry, count)
			for index := range entries {
				entries[index] = codesEntry{Title: "GitHub", Subtitle: "dev@example.com", ItemID: fmt.Sprintf("entry-%d", index), Icon: icons.Globe, Credential: testTOTPCredential()}
			}
			view := newCodesView(t.Context(), entries, opener)
			window.SetContent(view.View)
			window.Resize(fyne.NewSize(440, 720))
			require.Contains(t, auditTexts(view.View), codeCountLabel(count))
			require.Contains(t, auditTexts(view.View), "GitHub")
			require.Contains(t, auditTexts(view.View), "dev@example.com")
			require.Len(t, view.entries, count)
			display := firstCodeDisplay(view)
			require.NotNil(t, display)

			var copyButton *iconButton
			var progress *widget.ProgressBar
			var rows []*ActionRow
			var loginPreview *iconPreview
			for _, object := range fynetest.LaidOutObjects(view.View) {
				switch object := object.(type) {
				case *iconButton:
					if object.AccessibilityLabel() == "Copy verification code" {
						copyButton = object
					}
				case *widget.ProgressBar:
					progress = object
				case *ActionRow:
					rows = append(rows, object)
				case *iconPreview:
					loginPreview = object
				}
			}
			require.NotNil(t, loginPreview)
			require.NotNil(t, loginPreview.initial)
			require.Equal(t, "G", loginPreview.initial.Text)
			require.NotNil(t, copyButton)
			require.NotNil(t, progress)
			require.Len(t, rows, count)
			require.Regexp(t, `^[0-9]+s$`, progress.TextFormatter())
			fynetest.Tap(copyButton)
			require.Regexp(t, `^[0-9]{6}$`, application.Clipboard().Content())
			require.Empty(t, opener.opened, "copying a code must not navigate to the entry")
			fynetest.Tap(rows[0].button)
			require.Equal(t, "entry-0", opener.opened)

			view.Clear()
			require.Empty(t, display.Value())
			require.Empty(t, display.settings.Secret)
		})
	}
}

func TestCodesSectionReusesVaultHeaderAndHidesAddAction(t *testing.T) {
	fynetest.NewTempApp(t)
	codes := newCodesView(t.Context(), []codesEntry{{Title: "GitHub", Credential: testTOTPCredential()}}, nil)
	options := entryListFixture()
	options.Codes = codes.View
	view := NewEntryList(options)
	fynetest.NewTempWindow(t, view)
	navigation := findPilotNavigation(t, view)
	renderer := fynetest.WidgetRenderer(navigation.buttons[1]).(*navigationButtonRenderer)
	require.Equal(t, icons.Codes, renderer.icon.Resource)
	require.Contains(t, renderer.icon.Resource.Name(), "/shield-ellipsis.png")
	fynetest.Tap(navigation.buttons[1].button)
	var vaultSelector, vaultActions, addHidden, loginResource, loginInitial bool
	for _, object := range fynetest.LaidOutObjects(view) {
		if row, ok := object.(*ActionRow); ok && row.title.Text == "GitHub" {
			loginResource = row.leading.Resource == icons.Login
		}
		if preview, ok := object.(*iconPreview); ok && preview.initial != nil {
			loginInitial = preview.initial.Text == "G"
		}
		if button, ok := object.(*iconButton); ok {
			switch button.AccessibilityLabel() {
			case "Select vault":
				vaultSelector = true
			case "Vault actions":
				vaultActions = true
			case "Add entry":
				addHidden = button.Hidden
			}
		}
	}
	require.True(t, vaultSelector)
	require.True(t, vaultActions)
	require.True(t, addHidden, "Codes must hide the Add entry action")
	require.True(t, loginResource)
	require.True(t, loginInitial, "Login rows use the title initial when no favicon is available")
	require.Equal(t, 1, navigation.Selected)
	require.True(t, navigation.buttons[1].selected)
	require.Equal(t, icons.CodesActive, renderer.icon.Resource)
	require.Equal(t, "lucide-active/shield-ellipsis.png", renderer.icon.Resource.Name())
	require.Contains(t, auditTexts(view), "Verification codes")
}

func TestCodesSearchFromVaultNavigation(t *testing.T) {
	application := test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	github := codeLoginFixture(t, "github", false)
	decoy := testTOTPCredential()
	decoy.Digits = 8
	require.NoError(t, github.SetTOTP(-1, decoy))
	loginName := "work@example.com"
	mail, err := model.NewLogin("Webmail", loginName, "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	mailTOTP := testTOTPCredential()
	mailTOTP.Secret = "GEZDGNBVGY3TQOJQ"
	mailTOTP.Username = "mail-authenticator"
	mailTOTP.Issuer = "external-issuer"
	require.NoError(t, mail.SetTOTP(-1, mailTOTP))
	originalSubtitle := "Imported account"
	mail.Subtitle = &originalSubtitle
	mail.Tags = []string{"Accounts team"}
	mail.Metadata.Favicon = darkFaviconFixture()
	plain := codeLoginFixture(t, "Plain login", false)
	plain.Tags = mail.Tags
	for _, login := range []*model.Item{mail, github, plain} {
		require.NoError(t, store.StoreItem(vault, login))
	}
	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
	}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	var content fyne.CanvasObject
	var codes *codesView
	fyne.DoAndWait(func() {
		a.setVaultView(vault, vault.Accounts[0].ID)
		window.SetContent(a.main)
		window.Resize(fyne.NewSize(440, 720))
		content = a.main.Content
		codes = a.preparedCodes
	})
	navigation := findPilotNavigation(t, content)
	var entriesSearch *widget.Entry
	fyne.DoAndWait(func() {
		for _, object := range renderedObjects(content) {
			if entry, ok := object.(*widget.Entry); ok && entry.PlaceHolder == "Search entries…" {
				entriesSearch = entry
				break
			}
		}
	})
	require.NotNil(t, entriesSearch)
	fyne.DoAndWait(func() { entriesSearch.SetText("  WORK@EXAMPLE  ") })
	entryTexts := codesRenderedTexts(t, window)
	require.Contains(t, entryTexts, mail.Title)
	require.Contains(t, entryTexts, loginName)
	require.NotContains(t, entryTexts, github.Title)
	for _, query := range []string{originalSubtitle, mailTOTP.Username, mailTOTP.Issuer} {
		fyne.DoAndWait(func() { entriesSearch.SetText(query) })
		require.NotContains(t, codesRenderedTexts(t, window), mail.Title)
	}

	search := codesSearchEntry(t, codes.View)
	findMailRow := func() *codeRow {
		for _, object := range renderedObjects(codes.View) {
			if row, ok := object.(*codeRow); ok && row.header.title.Text == mail.Title {
				return row
			}
		}
		return nil
	}

	var clear *widget.Button
	var clearVisible bool
	var pending []string
	var pendingIcon fyne.Resource
	fyne.DoAndWait(func() {
		// The loader cannot apply results until this UI callback returns.
		fynetest.Tap(navigation.buttons[1].button)
		clear, _ = search.ActionItem.(*widget.Button)
		clearVisible = clear != nil && clear.Visible()
		fynetest.Type(search, "  WORK@EXAMPLE  ")
		pending = renderedTexts(codes.View)
		if row := findMailRow(); row != nil {
			pendingIcon = row.preview.icon.Resource
		}
	})
	waitForCodes(t, a)

	t.Run("search", func(t *testing.T) {
		require.NotNil(t, clear)
		require.False(t, clearVisible)
		require.Contains(t, pending, "…")
		require.Equal(t, mail.Metadata.Favicon, pendingIcon)
		loaded := codesRenderedTexts(t, window)
		for _, texts := range [][]string{pending, loaded} {
			require.Contains(t, texts, "1 code")
			require.Contains(t, texts, mail.Title)
			require.Contains(t, texts, loginName)
			require.NotContains(t, texts, github.Title)
			require.NotContains(t, texts, originalSubtitle)
			require.NotContains(t, texts, mailTOTP.Username)
			require.NotContains(t, texts, mailTOTP.Issuer)
		}

		fyne.DoAndWait(func() { search.SetText("GITHUB") })
		texts := codesRenderedTexts(t, window)
		require.Contains(t, texts, "1 code")
		require.Contains(t, texts, github.Title)
		require.NotContains(t, texts, mail.Title)

		fyne.DoAndWait(func() { search.SetText("TEAM") })
		texts = codesRenderedTexts(t, window)
		require.Contains(t, texts, "1 code")
		require.Contains(t, texts, mail.Title)
		require.NotContains(t, texts, github.Title)
		require.NotContains(t, texts, plain.Title)

		for _, query := range []string{originalSubtitle, mailTOTP.Username, mailTOTP.Issuer} {
			fyne.DoAndWait(func() { search.SetText(query) })
			texts = codesRenderedTexts(t, window)
			require.Contains(t, texts, "0 codes")
			require.Contains(t, texts, "No results found")
			require.NotContains(t, texts, "No verification codes")
		}
		test.TapUI(t, clear)
		texts = codesRenderedTexts(t, window)
		require.Contains(t, texts, "2 codes")
		require.Contains(t, texts, github.Title)
		require.Contains(t, texts, mail.Title)
		require.Less(t, slices.Index(texts, github.Title), slices.Index(texts, mail.Title), "Codes follows Entries title ordering")
	})
	t.Run("filtered row actions", func(t *testing.T) {
		var row *codeRow
		var icon fyne.Resource
		var credential cxf.TOTP
		var counter int64
		var copied string
		fyne.DoAndWait(func() {
			search.SetText(mail.Title)
			row = findMailRow()
			if row != nil {
				icon = row.preview.icon.Resource
				credential = row.display.settings
				fynetest.Tap(row.display.copy)
				counter = row.display.counter
				copied = application.Clipboard().Content()
			}
		})
		require.NotNil(t, row)
		require.Equal(t, mail.Metadata.Favicon, icon)
		require.Equal(t, mailTOTP, credential)
		period := int64(mailTOTP.Period)
		expected, err := otp.TOTPFromBase32(sha1.New, mailTOTP.Secret, time.Unix(counter*period, 0), int(period), int(mailTOTP.Digits))
		require.NoError(t, err)
		require.Equal(t, expected, copied)
		require.Same(t, a.main, test.WindowContent(t, window), "copy keeps Codes open")

		opener := &testCodeEntryOpener{}
		fyne.DoAndWait(func() {
			codes.opener = opener
			codes.list.Select(0)
			codes.opener = a
		})
		require.Equal(t, mail.ID, opener.opened)

		test.TapUI(t, row.header.button)
		detail := test.WindowContent(t, window)
		require.NotSame(t, a.main, detail)
		require.Contains(t, codesRenderedTexts(t, window), mail.Title)
		test.TapUI(t, uiIconButton(t, detail, "Back"))
		require.Same(t, a.main, test.WindowContent(t, window))
		texts := codesRenderedTexts(t, window)
		require.Contains(t, texts, "1 code")
		require.Contains(t, texts, mail.Title)
		require.NotContains(t, texts, github.Title)
	})
}

func codesSearchEntry(t testing.TB, view fyne.CanvasObject) *widget.Entry {
	t.Helper()
	var found *widget.Entry
	fyne.DoAndWait(func() {
		for _, object := range renderedObjects(view) {
			if entry, ok := object.(*widget.Entry); ok && entry.PlaceHolder == "Search codes…" && entry.Visible() {
				found = entry
				break
			}
		}
	})
	require.NotNil(t, found, "Codes search entry is visible")
	return found
}

func codesRenderedTexts(t testing.TB, window fyne.Window) []string {
	t.Helper()
	var texts []string
	fyne.DoAndWait(func() { texts = renderedTexts(window.Content()) })
	return texts
}

func TestCodesViewEmptyState(t *testing.T) {
	app := fynetest.NewTempApp(t)
	view := newCodesView(t.Context(), nil, nil)
	window := fynetest.NewTempWindow(t, view.View)
	window.Resize(fyne.NewSize(440, 720))
	window.Show()
	texts := auditTexts(view.View)
	require.Contains(t, texts, "0 codes")
	require.Contains(t, texts, "No verification codes")
	require.Contains(t, texts, "Verification codes from your login items will appear here.")
	for _, object := range fynetest.LaidOutObjects(view.View) {
		label, ok := object.(*widget.Label)
		if !ok {
			continue
		}
		switch label.Text {
		case "No verification codes":
			require.Equal(t, fyne.TextAlignCenter, label.Alignment)
			require.Equal(t, theme.SizeNameHeadingText, label.SizeName)
			position := app.Driver().AbsolutePositionForObject(label)
			require.Greater(t, position.Y, window.Canvas().Size().Height/3, "the empty message is centered in the available Codes content")
		case "Verification codes from your login items will appear here.":
			require.Equal(t, fyne.TextAlignCenter, label.Alignment)
			require.Equal(t, theme.SizeNameCaptionText, label.SizeName)
		}
	}
}

func TestCodesViewNarrowLayout(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
			view := newCodesView(t.Context(), []codesEntry{{
				Title:    "A very long verification service name that should wrap safely",
				Subtitle: "a.very.long.account.name@example.test", Icon: icons.Globe,
				Credential: testTOTPCredential(),
			}}, nil)
			window := fynetest.NewTempWindow(t, view.View)
			window.Show()
			window.Resize(fyne.NewSize(320, 620))
			var code *widget.Label
			var progress *widget.ProgressBar
			var copyButton *iconButton
			for _, object := range renderedObjects(view.View) {
				switch object := object.(type) {
				case *widget.Label:
					if regexp.MustCompile(`^[0-9]{3} [0-9]{3}$`).MatchString(object.Text) {
						code = object
					}
				case *widget.ProgressBar:
					progress = object
				case *iconButton:
					if object.AccessibilityLabel() == "Copy verification code" {
						copyButton = object
					}
				}
			}
			require.NotNil(t, code)
			require.NotNil(t, progress)
			require.NotNil(t, copyButton)
			require.Greater(t, progress.Size().Width, float32(0))
			require.InDelta(t, progress.MinSize().Height, progress.Size().Height, 0.1, "the progress bar keeps its native minimum height")
			progressCenter := app.Driver().AbsolutePositionForObject(progress).Y + progress.Size().Height/2
			copyCenter := app.Driver().AbsolutePositionForObject(copyButton).Y + copyButton.Size().Height/2
			require.InDelta(t, copyCenter, progressCenter, 3, "the native progress bar and Copy action should share a row")
			driver := app.Driver()
			codePosition := driver.AbsolutePositionForObject(code)
			progressPosition := driver.AbsolutePositionForObject(progress)
			copyPosition := driver.AbsolutePositionForObject(copyButton)
			require.GreaterOrEqual(t, progressPosition.X, codePosition.X+code.Size().Width)
			require.GreaterOrEqual(t, copyPosition.X, progressPosition.X+progress.Size().Width)
			require.LessOrEqual(t, copyPosition.X+copyButton.Size().Width, float32(320))
		})
	}
}

type testCodeEntryOpener struct{ opened string }

func (o *testCodeEntryOpener) openCodeEntry(itemID string) { o.opened = itemID }

func TestUnlockPreparesCodesAndLoadsThemWhenOpened(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	const password = "test vault password"
	vault := test.CreateVaultWithPassword(t, store, "Personal", password)
	login := codeLoginFixture(t, "GitHub", true)
	require.NoError(t, store.StoreItem(vault, login))

	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		vaultSection:  1, // Codes was selected before the vault locked.
		unlockedVault: make(map[string]*model.Vault),
	}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	var unlockView *UnlockVault
	fyne.DoAndWait(func() {
		a.setVaultViewByInfo(model.VaultInfo{
			ID:   vault.Accounts[0].ID,
			Name: "Personal",
		}, nil, nil)
		unlockView = a.main.Content.(*UnlockVault)
		unlockView.password.SetText(password)
		fynetest.Tap(unlockView.button)
	})
	waitForUnlock(t, unlockView)

	var content fyne.CanvasObject
	var prepared *codesView
	var preparedCount int
	var initiallyLoaded bool
	fyne.DoAndWait(func() {
		content = a.main.Content
		prepared = a.preparedCodes
		initiallyLoaded = a.codesView != nil
		if prepared != nil {
			preparedCount = len(prepared.entries)
			initiallyLoaded = initiallyLoaded || prepared.requests != nil
			for _, entry := range prepared.entries {
				initiallyLoaded = initiallyLoaded || entry.Credential.Secret != ""
			}
		}
	})
	require.NotNil(t, prepared)
	require.Equal(t, 1, preparedCount)
	require.False(t, initiallyLoaded)
	navigation := findPilotNavigation(t, content)
	var initialSection int
	fyne.DoAndWait(func() {
		initialSection = navigation.Selected
		fynetest.Tap(navigation.buttons[1].button)
	})
	require.Zero(t, initialSection)
	require.Same(t, prepared, waitForCodes(t, a))
	var texts []string
	fyne.DoAndWait(func() { texts = renderedTexts(a.main.Content) })
	require.Contains(t, texts, "1 code")
	require.Contains(t, texts, "GitHub")

	var released, entryCleared, displayCleared bool
	fyne.DoAndWait(func() {
		codes := a.codesView
		display := firstCodeDisplay(codes)
		fynetest.Tap(navigation.buttons[2].button)
		released = a.codesView == nil
		entryCleared = codes.entries[0].Credential.Secret == ""
		displayCleared = display != nil && display.settings.Secret == ""
	})
	require.True(t, released)
	require.True(t, entryCleared)
	require.True(t, displayCleared)
	fyne.DoAndWait(func() { fynetest.Tap(navigation.buttons[1].button) })
	require.Same(t, prepared, waitForCodes(t, a))
}

func TestCodesViewUsesActiveVaultAndLockClearsSecrets(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	firstLogin := codeLoginFixture(t, "GitHub", true)
	firstLogin.Metadata.Favicon = &model.Favicon{Host: "github.com"}
	secondLogin := codeLoginFixture(t, "Other login", false)
	workLogin := codeLoginFixture(t, "Work Git", true)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	firstVault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	secondVault := test.CreateVault(t, store, "Work", model.DefaultVaultAppearance())
	require.NoError(t, store.StoreItem(firstVault, firstLogin))
	require.NoError(t, store.StoreItem(firstVault, secondLogin))
	require.NoError(t, store.StoreItem(secondVault, workLogin))
	application := &app{win: window, main: container.NewVScroll(container.NewVBox()), storage: store, filter: make(map[string]*vaultFilterOptions), unlockedVault: map[string]*model.Vault{}}
	t.Cleanup(func() { fyne.DoAndWait(application.closeCodesView) })
	var content fyne.CanvasObject
	fyne.DoAndWait(func() {
		application.setVaultView(firstVault, firstVault.Accounts[0].ID)
		window.SetContent(application.main)
		window.Resize(fyne.NewSize(440, 720))
		content = application.main.Content
	})
	navigation := findPilotNavigation(t, content)
	fyne.DoAndWait(func() { navigation.Select(1) })
	firstCodes := waitForCodes(t, application)
	var firstTexts []string
	var firstCount int
	var firstIcon fyne.Resource
	var firstInitial string
	var firstDisplay *TOTPDisplay
	fyne.DoAndWait(func() {
		firstCount = len(firstCodes.entries)
		firstDisplay = firstCodeDisplay(firstCodes)
		firstTexts = auditTexts(firstCodes.View)
		firstIcon = firstCodes.entries[0].Icon
		for _, object := range fynetest.LaidOutObjects(firstCodes.View) {
			if preview, ok := object.(*iconPreview); ok && preview.initial != nil {
				firstInitial = preview.initial.Text
				break
			}
		}
	})
	require.Equal(t, 1, firstCount, "entries without TOTP are excluded")
	require.Contains(t, firstTexts, "1 code")
	require.Contains(t, firstTexts, "GitHub")
	require.Contains(t, firstTexts, "dev@example.com")
	require.Equal(t, icons.Login, firstIcon, "an empty favicon uses the login fallback icon")
	require.Equal(t, "G", firstInitial, "the production Codes view shows the Login initial")
	require.NotNil(t, firstDisplay)
	fyne.DoAndWait(func() { application.openCodeEntry(firstLogin.ID) })
	detail := test.WindowContent(t, window)
	require.NotSame(t, application.main, detail)
	test.TapUI(t, uiIconButton(t, detail, "Back"))
	require.Same(t, application.main, test.WindowContent(t, window), "Back restores the existing shell and scroll state")
	var returnedCodes *codesView
	var returnedSection int
	fyne.DoAndWait(func() {
		returnedCodes = application.codesView
		returnedSection = navigation.Selected
	})
	require.Same(t, firstCodes, returnedCodes)
	require.Equal(t, 1, returnedSection)

	var firstCleared bool
	fyne.DoAndWait(func() {
		application.setVaultView(secondVault, secondVault.Accounts[0].ID)
		firstCleared = firstDisplay.settings.Secret == ""
	})
	require.True(t, firstCleared, "switching vault clears the prior vault's TOTP")
	secondCodes := waitForCodes(t, application)
	var secondCount int
	var secondTexts []string
	var secondCleared bool
	var droppedPreparedView bool
	fyne.DoAndWait(func() {
		secondCount = len(secondCodes.entries)
		display := firstCodeDisplay(secondCodes)
		secondTexts = auditTexts(secondCodes.View)
		application.lockVault()
		secondCleared = display != nil && display.settings.Secret == ""
		droppedPreparedView = application.preparedCodes == nil
	})
	require.Equal(t, 1, secondCount)
	require.Contains(t, secondTexts, "1 code")
	require.Contains(t, secondTexts, "Work Git")
	require.True(t, secondCleared, "locking the vault clears its TOTP")
	require.True(t, droppedPreparedView, "locking the vault drops its prepared Codes view")
}

func renderedTexts(view fyne.CanvasObject) []string {
	var labels []string
	for _, object := range renderedObjects(view) {
		if label, ok := object.(*widget.Label); ok {
			labels = append(labels, label.Text)
		}
	}
	return labels
}

func firstCodeDisplay(view *codesView) *TOTPDisplay {
	for _, object := range renderedObjects(view.View) {
		if row, ok := object.(*codeRow); ok {
			return row.display
		}
	}
	return nil
}

func waitForCodes(t testing.TB, a *app) *codesView {
	t.Helper()
	var codes *codesView
	require.Eventually(t, func() bool {
		var ready bool
		fyne.DoAndWait(func() {
			codes = a.codesView
			if codes == nil {
				return
			}
			ready = len(codes.entries) == 0
			for _, object := range renderedObjects(codes.View) {
				if row, ok := object.(*codeRow); ok {
					if row.display.Value() == "" {
						ready = false
						return
					}
					ready = true
				}
			}
		})
		return ready
	}, 10*time.Second, time.Millisecond)
	return codes
}

func TestCodesDecryptsLoginsAsRowsBecomeVisible(t *testing.T) {
	test.NewSerializedTempApp(t)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	var firstID, middleID, lastID string
	for index := range 24 {
		login := codeLoginFixture(t, fmt.Sprintf("Login %02d", index), true)
		require.NoError(t, store.StoreItem(vault, login))
		switch index {
		case 0:
			firstID = login.ID
		case 12:
			middleID = login.ID
		case 23:
			lastID = login.ID
		}
	}
	plain := codeLoginFixture(t, "Login without TOTP", false)
	require.NoError(t, store.StoreItem(vault, plain))
	unusable := codeLoginFixture(t, "Login 00 with unusable TOTP", false)
	credential := testTOTPCredential()
	credential.Period = 0
	require.NoError(t, unusable.SetTOTP(-1, credential))
	require.NoError(t, store.StoreItem(vault, unusable))
	unindexedPlain := codeLoginFixture(t, "Unindexed login without TOTP", false)
	require.NoError(t, store.StoreItem(vault, unindexedPlain))
	writeUnindexedCodesFixture(t, store, vault, lastID, unindexedPlain.ID)
	reader := &observedLoginCodesStore{
		FileStorage: store,
		requests:    make(chan string, 26),
	}
	a := &app{vault: vault}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	window := fynetest.NewTempWindow(t, nil)
	options := entryListFixture()
	options.SetCodesVisible = func(visible bool) fyne.CanvasObject {
		a.closeCodesView()
		if visible {
			return a.openCodes(reader)
		}
		return nil
	}
	var main fyne.CanvasObject
	fyne.DoAndWait(func() {
		main = NewEntryList(options)
		window.SetContent(main)
		window.Resize(fyne.NewSize(440, 450))
	})
	navigation := findPilotNavigation(t, main)
	fyne.DoAndWait(func() { fynetest.Tap(navigation.buttons[1].button) })
	view := waitForCodes(t, a)
	initialReads := reader.reads()
	require.Contains(t, initialReads, firstID)
	require.NotContains(t, initialReads, unusable.ID)
	require.NotContains(t, initialReads, lastID)
	require.NotContains(t, initialReads, unindexedPlain.ID)
	require.Less(t, len(initialReads), 24)

	fyne.DoAndWait(view.list.ScrollToBottom)
	waitForCodes(t, a)
	laterReads := reader.reads()
	require.Contains(t, laterReads, lastID)
	require.Contains(t, laterReads, unindexedPlain.ID)
	require.NotContains(t, append(initialReads, laterReads...), plain.ID)
	require.NotContains(t, laterReads, unusable.ID)
	var texts []string
	fyne.DoAndWait(func() { texts = renderedTexts(view.View) })
	require.NotContains(t, texts, "Unindexed login without TOTP")

	reopened, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	periods := make(map[string]uint16)
	for _, summary := range reopened.Accounts[0].Items {
		if summary.ID == lastID || summary.ID == unindexedPlain.ID {
			period, indexed, err := model.LoginTOTPPeriod(&summary)
			require.NoError(t, err)
			require.True(t, indexed)
			periods[summary.ID] = period
		}
	}
	require.Equal(t, map[string]uint16{
		lastID:            30,
		unindexedPlain.ID: 0,
	}, periods)

	fyne.DoAndWait(view.list.ScrollToTop)
	waitForCodes(t, a)
	require.Empty(t, reader.reads(), "returning to loaded rows should reuse their codes")
	require.NotContains(t, append(initialReads, laterReads...), middleID)

	search := codesSearchEntry(t, main)
	fyne.DoAndWait(func() { search.SetText("Login 12") })
	waitForCodes(t, a)
	require.Equal(t, []string{middleID}, reader.reads(), "search loads the matching offscreen login")
	require.Contains(t, codesRenderedTexts(t, window), "Login 12")

	fyne.DoAndWait(func() {
		search.SetText("")
		view.list.ScrollToBottom()
	})
	require.Contains(t, codesRenderedTexts(t, window), "Login 23")
}

func TestCodesKeepsUnreadableUnindexedLogin(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	plain := codeLoginFixture(t, "Legacy plain", false)
	unreadable := codeLoginFixture(t, "Legacy unreadable", true)
	for _, item := range []*model.Item{plain, unreadable} {
		require.NoError(t, store.StoreItem(vault, item))
	}
	writeUnindexedCodesFixture(t, store, vault, plain.ID, unreadable.ID)
	hash, err := unreadable.StateHash()
	require.NoError(t, err)
	paths, err := filepath.Glob(filepath.Join(store.Root(), "storage", "*", "items", "*", hash+".age"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	require.NoError(t, os.WriteFile(paths[0], []byte("unreadable ciphertext"), 0o600))

	a := &app{vault: vault}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	fyne.DoAndWait(func() {
		window.SetContent(a.openCodes(store))
		window.Resize(fyne.NewSize(440, 720))
	})
	require.Eventually(t, func() bool {
		texts := codesRenderedTexts(t, window)
		return slices.Contains(texts, "Unavailable") && !slices.Contains(texts, plain.Title)
	}, 5*time.Second, 10*time.Millisecond)
	texts := codesRenderedTexts(t, window)
	require.Contains(t, texts, unreadable.Title)
	require.Contains(t, texts, "0 codes")
}

// writeUnindexedCodesFixture writes a vault index with some TOTP periods missing.
func writeUnindexedCodesFixture(t *testing.T, store *storage.FileStorage, vault *model.Vault, ids ...string) {
	t.Helper()
	for index := range vault.Accounts[0].Items {
		summary := &vault.Accounts[0].Items[index]
		if !slices.Contains(ids, summary.ID) {
			continue
		}
		var metadata map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(summary.Extensions[0], &metadata))
		delete(metadata, "totpPeriod")
		raw, err := json.Marshal(metadata, json.Deterministic(true))
		require.NoError(t, err)
		summary.Extensions[0] = raw
	}
	paths, err := filepath.Glob(filepath.Join(store.Root(), "storage", "*", "vault.age"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	var encrypted bytes.Buffer
	writer, err := vault.Key().Encrypt(&encrypted)
	require.NoError(t, err)
	require.NoError(t, json.MarshalWrite(writer, vault, json.Deterministic(true)))
	require.NoError(t, writer.Close())
	require.NoError(t, os.WriteFile(paths[0], encrypted.Bytes(), 0o600))
}

type observedLoginCodesStore struct {
	*storage.FileStorage
	requests chan string
}

func (s *observedLoginCodesStore) LoadLoginCodes(ctx context.Context, vault *model.Vault) (storage.LoginCodes, error) {
	for _, summary := range vault.Accounts[0].Items {
		s.requests <- summary.ID
	}
	return s.FileStorage.LoadLoginCodes(ctx, vault)
}

func (s *observedLoginCodesStore) reads() []string {
	var ids []string
	for len(s.requests) > 0 {
		ids = append(ids, <-s.requests)
	}
	return ids
}

func TestCodesNavigationRemainsAvailableWhileLoading(t *testing.T) {
	test.NewSerializedTempApp(t)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	require.NoError(t, store.StoreItem(vault, codeLoginFixture(t, "GitHub", true)))
	a := &app{vault: vault}
	reader := &slowLoginCodesStore{
		FileStorage: store,
		started:     make(chan struct{}),
		canceled:    make(chan struct{}),
	}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	options := entryListFixture()
	options.Settings = widget.NewLabel("Settings section")
	options.SetCodesVisible = func(visible bool) fyne.CanvasObject {
		a.closeCodesView()
		if !visible {
			return nil
		}
		return a.openCodes(reader)
	}
	var view fyne.CanvasObject
	fyne.DoAndWait(func() { view = NewEntryList(options) })
	fynetest.NewTempWindow(t, view)
	navigation := findPilotNavigation(t, view)
	fyne.DoAndWait(func() { fynetest.Tap(navigation.buttons[1].button) })
	select {
	case <-reader.started:
	case <-time.After(5 * time.Second):
		t.Fatal("Codes did not start loading")
	}
	require.Eventually(t, func() bool {
		var labels []string
		fyne.DoAndWait(func() { labels = renderedTexts(view) })
		return slices.Contains(labels, "GitHub") && slices.Contains(labels, "…")
	}, 5*time.Second, 10*time.Millisecond)

	var texts []string
	fyne.DoAndWait(func() {
		fynetest.Tap(navigation.buttons[2].button)
		texts = auditTexts(view)
	})
	require.Contains(t, texts, "Settings section")
	require.NotContains(t, texts, "…")
	select {
	case <-reader.canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("leaving Codes did not cancel its load")
	}
}

type slowLoginCodesStore struct {
	*storage.FileStorage
	started  chan struct{}
	canceled chan struct{}
}

func (s *slowLoginCodesStore) LoadLoginCodes(ctx context.Context, _ *model.Vault) (storage.LoginCodes, error) {
	close(s.started)
	select {
	case <-ctx.Done():
		close(s.canceled)
		return storage.LoginCodes{}, ctx.Err()
	case <-time.After(10 * time.Second):
		return storage.LoginCodes{}, fmt.Errorf("test login read timed out")
	}
}

func codeLoginFixture(t testing.TB, title string, withTOTP bool) *model.Item {
	t.Helper()
	item, err := model.NewLogin(title, "dev@example.com", "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	if withTOTP {
		credential := testTOTPCredential()
		credential.Username = "dev@example.com"
		raw, err := json.Marshal(credential, json.Deterministic(true))
		require.NoError(t, err)
		item.Credentials = append(item.Credentials, raw)
	}
	return item
}

func testTOTPCredential() cxf.TOTP {
	return cxf.TOTP{Type: cxf.CredentialTypeTOTP, Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: 6}
}
