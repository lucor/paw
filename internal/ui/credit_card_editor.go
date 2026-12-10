// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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

// CreditCardEditor provides the native form for creating or editing a credit card.
type CreditCardEditor struct {
	View               fyne.CanvasObject
	BackButton         *iconButton
	SaveButton         *widget.Button
	Title              *widget.Entry
	Number             *widget.Entry
	FullName           *widget.Entry
	CardType           *widget.Entry
	ExpiryDate         *widget.Entry
	VerificationNumber *widget.Entry
	PIN                *widget.Entry
	ValidFrom          *widget.Entry

	item             *model.Item
	credential       cxf.CreditCard
	credentialIndex  int
	initialTitle     string
	initialFields    [7]string
	titleError       *widget.Label
	form             *widget.Form
	customFields     *customFieldsEditor
	customDisclosure *customFieldsDisclosure
	additional       *additionalFieldsDisclosure
	tags             *tagsEditor
}

// NewCreditCardEditor builds the create or edit screen for a credit card.
func NewCreditCardEditor(item *model.Item, isNew bool) (*CreditCardEditor, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.CreditCardItemType {
		return nil, errors.New("item is not a credit card")
	}
	credential, index, err := item.CreditCard()
	if err != nil {
		return nil, err
	}
	if index < 0 {
		return nil, errors.New("credit card credential is missing")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	editor := &CreditCardEditor{
		item:               item,
		credential:         credential,
		credentialIndex:    index,
		Title:              widget.NewEntry(),
		Number:             widget.NewPasswordEntry(),
		FullName:           newCreditCardEditableEntry(credential.FullName),
		CardType:           newCreditCardEditableEntry(credential.CardType),
		ExpiryDate:         newCreditCardEditableEntry(credential.ExpiryDate),
		VerificationNumber: widget.NewPasswordEntry(),
		PIN:                widget.NewPasswordEntry(),
		ValidFrom:          newCreditCardEditableEntry(credential.ValidFrom),
		titleError:         newErrorText(""),
		customFields:       customFields,
		customDisclosure:   newCustomFieldsDisclosure(customFields),
		tags:               newTagsEditor(item, nil),
	}
	if !isNew {
		editor.Title.SetText(item.Title)
	}
	editor.Number.SetText(editableValue(credential.Number))
	editor.FullName.SetText(editableValue(credential.FullName))
	editor.CardType.SetText(editableValue(credential.CardType))
	editor.ExpiryDate.Validator = model.ValidateOptionalYearMonth
	editor.ExpiryDate.SetText(editableValue(credential.ExpiryDate))
	editor.ExpiryDate.SetPlaceHolder("YYYY-MM")
	editor.VerificationNumber.SetText(editableValue(credential.VerificationNumber))
	editor.PIN.SetText(editableValue(credential.PIN))
	editor.ValidFrom.Validator = model.ValidateOptionalYearMonth
	editor.ValidFrom.SetText(editableValue(credential.ValidFrom))
	editor.ValidFrom.SetPlaceHolder("YYYY-MM")
	editor.initialTitle = editor.Title.Text
	editor.initialFields = [7]string{
		editor.Number.Text,
		editor.FullName.Text,
		editor.CardType.Text,
		editor.ExpiryDate.Text,
		editor.VerificationNumber.Text,
		editor.PIN.Text,
		editor.ValidFrom.Text,
	}
	editor.titleError.Hide()
	editor.Title.OnChanged = editor.titleChanged
	additionalFields := widget.NewForm(
		widget.NewFormItem("PIN", editor.PIN),
		widget.NewFormItem("Valid from", editor.ValidFrom),
	)
	additionalFields.Orientation = widget.Vertical
	editor.additional = newAdditionalFieldsDisclosure(additionalFields, editor.PIN.Text != "" || editor.ValidFrom.Text != "")
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(editor.Title, editor.titleError)),
		widget.NewFormItem("Card number", editor.Number),
		widget.NewFormItem("Full name", editor.FullName),
		widget.NewFormItem("Card type", editor.CardType),
		widget.NewFormItem("Expiry date", editor.ExpiryDate),
		widget.NewFormItem("Verification number", editor.VerificationNumber),
		widget.NewFormItem("", editor.additional.View),
		widget.NewFormItem("", optionalFields),
	)
	editor.form.Orientation = widget.Vertical
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit credit card"
	if isNew {
		title = "New credit card"
	}
	header := newPageHeader(editor.BackButton, newText(title, titleStyle), editor.SaveButton)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form)
	editor.View = newSecondaryPage(header, nil, container.NewVScroll(body))
	return editor, nil
}

func newCreditCardEditableEntry(field *cxf.EditableField) *widget.Entry {
	if field != nil && field.FieldType == cxf.FieldTypeConcealedString {
		return widget.NewPasswordEntry()
	}
	return widget.NewEntry()
}

func (e *CreditCardEditor) titleChanged(value string) {
	updateTitleSaveButton(e.SaveButton, value)
	if e.titleError.Visible() && model.ValidateItemTitle(value) == nil {
		e.titleError.Hide()
	}
}

// UpdatedItem validates the form and returns an updated copy of its item.
func (e *CreditCardEditor) UpdatedItem() (*model.Item, error) {
	if err := model.ValidateItemTitle(e.Title.Text); err != nil {
		setFieldError(e.titleError, err)
		return nil, err
	}
	setFieldError(e.titleError, nil)
	if err := e.ExpiryDate.Validate(); err != nil {
		return nil, err
	}
	if err := e.ValidFrom.Validate(); err != nil {
		return nil, err
	}
	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	credential := e.credential
	credential.Number = model.UpdateOptionalEditableField(e.Number.Text, credential.Number, cxf.FieldTypeConcealedString)
	credential.FullName = model.UpdateOptionalEditableField(e.FullName.Text, credential.FullName, cxf.FieldTypeString)
	credential.CardType = model.UpdateOptionalEditableField(e.CardType.Text, credential.CardType, cxf.FieldTypeString)
	credential.ExpiryDate = model.UpdateOptionalEditableField(e.ExpiryDate.Text, credential.ExpiryDate, cxf.FieldTypeYearMonth)
	credential.VerificationNumber = model.UpdateOptionalEditableField(e.VerificationNumber.Text, credential.VerificationNumber, cxf.FieldTypeConcealedString)
	credential.PIN = model.UpdateOptionalEditableField(e.PIN.Text, credential.PIN, cxf.FieldTypeConcealedString)
	credential.ValidFrom = model.UpdateOptionalEditableField(e.ValidFrom.Text, credential.ValidFrom, cxf.FieldTypeYearMonth)
	if err := updated.SetCreditCard(e.credentialIndex, credential); err != nil {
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
func (e *CreditCardEditor) IsDirty() bool {
	return e.Title.Text != e.initialTitle ||
		e.Number.Text != e.initialFields[0] || e.FullName.Text != e.initialFields[1] ||
		e.CardType.Text != e.initialFields[2] || e.ExpiryDate.Text != e.initialFields[3] ||
		e.VerificationNumber.Text != e.initialFields[4] || e.PIN.Text != e.initialFields[5] ||
		e.ValidFrom.Text != e.initialFields[6] || e.customFields.IsDirty() || e.tags.IsDirty()
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *CreditCardEditor) HasValidationErrors() bool { return e.titleError.Visible() }
