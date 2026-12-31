// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

const (
	wifiHiddenUnspecified = "Not specified"
	wifiHiddenYes         = "Yes"
	wifiHiddenNo          = "No"
)

// WiFiEditor provides the native form for creating or editing a Wi-Fi item.
type WiFiEditor struct {
	View       fyne.CanvasObject
	BackButton *iconButton
	SaveButton *widget.Button
	Title      *widget.Entry
	SSID       *widget.Entry
	Passphrase *widget.Entry
	Security   *widget.SelectEntry
	Hidden     *widget.Select

	item             *model.Item
	credential       cxf.WiFi
	credentialIndex  int
	initialTitle     string
	initialFields    [3]string
	initialHidden    string
	titleError       *widget.Label
	form             *widget.Form
	customFields     *customFieldsEditor
	customDisclosure *customFieldsDisclosure
	additional       *additionalFieldsDisclosure
	tags             *tagsEditor
}

// NewWiFiEditor builds the create or edit screen for a Wi-Fi item.
func NewWiFiEditor(item *model.Item, isNew bool) (*WiFiEditor, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.WiFiItemType {
		return nil, errors.New("item is not a Wi-Fi network")
	}
	credential, index, err := item.WiFi()
	if err != nil {
		return nil, err
	}
	if index < 0 {
		return nil, errors.New("Wi-Fi credential is missing")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	securityWidget := widget.NewSelectEntry(model.WiFiNetworkSecurityTypeSuggestions())
	editor := &WiFiEditor{
		item:             item,
		credential:       credential,
		credentialIndex:  index,
		Title:            widget.NewEntry(),
		SSID:             widget.NewEntry(),
		Passphrase:       widget.NewPasswordEntry(),
		Security:         securityWidget,
		Hidden:           widget.NewSelect([]string{wifiHiddenUnspecified, wifiHiddenYes, wifiHiddenNo}, nil),
		titleError:       newErrorText(""),
		customFields:     customFields,
		customDisclosure: newCustomFieldsDisclosure(customFields),
		tags:             newTagsEditor(item, nil),
	}
	if !isNew {
		editor.Title.SetText(item.Title)
	}
	editor.SSID.SetText(editableValue(credential.SSID))
	editor.Passphrase.SetText(editableValue(credential.Passphrase))
	editor.Security.SetText(editableValue(credential.NetworkSecurityType))
	editor.initialHidden = wifiHiddenSelection(credential.Hidden)
	editor.Hidden.SetSelected(editor.initialHidden)
	editor.initialTitle = editor.Title.Text
	editor.initialFields = [3]string{editor.SSID.Text, editor.Passphrase.Text, editor.Security.Text}
	editor.titleError.Hide()
	editor.Title.OnChanged = editor.titleChanged
	additionalFields := widget.NewForm(
		widget.NewFormItem("Network security type", editor.Security),
		widget.NewFormItem("Hidden network", editor.Hidden),
	)
	additionalFields.Orientation = widget.Vertical
	editor.additional = newAdditionalFieldsDisclosure(additionalFields,
		editor.Security.Text != "" || editableValue(credential.Hidden) != "")
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(editor.Title, editor.titleError)),
		widget.NewFormItem("SSID", editor.SSID),
		widget.NewFormItem("Passphrase", editor.Passphrase),
		widget.NewFormItem("", editor.additional.View),
		widget.NewFormItem("", optionalFields),
	)
	editor.form.Orientation = widget.Vertical
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit Wi-Fi"
	if isNew {
		title = "New Wi-Fi"
	}
	header := newPageHeader(editor.BackButton, newText(title, titleStyle), editor.SaveButton)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form)
	editor.View = newSecondaryPage(header, nil, container.NewVScroll(body))
	return editor, nil
}

func (e *WiFiEditor) titleChanged(value string) {
	updateTitleSaveButton(e.SaveButton, value)
	if e.titleError.Visible() && model.ValidateItemTitle(value) == nil {
		e.titleError.Hide()
	}
}

// UpdatedItem validates the form and returns an updated copy of its Wi-Fi item.
func (e *WiFiEditor) UpdatedItem() (*model.Item, error) {
	if err := model.ValidateItemTitle(e.Title.Text); err != nil {
		setFieldError(e.titleError, err)
		return nil, err
	}
	setFieldError(e.titleError, nil)
	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	credential := e.credential
	credential.SSID = model.UpdateOptionalEditableField(e.SSID.Text, credential.SSID, cxf.FieldTypeString)
	credential.Passphrase = model.UpdateOptionalEditableField(e.Passphrase.Text, credential.Passphrase, cxf.FieldTypeConcealedString)
	credential.NetworkSecurityType = model.UpdateOptionalEditableField(e.Security.Text, credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	if e.Hidden.Selected != e.initialHidden {
		hiddenValue := ""
		switch e.Hidden.Selected {
		case wifiHiddenYes:
			hiddenValue = "true"
		case wifiHiddenNo:
			hiddenValue = "false"
		}
		credential.Hidden = model.UpdateOptionalEditableField(hiddenValue, credential.Hidden, cxf.FieldTypeBoolean)
	}
	if err := updated.SetWiFi(e.credentialIndex, credential); err != nil {
		return nil, err
	}
	if err := e.customFields.Apply(updated); err != nil {
		return nil, err
	}
	e.tags.Apply(updated)
	if err := updated.Validate(); err != nil {
		return nil, err
	}
	return updated, nil
}

// IsDirty reports whether the title, credentials, custom fields, or tags changed.
func (e *WiFiEditor) IsDirty() bool {
	return e.Title.Text != e.initialTitle || e.SSID.Text != e.initialFields[0] ||
		e.Passphrase.Text != e.initialFields[1] || e.Security.Text != e.initialFields[2] ||
		e.Hidden.Selected != e.initialHidden || e.customFields.IsDirty() || e.tags.IsDirty()
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *WiFiEditor) HasValidationErrors() bool { return e.titleError.Visible() }

func wifiHiddenSelection(field *cxf.EditableField) string {
	if field == nil {
		return wifiHiddenUnspecified
	}
	switch field.Value {
	case "true":
		return wifiHiddenYes
	case "false":
		return wifiHiddenNo
	default:
		return wifiHiddenUnspecified
	}
}
