// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"os"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

// TestBrowserAuthorizationDialog exercises consent and navigation through MakeApp.
func TestBrowserAuthorizationDialog(t *testing.T) {
	for _, themeName := range []string{model.ThemeLight, model.ThemeDark} {
		t.Run(themeName, func(t *testing.T) {
			driver := fynetest.NewApp()
			t.Cleanup(driver.Quit)
			store, err := storage.NewFileStorage(test.TempDir(t))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			vault := test.CreateVaultWithPassword(t, store, "Personal", "test password")
			require.NoError(t, store.SetVaultBrowserIntegration(vault.Accounts[0].ID, true))
			require.NoError(t, store.UpdateSettings(func(settings *model.Settings) error {
				settings.Theme = themeName
				return nil
			}))

			var window fyne.Window
			var gui agent.GUICallbacks
			var unlock *UnlockVault
			fyne.DoAndWait(func() {
				window = driver.NewWindow("Paw")
				content, callbacks := MakeApp(store, window)
				gui = callbacks
				window.SetContent(content)
				window.Resize(fyne.NewSize(440, 500))
				window.Show()
				for _, object := range fynetest.LaidOutObjects(content) {
					if view, ok := object.(*UnlockVault); ok {
						unlock = view
						break
					}
				}
			})
			t.Cleanup(func() { fyne.DoAndWait(window.Close) })
			require.NotNil(t, unlock)
			var unlocked <-chan struct{}
			fyne.DoAndWait(func() {
				unlock.password.SetText("test password")
				fynetest.Tap(unlock.button)
				unlocked = unlock.unlockDone
			})
			select {
			case <-unlocked:
			case <-time.After(5 * time.Second):
				t.Fatal("vault did not unlock")
			}

			var granted uint64
			for _, name := range []string{"Firefox", browser.DefaultBrowserName} {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				t.Cleanup(cancel)
				result := make(chan browserConsentResult, 1)
				go func() {
					generation, code := gui.AuthorizeBrowser(ctx, 0, name)
					result <- browserConsentResult{generation: generation, code: code}
				}()
				var overlay fyne.CanvasObject
				require.Eventually(t, func() bool {
					fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
					return overlay != nil
				}, 5*time.Second, 10*time.Millisecond)
				var labels []string
				buttons := make(map[string]*widget.Button)
				gallery := screenshotGallery{outputDir: os.Getenv("PAW_BROWSER_AUTH_SCREENSHOTS")}
				fyne.DoAndWait(func() {
					for _, object := range fynetest.LaidOutObjects(overlay) {
						switch widget := object.(type) {
						case *widget.Label:
							labels = append(labels, widget.Text)
						case *widget.Button:
							buttons[widget.Text] = widget
						}
					}
					if gallery.outputDir != "" && name == "Firefox" {
						gallery.capture(window, "browser-authorization-"+themeName+".png")
					}
				})
				require.NoError(t, gallery.err)
				expectedRequest := name + " wants to connect to Paw."
				if name == browser.DefaultBrowserName {
					expectedRequest = "A browser wants to connect to Paw."
				}
				require.ElementsMatch(t, []string{
					"Browser authorization",
					expectedRequest + "\n\nWhile connected, it can see the names of browser-enabled vaults and access their logins, including passwords and OTP codes, whenever those vaults are unlocked.\n\nOnly allow requests you initiated.",
				}, labels)
				require.Len(t, buttons, 2)
				require.NotNil(t, buttons["Allow"])
				require.NotNil(t, buttons["Deny"])
				action := "Deny"
				if themeName == model.ThemeLight && name == "Firefox" {
					action = "Allow"
				}
				fyne.DoAndWait(func() { fynetest.Tap(buttons[action]) })
				response := <-result
				cancel()
				if action == "Allow" {
					require.NotZero(t, response.generation)
					granted = response.generation
					require.Empty(t, response.code)
				} else {
					require.Zero(t, response.generation)
					require.Equal(t, browser.CodeAuthorizationDenied, response.code)
				}
			}
			if granted != 0 {
				// Navigate from a real search result after consent, without a website.
				login, err := model.NewLogin("Example", "saved-user", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
				require.NoError(t, err)
				require.NoError(t, store.StoreItem(vault, login))
				found, code := gui.SearchBrowser(t.Context(), granted, browser.SearchParams{})
				require.Empty(t, code)
				require.Len(t, found.Logins, 1)
				require.NotNil(t, gui.ViewLogin)
				require.Empty(t, gui.ViewLogin(t.Context(), granted, browser.LoginViewParams{
					VaultID: found.Logins[0].VaultID,
					ItemID:  found.Logins[0].ItemID,
				}))
				var detail []string
				fyne.DoAndWait(func() {
					detail = auditTexts(window.Content())
					fynetest.Tap(findIconButtonByLabel(t, window.Content(), "Back"))
				})
				require.Contains(t, detail, "saved-user")

				// A vault added after consent must be resolved from the live catalog.
				target := test.CreateVault(t, store, "New vault")
				id := target.Accounts[0].ID
				require.NoError(t, store.SetVaultBrowserIntegration(id, true))
				require.NotNil(t, gui.OpenVault)
				require.Empty(t, gui.OpenVault(t.Context(), granted, browser.VaultOpenParams{VaultID: id}))
				var shown string
				fyne.DoAndWait(func() {
					for _, object := range fynetest.LaidOutObjects(window.Content()) {
						if view, ok := object.(*UnlockVault); ok {
							shown = view.info.ID
						}
					}
				})
				require.Equal(t, id, shown)
			}
		})
	}
}
