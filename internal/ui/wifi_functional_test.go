// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestWiFiApplicationCreateEditReloadHistoryAndDiscard(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	var view fyne.CanvasObject
	fyne.DoAndWait(func() { view = application.main.Content })
	test.TapUI(t, uiIconButton(t, view, "Add entry"))
	test.TapMenuItem(t, window, "Wi-Fi")
	require.Contains(t, test.WindowText(t, window), "New Wi-Fi")
	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", "Office network")
	test.SetFormEntry(t, form, "SSID", "  Office\tSSID ")
	test.SetFormEntry(t, form, "Passphrase", "  private phrase\n")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Additional fields"))
	test.SetFormEntry(t, form, "Network security type", "vendor-custom")
	var hidden *widget.Select
	content := test.WindowContent(t, window)
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(content) {
			if candidate, ok := object.(*widget.Select); ok {
				hidden = candidate
				break
			}
		}
		if hidden != nil {
			hidden.SetSelected(wifiHiddenNo)
		}
	})
	require.NotNil(t, hidden)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	items, err := vault.FilterItems("Office network", model.WiFiItemType)
	require.NoError(t, err)
	require.Len(t, items, 1)
	created := loadFunctionalItem(t, store, vault, items[0].ID)
	credential, _, err := created.WiFi()
	require.NoError(t, err)
	require.Equal(t, "  Office\tSSID ", credential.SSID.Value)
	require.Equal(t, "  private phrase\n", credential.Passphrase.Value)
	require.Equal(t, "vendor-custom", credential.NetworkSecurityType.Value)
	require.Equal(t, "false", credential.Hidden.Value)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	require.Contains(t, test.WindowText(t, window), "Edit Wi-Fi")
	editForm := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, editForm, "SSID", "discarded change")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	overlay := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, overlay), "Discard changes?")
	test.TapUI(t, test.FindButton(t, overlay, "Discard"))
	reloaded := loadFunctionalItem(t, store, vault, created.ID)
	credential, _, err = reloaded.WiFi()
	require.NoError(t, err)
	require.Equal(t, "  Office\tSSID ", credential.SSID.Value)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	editForm = test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, editForm, "Network security type", cxf.WiFiNetworkSecurityTypeUnsecured)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	updated := loadFunctionalItem(t, store, vault, created.ID)
	credential, _, err = updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, "  Office\tSSID ", credential.SSID.Value)
	require.Equal(t, "  private phrase\n", credential.Passphrase.Value)
	history, err := updated.History()
	require.NoError(t, err)
	require.NotEmpty(t, history.Entries)
	require.Equal(t, "Office network", history.Entries[len(history.Entries)-1].Item.Title)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "History"))
	historyEntries := historyList(t, test.WindowContent(t, window))
	fyne.DoAndWait(func() { historyEntries.Select(0) })
	historical := test.WindowContent(t, window)
	require.Contains(t, test.ObjectText(t, historical), "Office network")
	test.TapUI(t, test.FindButton(t, historical, "Restore"))
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Restore"))
	restored := loadFunctionalItem(t, store, vault, created.ID)
	credential, _, err = restored.WiFi()
	require.NoError(t, err)
	require.Equal(t, "  Office\tSSID ", credential.SSID.Value)
	require.Equal(t, "vendor-custom", credential.NetworkSecurityType.Value)
	require.Equal(t, "false", credential.Hidden.Value)
}

func TestWiFiUnchangedSaveDoesNotCreateHistory(t *testing.T) {
	item, err := model.NewWiFi("Network", cxf.WiFi{
		Type:       cxf.CredentialTypeWiFi,
		SSID:       &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Office"},
		Passphrase: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "unchanged secret"},
	})
	require.NoError(t, err)
	a, store, vault, _ := openFunctionalEditor(t, item)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, a.win), "Save"))
	persisted := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, item.Credentials, persisted.Credentials)
	history, err := persisted.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries, "saving an unchanged Wi-Fi item must not create a history revision")
}
