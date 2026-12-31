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
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func TestWiFiDetailRendersAndClearsPassphrase(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, err := model.NewWiFi("Network", cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Guest"},
		Passphrase:          &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "secret"},
		NetworkSecurityType: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "custom-security"},
		Hidden:              &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "false"},
	})
	require.NoError(t, err)
	credential, _, err := item.WiFi()
	require.NoError(t, err)
	fieldView, _ := detailWiFi(credential)
	fieldObjects := fieldView.(*fyne.Container).Objects
	for index, label := range []string{"SSID", "Passphrase", "Network security type", "Hidden network"} {
		var fieldText []string
		fyne.DoAndWait(func() { fieldText = auditTexts(fieldObjects[index]) })
		require.Contains(t, fieldText, label)
	}
	view, clear, err := newEntryDetailWithClear(context.Background(), item, window, EntryDetailOptions{})
	require.NoError(t, err)
	window.SetContent(view)
	texts := strings.Join(auditTexts(view), "\n")
	require.Contains(t, texts, "SSID")
	require.Contains(t, texts, "Guest")
	require.Contains(t, texts, "Network security type")
	require.Contains(t, texts, "custom-security")
	require.Contains(t, texts, "Hidden network")
	require.Contains(t, texts, "false")
	require.NotContains(t, texts, "secret")
	buttons := detailIconButtons(t, view)
	require.Contains(t, buttons, "Show Passphrase")
	fynetest.Tap(buttons["Copy SSID"])
	require.Equal(t, "Guest", fyne.CurrentApp().Clipboard().Content())
	fynetest.Tap(buttons["Copy Hidden network"])
	require.Equal(t, "false", fyne.CurrentApp().Clipboard().Content())
	fynetest.Tap(buttons["Copy Passphrase"])
	require.Equal(t, "secret", fyne.CurrentApp().Clipboard().Content())
	fynetest.Tap(buttons["Show Passphrase"])
	require.Contains(t, strings.Join(auditTexts(view), "\n"), "secret")
	clear()
	require.NotContains(t, strings.Join(auditTexts(view), "\n"), "secret")
	require.Equal(t, "Show Passphrase", buttons["Show Passphrase"].label)
}

func TestWiFiDetailOmitsAbsentAndEmptyFields(t *testing.T) {
	fynetest.NewTempApp(t)
	for _, credential := range []cxf.WiFi{
		{},
		{
			SSID:                &cxf.EditableField{Value: ""},
			Passphrase:          &cxf.EditableField{Value: ""},
			NetworkSecurityType: &cxf.EditableField{Value: ""},
			Hidden:              &cxf.EditableField{Value: ""},
		},
	} {
		view, secrets := detailWiFi(credential)
		require.Nil(t, view)
		require.Empty(t, secrets)
	}
}
