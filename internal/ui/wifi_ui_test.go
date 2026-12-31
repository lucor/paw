// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	pawtest "go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestWiFiCategoryTemplateEditorAndIcons(t *testing.T) {
	appDriver := fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := pawtest.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	wifi, err := model.NewWiFi("Office", cxf.WiFi{
		Type:       cxf.CredentialTypeWiFi,
		SSID:       &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Office SSID"},
		Passphrase: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "private-value"},
	})
	require.NoError(t, err)
	note, err := model.NewNote("Note", "body")
	require.NoError(t, err)
	for _, item := range []*model.Item{wifi, note} {
		require.NoError(t, store.StoreItem(vault, item))
	}
	vaultID := vault.Accounts[0].ID
	application := &app{win: window, storage: store, vault: vault, vaultID: vaultID, unlockedVault: map[string]*model.Vault{vaultID: vault}, filter: map[string]*vaultFilterOptions{}}
	view := application.makeCurrentVaultView()
	window.SetContent(view)
	window.Resize(fyne.NewSize(440, 650))
	var category *widget.Label
	var list *widget.List
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(view) {
			if label, ok := object.(*widget.Label); ok && label.Text == "All items" {
				category = label
			}
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
			}
		}
	})
	require.NotNil(t, category)
	require.NotNil(t, list)
	chooseEntryCategory(t, appDriver, window, category, "Wi-Fi")
	require.Equal(t, 1, list.Length())
	require.Equal(t, model.WiFiItemType, application.filter[vaultID].ItemType)
	var visibleText string
	fyne.DoAndWait(func() { visibleText = strings.Join(auditTexts(view), "\n") })
	require.Contains(t, visibleText, "Office")
	require.NotContains(t, visibleText, "private-value")

	summary, err := wifi.Summary()
	require.NoError(t, err)
	require.Empty(t, summary.Credentials)
	require.Equal(t, icons.WiFi.Name(), summaryIcon(summary).Name())
	require.Equal(t, icons.WiFi.Name(), syncReviewItemIcon(model.WiFiItemType).Name())
	detail, err := NewEntryDetail(context.Background(), wifi, window, EntryDetailOptions{})
	require.NoError(t, err)
	var hasWiFiIcon bool
	fyne.DoAndWait(func() { hasWiFiIcon = containsIconResource(fynetest.LaidOutObjects(detail), icons.WiFi) })
	require.True(t, hasWiFiIcon)

	template, err := newItemTemplate(model.WiFiItemType)
	require.NoError(t, err)
	require.Equal(t, model.WiFiItemType, template.Metadata.Type)
	credential, index, err := template.WiFi()
	require.NoError(t, err)
	require.Zero(t, index)
	require.Equal(t, cxf.CredentialTypeWiFi, credential.Type)
	require.Nil(t, credential.SSID)
	require.Nil(t, credential.Passphrase)
	routed := application.makeEditItemView(template, true)
	var routedText []string
	fyne.DoAndWait(func() { routedText = auditTexts(routed) })
	require.Contains(t, routedText, "New Wi-Fi")
	editor, err := NewWiFiEditor(template, true)
	require.NoError(t, err)
	require.Equal(t, []string{"Title", "SSID", "Passphrase", "", ""}, formItemLabels(editor.form))
}
