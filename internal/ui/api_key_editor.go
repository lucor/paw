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

// APIKeyEditor provides the native form for creating or editing an API key item.
type APIKeyEditor struct {
	View       fyne.CanvasObject
	BackButton *iconButton
	SaveButton *widget.Button
	Title      *widget.Entry
	APIKey     *widget.Entry
	Username   *widget.Entry
	KeyType    *widget.Entry
	URL        *widget.Entry
	ValidFrom  *widget.Entry
	ExpiryDate *widget.Entry

	item             *model.Item
	credential       *cxf.APIKey
	credentialIndex  int
	initialTitle     string
	initialFields    [6]string
	titleError       *widget.Label
	form             *widget.Form
	customFields     *customFieldsEditor
	customDisclosure *customFieldsDisclosure
	additional       *additionalFieldsDisclosure
	tags             *tagsEditor
}

// NewAPIKeyEditor builds the create or edit screen for an API key item.
func NewAPIKeyEditor(item *model.Item, isNew bool) (*APIKeyEditor, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.APIKeyItemType {
		return nil, errors.New("item is not an API key")
	}
	credential, index, err := item.APIKey()
	if err != nil {
		return nil, err
	}
	if index < 0 {
		return nil, errors.New("API key credential is missing")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	editor := &APIKeyEditor{
		item:             item,
		credential:       &credential,
		credentialIndex:  index,
		Title:            widget.NewEntry(),
		APIKey:           widget.NewPasswordEntry(),
		Username:         widget.NewEntry(),
		KeyType:          widget.NewEntry(),
		URL:              widget.NewEntry(),
		ValidFrom:        widget.NewEntry(),
		ExpiryDate:       widget.NewEntry(),
		titleError:       newErrorText(""),
		customFields:     customFields,
		customDisclosure: newCustomFieldsDisclosure(customFields),
		tags:             newTagsEditor(item, nil),
	}
	if !isNew {
		editor.Title.SetText(item.Title)
	}
	editor.APIKey.SetText(editableValue(credential.Key))
	editor.Username.SetText(editableValue(credential.Username))
	editor.KeyType.SetText(editableValue(credential.KeyType))
	editor.KeyType.SetPlaceHolder("e.g. Bearer, JWT")
	editor.URL.SetText(editableValue(credential.URL))
	editor.URL.SetPlaceHolder("https://api.example.com")
	editor.ValidFrom.Validator = model.ValidateOptionalDate
	editor.ExpiryDate.Validator = model.ValidateOptionalDate
	editor.ValidFrom.SetText(editableValue(credential.ValidFrom))
	editor.ValidFrom.SetPlaceHolder("YYYY-MM-DD")
	editor.ExpiryDate.SetText(editableValue(credential.ExpiryDate))
	editor.ExpiryDate.SetPlaceHolder("YYYY-MM-DD")
	editor.initialTitle = editor.Title.Text
	editor.initialFields = [6]string{
		editor.APIKey.Text,
		editor.Username.Text,
		editor.KeyType.Text,
		editor.URL.Text,
		editableValue(credential.ValidFrom),
		editableValue(credential.ExpiryDate),
	}
	editor.titleError.Hide()
	editor.Title.OnChanged = func(value string) {
		updateTitleSaveButton(editor.SaveButton, value)
		if editor.titleError.Visible() && model.ValidateItemTitle(value) == nil {
			editor.titleError.Hide()
		}
	}
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	additionalFields := widget.NewForm(
		widget.NewFormItem("Username", editor.Username),
		widget.NewFormItem("Key type", editor.KeyType),
		widget.NewFormItem("URL", editor.URL),
		widget.NewFormItem("Valid from", editor.ValidFrom),
		widget.NewFormItem("Expiry date", editor.ExpiryDate),
	)
	additionalFields.Orientation = widget.Vertical
	editor.additional = newAdditionalFieldsDisclosure(additionalFields, hasAPIKeyAdditionalFields(credential))
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(editor.Title, editor.titleError)),
		widget.NewFormItem("API key", editor.APIKey),
		widget.NewFormItem("", editor.additional.View),
		widget.NewFormItem("", optionalFields),
	)
	editor.form.Orientation = widget.Vertical
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit API key"
	if isNew {
		title = "New API key"
	}
	header := newPageHeader(editor.BackButton, newText(title, titleStyle), editor.SaveButton)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form)
	editor.View = newSecondaryPage(header, nil, container.NewVScroll(body))
	return editor, nil
}

// UpdatedItem validates the form and returns an updated copy of its API key item.
func (e *APIKeyEditor) UpdatedItem() (*model.Item, error) {
	if err := model.ValidateItemTitle(e.Title.Text); err != nil {
		setFieldError(e.titleError, err)
		return nil, err
	}
	setFieldError(e.titleError, nil)
	if err := e.ValidFrom.Validate(); err != nil {
		return nil, err
	}
	if err := e.ExpiryDate.Validate(); err != nil {
		return nil, err
	}
	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	credential := *e.credential
	credential.Key = model.UpdateOptionalEditableField(e.APIKey.Text, credential.Key, cxf.FieldTypeConcealedString)
	credential.Username = model.UpdateOptionalEditableField(e.Username.Text, credential.Username, cxf.FieldTypeString)
	credential.KeyType = model.UpdateOptionalEditableField(e.KeyType.Text, credential.KeyType, cxf.FieldTypeString)
	credential.URL = model.UpdateOptionalEditableField(e.URL.Text, credential.URL, cxf.FieldTypeString)
	credential.ValidFrom = model.UpdateOptionalEditableField(e.ValidFrom.Text, credential.ValidFrom, cxf.FieldTypeDate)
	credential.ExpiryDate = model.UpdateOptionalEditableField(e.ExpiryDate.Text, credential.ExpiryDate, cxf.FieldTypeDate)
	if err := updated.SetAPIKey(e.credentialIndex, credential); err != nil {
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
func (e *APIKeyEditor) IsDirty() bool {
	return e.Title.Text != e.initialTitle ||
		e.APIKey.Text != e.initialFields[0] ||
		e.Username.Text != e.initialFields[1] ||
		e.KeyType.Text != e.initialFields[2] ||
		e.URL.Text != e.initialFields[3] ||
		e.ValidFrom.Text != e.initialFields[4] ||
		e.ExpiryDate.Text != e.initialFields[5] ||
		e.customFields.IsDirty() || e.tags.IsDirty()
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *APIKeyEditor) HasValidationErrors() bool {
	return e.titleError.Visible()
}

func hasAPIKeyAdditionalFields(credential cxf.APIKey) bool {
	return editableValue(credential.Username) != "" ||
		editableValue(credential.KeyType) != "" ||
		editableValue(credential.URL) != "" ||
		editableValue(credential.ValidFrom) != "" ||
		editableValue(credential.ExpiryDate) != ""
}

// editableValue returns an optional CXF field's exact stored value.
func editableValue(field *cxf.EditableField) string {
	if field == nil {
		return ""
	}
	return field.Value
}
