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
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// PasswordEditor provides the native form for creating or editing a Password item.
type PasswordEditor struct {
	View           fyne.CanvasObject
	BackButton     *iconButton
	SaveButton     *widget.Button
	GenerateButton *iconButton
	Title          *widget.Entry
	Password       *PasswordField
	PasswordSpec   *paw.PasswordSpec

	item             *model.Item
	initialTitle     string
	initialSecret    string
	initialMode      paw.PasswordMode
	initialLength    int
	initialFormat    paw.Format
	basicAuth        *cxf.BasicAuth
	basicAuthIndex   int
	titleError       *widget.Label
	headerTitle      *widget.Label
	form             *widget.Form
	customFields     *customFieldsEditor
	customDisclosure *customFieldsDisclosure
	tags             *tagsEditor
}

// PasswordEditorOptions configures the Password editor.
type PasswordEditorOptions struct {
	IsNew                     bool
	PasswordEstimatorDisabled bool
}

// NewPasswordEditor builds the create or edit screen for a Password item.
func NewPasswordEditor(item *model.Item, options PasswordEditorOptions) (*PasswordEditor, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.PasswordItemType {
		return nil, errors.New("item is not a password")
	}
	decoded, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return nil, err
	}
	if decoded.BasicAuth == nil {
		return nil, errors.New("password credential is missing")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	tags := newTagsEditor(item, nil)
	customDisclosure := newCustomFieldsDisclosure(customFields)

	secret := ""
	if decoded.BasicAuth.Password != nil {
		secret = decoded.BasicAuth.Password.Value
	}
	editor := &PasswordEditor{
		item:             item,
		basicAuth:        decoded.BasicAuth,
		basicAuthIndex:   decoded.BasicAuthIndex,
		Title:            widget.NewEntry(),
		Password:         NewPasswordField(options.PasswordEstimatorDisabled),
		titleError:       newErrorText(""),
		customFields:     customFields,
		customDisclosure: customDisclosure,
		tags:             tags,
	}
	if !options.IsNew {
		editor.Title.SetText(item.Title)
	}
	editor.Password.Entry.SetText(secret)
	editor.PasswordSpec = passwordSpecFromField(decoded.BasicAuth.Password)
	editor.initialTitle = editor.Title.Text
	editor.initialSecret = secret
	editor.initialMode = editor.PasswordSpec.Mode
	editor.initialLength = editor.PasswordSpec.Length
	editor.initialFormat = editor.PasswordSpec.Format
	editor.titleError.Hide()
	editor.Title.OnChanged = func(value string) {
		updateTitleSaveButton(editor.SaveButton, value)
		if editor.titleError.Visible() && model.ValidateItemTitle(value) == nil {
			editor.titleError.Hide()
		}
	}
	editor.GenerateButton = newIconButton("Generate password", icons.Generate, nil)
	editor.Password.SetTrailingAction(editor.GenerateButton)
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(editor.Title, editor.titleError)),
		widget.NewFormItem("Password", editor.Password),
		widget.NewFormItem("", optionalFields),
	)
	editor.form.Orientation = widget.Vertical
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit password"
	if options.IsNew {
		title = "New password"
	}
	editor.headerTitle = newText(title, titleStyle)
	header := newPageHeader(editor.BackButton, editor.headerTitle, editor.SaveButton)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form)
	editor.View = newSecondaryPage(header, nil, container.NewVScroll(body))
	return editor, nil
}

// UpdatedItem validates the form and returns an updated copy of its Password item.
func (e *PasswordEditor) UpdatedItem() (*model.Item, error) {
	if err := model.ValidateItemTitle(e.Title.Text); err != nil {
		setFieldError(e.titleError, err)
		return nil, err
	}
	setFieldError(e.titleError, nil)
	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	credential := *e.basicAuth
	if e.Password.Entry.Text != e.PasswordSpec.Value {
		e.PasswordSpec.Mode = paw.CustomPassword
	}
	e.PasswordSpec.Value = e.Password.Entry.Text
	password, err := passwordFieldWithSettings(e.Password.Entry.Text, e.PasswordSpec, credential.Password)
	if err != nil {
		return nil, err
	}
	credential.Password = password
	if err := updated.SetBasicAuth(e.basicAuthIndex, credential); err != nil {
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

// IsDirty reports whether the user changed the title, password, or generator settings.
func (e *PasswordEditor) IsDirty() bool {
	return e.Title.Text != e.initialTitle ||
		e.Password.Entry.Text != e.initialSecret ||
		e.PasswordSpec.Mode != e.initialMode ||
		e.PasswordSpec.Length != e.initialLength ||
		e.PasswordSpec.Format != e.initialFormat ||
		e.customFields.IsDirty() ||
		e.tags.IsDirty()
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *PasswordEditor) HasValidationErrors() bool { return e.titleError.Visible() }
