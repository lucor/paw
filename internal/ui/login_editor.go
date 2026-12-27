// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/favicon"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// LoginEditor provides a native form and an updated copy of its login item.
type LoginEditor struct {
	View           fyne.CanvasObject
	BackButton     *iconButton
	SaveButton     *widget.Button
	GenerateButton *iconButton
	Title          *widget.Entry
	Username       *widget.Entry
	Password       *PasswordField
	Websites       []*LoginURLEntry
	TOTPSecret     *widget.Entry
	TOTPSettings   *iconButton
	Notes          *widget.Entry
	PasswordSpec   *paw.PasswordSpec

	item               *model.Item
	initial            loginEditorValues
	basicAuth          *cxf.BasicAuth
	basicAuthIndex     int
	note               *cxf.Note
	noteIndex          int
	totp               *cxf.TOTP
	totpIndex          int
	totpSettings       cxf.TOTP
	form               *widget.Form
	headerTitle        *widget.Label
	favicon            *iconPreview
	faviconValue       *model.Favicon
	websiteRows        *fyne.Container
	scroll             *container.Scroll
	websiteContext     context.Context
	websiteSettings    model.FaviconDownloaderSettings
	primaryWebsiteHost string
	primaryWebsiteURL  string
	faviconPending     bool
	faviconGeneration  uint64
	downloadFavicon    func(context.Context, *url.URL, favicon.Options) ([]byte, string, error)
	titleError         *widget.Label
	websiteError       *widget.Label
	totpError          *widget.Label
	customFields       *customFieldsEditor
	customDisclosure   *customFieldsDisclosure
	tags               *tagsEditor
}

// LoginEditorOptions configures the Login editor.
type LoginEditorOptions struct {
	IsNew                     bool
	FaviconDownloader         model.FaviconDownloaderSettings
	PasswordEstimatorDisabled bool
}

// NewLoginEditor builds the create or edit screen for a Login item.
func NewLoginEditor(ctx context.Context, item *model.Item, options LoginEditorOptions) (*LoginEditor, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.LoginItemType {
		return nil, fmt.Errorf("item is not a login")
	}
	decoded, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return nil, err
	}
	if decoded.BasicAuth == nil {
		return nil, fmt.Errorf("login credential is missing")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	tags := newTagsEditor(item, nil)
	customDisclosure := newCustomFieldsDisclosure(customFields)

	editor := &LoginEditor{
		item:           item,
		basicAuth:      decoded.BasicAuth,
		basicAuthIndex: decoded.BasicAuthIndex,
		note:           decoded.Note,
		noteIndex:      decoded.NoteIndex,
		totp:           decoded.TOTP,
		totpIndex:      decoded.TOTPIndex,
		totpSettings: cxf.TOTP{
			Type: cxf.CredentialTypeTOTP, Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
			Period: uint16(paw.TOTPIntervalDefault), Digits: uint16(paw.TOTPDigitsDefault),
		},
		Title:            widget.NewEntry(),
		Username:         widget.NewEntry(),
		Password:         NewPasswordField(options.PasswordEstimatorDisabled),
		websiteRows:      container.NewVBox(),
		websiteContext:   ctx,
		websiteSettings:  options.FaviconDownloader,
		downloadFavicon:  favicon.Download,
		TOTPSecret:       widget.NewPasswordEntry(),
		Notes:            widget.NewMultiLineEntry(),
		favicon:          newIconPreview(icons.Login),
		titleError:       newErrorText(""),
		websiteError:     newErrorText(""),
		totpError:        newErrorText(""),
		customFields:     customFields,
		customDisclosure: customDisclosure,
		tags:             tags,
	}
	editor.Notes.SetMinRowsVisible(3)
	username, password := "", ""
	if decoded.BasicAuth.Username != nil {
		username = decoded.BasicAuth.Username.Value
	}
	if decoded.BasicAuth.Password != nil {
		password = decoded.BasicAuth.Password.Value
	}
	var websites []string
	if item.Scope != nil {
		websites = slices.Clone(item.Scope.URLs)
	}
	if len(websites) == 0 {
		websites = []string{""}
	}
	notes := ""
	if decoded.Note != nil {
		notes = decoded.Note.Content.Value
	}
	if !options.IsNew {
		editor.Title.SetText(item.Title)
	}
	editor.Username.SetText(username)
	editor.Password.Entry.SetText(password)
	if decoded.TOTP != nil {
		editor.TOTPSecret.SetText(decoded.TOTP.Secret)
		if !options.IsNew {
			editor.totpSettings = *decoded.TOTP
		}
	}
	for _, website := range websites {
		editor.addWebsite(website)
	}
	editor.Notes.SetText(notes)
	editor.PasswordSpec = passwordSpecFromField(decoded.BasicAuth.Password)
	var previewFavicon *model.Favicon
	website := editor.primaryWebsite()
	editor.primaryWebsiteURL = website
	editor.primaryWebsiteHost = model.LoginWebsiteHostname(website)
	if item.Metadata.Favicon.HasData() {
		loginURL := paw.NewLoginURL()
		if loginURL.Set(website) == nil && strings.EqualFold(item.Metadata.Favicon.Host, loginURL.URL().Hostname()) {
			previewFavicon = item.Metadata.Favicon
		}
	}
	editor.faviconValue = previewFavicon
	editor.favicon.SetLogin(editor.Title.Text, previewFavicon)
	editor.titleError.Hide()
	editor.websiteError.Hide()
	editor.totpError.Hide()
	editor.initial = loginEditorValues{
		title: editor.Title.Text, username: username, password: password, websites: editor.websiteValues(), notes: notes,
		totp:         editor.TOTPSecret.Text,
		totpSettings: editor.totpSettings,
		passwordMode: editor.PasswordSpec.Mode, passwordLength: editor.PasswordSpec.Length, passwordFormat: editor.PasswordSpec.Format,
	}
	editor.Title.OnChanged = func(value string) {
		editor.favicon.SetLogin(value, editor.faviconValue)
		updateTitleSaveButton(editor.SaveButton, value)
		if editor.titleError.Visible() && model.ValidateItemTitle(value) == nil {
			editor.titleError.Hide()
		}
	}
	editor.TOTPSettings = newIconButton("Authenticator settings", icons.Settings2, nil)
	editor.TOTPSecret.SetOnValidationChanged(func(err error) {
		editor.setTOTPError(err)
	})
	editor.TOTPSecret.Validator = editor.validateTOTPSecret
	editor.GenerateButton = newIconButton("Generate password", icons.Generate, nil)
	editor.Password.SetTrailingAction(editor.GenerateButton)

	titleRow := container.NewBorder(nil, nil, newEntryIconPreview(editor.favicon), nil, editor.Title)
	totpRow := container.NewBorder(nil, nil, nil, editor.TOTPSettings, editor.TOTPSecret)
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(titleRow, editor.titleError)),
		widget.NewFormItem("Username", editor.Username),
		widget.NewFormItem("Password", editor.Password),
		widget.NewFormItem("Websites", container.NewVBox(editor.websiteRows, editor.websiteError)),
		widget.NewFormItem("Authenticator key", container.NewVBox(totpRow, editor.totpError)),
		widget.NewFormItem("Notes", editor.Notes),
		widget.NewFormItem("", optionalFields),
	)
	editor.form.Orientation = widget.Vertical
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	editor.Username.PlaceHolder = "name@example.com"
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit login"
	if options.IsNew {
		title = "New login"
	}
	editor.headerTitle = newText(title, titleStyle)
	header := newPageHeader(editor.BackButton, editor.headerTitle, editor.SaveButton)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form)
	editor.scroll = container.NewVScroll(body)
	editor.View = newSecondaryPage(header, nil, editor.scroll)
	return editor, nil
}

// UpdatedItem validates the form and returns an updated copy of its login.
func (e *LoginEditor) UpdatedItem() (*model.Item, error) {
	if err := e.validateFields(); err != nil {
		return nil, err
	}

	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	if err := updated.SetLoginWebsites(e.websiteValues()); err != nil {
		return nil, err
	}
	if e.faviconValue != nil && strings.EqualFold(e.faviconValue.Host, model.LoginWebsiteHostname(e.primaryWebsite())) {
		updated.Metadata.Favicon = e.faviconValue
	}

	if e.Username.Text != e.initial.username || e.Password.Entry.Text != e.initial.password ||
		e.PasswordSpec.Mode != e.initial.passwordMode || e.PasswordSpec.Length != e.initial.passwordLength ||
		e.PasswordSpec.Format != e.initial.passwordFormat {
		credential := *e.basicAuth
		if e.Username.Text != e.initial.username {
			credential.Username = model.UpdateEditableField(e.Username.Text, credential.Username, cxf.FieldTypeString)
		}
		if e.Password.Entry.Text != e.initial.password || e.PasswordSpec.Mode != e.initial.passwordMode ||
			e.PasswordSpec.Length != e.initial.passwordLength || e.PasswordSpec.Format != e.initial.passwordFormat {
			e.PasswordSpec.Value = e.Password.Entry.Text
			password, err := passwordFieldWithSettings(e.Password.Entry.Text, e.PasswordSpec, credential.Password)
			if err != nil {
				return nil, err
			}
			credential.Password = password
		}
		if err := updated.SetBasicAuth(e.basicAuthIndex, credential); err != nil {
			return nil, err
		}
	}
	if (e.note != nil && e.Notes.Text != e.note.Content.Value) || (e.note == nil && e.Notes.Text != "") {
		note := cxf.Note{
			Type: cxf.CredentialTypeNote,
			Content: cxf.EditableField{
				FieldType: cxf.FieldTypeString,
				Value:     e.Notes.Text,
			},
		}
		if e.note != nil {
			note = *e.note
		}
		note.Content.Value = e.Notes.Text
		if err := updated.SetNote(e.noteIndex, note); err != nil {
			return nil, err
		}
	}
	if err := e.putTOTP(updated); err != nil {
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

// IsDirty reports whether the user changed a Login field or password settings.
func (e *LoginEditor) IsDirty() bool {
	return e.Title.Text != e.initial.title ||
		e.Username.Text != e.initial.username ||
		e.Password.Entry.Text != e.initial.password ||
		!slices.Equal(e.websiteValues(), e.initial.websites) ||
		e.TOTPSecret.Text != e.initial.totp ||
		e.totpSettings != e.initial.totpSettings ||
		e.Notes.Text != e.initial.notes ||
		e.customFields.IsDirty() ||
		e.tags.IsDirty() ||
		e.PasswordSpec.Mode != e.initial.passwordMode ||
		e.PasswordSpec.Length != e.initial.passwordLength ||
		e.PasswordSpec.Format != e.initial.passwordFormat
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *LoginEditor) HasValidationErrors() bool {
	return e.titleError.Visible() || e.websiteError.Visible() || e.totpError.Visible()
}

// proposeWebsite edits the draft after its dirty-state baseline is captured.
// A scheme-less import can normalize to the proposed URL without matching
// its origin. Correct only that exact duplicate and leave other URLs intact.
func (e *LoginEditor) proposeWebsite(origin string) *LoginURLEntry {
	for _, entry := range e.Websites {
		if len(e.Websites) == 1 && entry.Text == "" {
			entry.SetText(origin)
			return entry
		}
		raw, err := url.Parse(entry.Text)
		if err != nil || raw.Scheme != "" {
			continue
		}
		if normalized, err := model.ParseLoginWebsite(entry.Text); err == nil && normalized.String() == origin {
			entry.SetText(origin)
			return entry
		}
	}
	e.addWebsite(origin)
	return e.Websites[len(e.Websites)-1]
}

// focusWebsite reveals a proposed field after Fyne has laid out the editor.
func (e *LoginEditor) focusWebsite(canvas fyne.Canvas, entry *LoginURLEntry) {
	canvas.Focus(entry)
	driver := fyne.CurrentApp().Driver()
	y := driver.AbsolutePositionForObject(entry).Y - driver.AbsolutePositionForObject(e.scroll).Y
	if y+entry.Size().Height > e.scroll.Size().Height {
		e.scroll.ScrollToOffset(fyne.NewPos(0, y-entry.Size().Height))
	}
}

// addWebsite appends an editable row with the normal validation and preview behavior.
func (e *LoginEditor) addWebsite(value string) {
	entry := NewLoginURLEntry(value)
	entry.PlaceHolder = "https://example.com"
	e.Websites = append(e.Websites, entry)
	entry.OnChanged = func(string) {
		e.updateWebsitePreview(false)
		if e.websiteError.Visible() {
			copy := cloneItem(e.item)
			if copy.SetLoginWebsites(e.websiteValues()) == nil {
				e.websiteError.Hide()
			}
		}
	}
	entry.onFocusLost = func() {
		for _, current := range e.Websites {
			if current.Text != "" {
				if current == entry {
					e.updateWebsitePreview(true)
				}
				break
			}
		}
	}
	e.refreshWebsites()
}

func (e *LoginEditor) refreshWebsites() {
	var rows []fyne.CanvasObject
	for index, entry := range e.Websites {
		remove := newIconButton("Remove website", icons.Trash, func() {
			primary := e.primaryWebsite()
			e.Websites = append(e.Websites[:index], e.Websites[index+1:]...)
			if len(e.Websites) == 0 {
				e.addWebsite("")
			} else {
				e.refreshWebsites()
			}
			e.updateWebsitePreview(primary != e.primaryWebsite())
			if e.websiteError.Visible() {
				copy := cloneItem(e.item)
				if copy.SetLoginWebsites(e.websiteValues()) == nil {
					e.websiteError.Hide()
				}
			}
		})
		rows = append(rows, container.NewBorder(nil, nil, nil, remove, entry))
	}
	add := widget.NewButtonWithIcon("Add website", icons.ListPlus, func() { e.addWebsite("") })
	add.Importance = widget.LowImportance
	rows = append(rows, add)
	e.websiteRows.Objects = rows
	e.websiteRows.Refresh()
}

// Empty draft rows have no model representation, so they do not affect dirty state.
func (e *LoginEditor) websiteValues() []string {
	var values []string
	for _, entry := range e.Websites {
		if entry.Text != "" {
			values = append(values, entry.Text)
		}
	}
	return values
}

func (e *LoginEditor) primaryWebsite() string {
	values := e.websiteValues()
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// updateWebsitePreview tracks primary URL edits and can fetch a missing logo
// when the field loses focus or a browser draft opens with a website.
func (e *LoginEditor) updateWebsitePreview(download bool) {
	primary := e.primaryWebsite()
	host := model.LoginWebsiteHostname(primary)
	if primary != e.primaryWebsiteURL {
		// A generation identifies a request's primary URL history: A-to-B-to-A
		// can start a new A request while the original A request is still pending.
		// The pending flag only describes the current generation, not URL identity.
		e.faviconGeneration++
		e.primaryWebsiteURL = primary
		e.faviconPending = false
	}
	if !strings.EqualFold(host, e.primaryWebsiteHost) {
		e.primaryWebsiteHost = host
		e.faviconValue = nil
		if e.item.Metadata.Favicon.HasData() && host != "" && strings.EqualFold(host, e.item.Metadata.Favicon.Host) {
			e.faviconValue = e.item.Metadata.Favicon
		}
		if e.favicon != nil {
			e.favicon.SetLogin(e.Title.Text, e.faviconValue)
		}
	}
	// Generation zero means the user has never changed the primary URL.
	// Returning to the original URL after an edit can repair an invisible logo.
	if !download || e.faviconGeneration == 0 || e.websiteSettings.Disabled || host == "" {
		return
	}
	if e.faviconPending || visibleLoginFavicon(e.faviconValue) {
		return
	}
	copy := cloneItem(e.item)
	if copy.SetLoginWebsites(e.websiteValues()) != nil {
		return
	}
	website, err := model.ParseLoginWebsite(primary)
	if err != nil || website.URL().Scheme != "https" {
		return
	}
	e.faviconGeneration++
	generation := e.faviconGeneration
	e.faviconPending = true
	pageURL := *website.URL()
	ctx := e.websiteContext
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		data, format, err := e.downloadFavicon(ctx, &pageURL, favicon.Options{})
		fyne.Do(func() {
			if generation != e.faviconGeneration {
				return
			}
			e.faviconPending = false
			if err != nil || ctx.Err() != nil {
				return
			}
			e.faviconValue = model.NewFavicon(host, data, format)
			e.favicon.SetLogin(e.Title.Text, e.faviconValue)
		})
	}()
}

func (e *LoginEditor) validateFields() error {
	titleErr := model.ValidateItemTitle(e.Title.Text)
	website := cloneItem(e.item)
	websiteErr := website.SetLoginWebsites(e.websiteValues())
	totpErr := e.validateTOTPSecret(e.TOTPSecret.Text)
	setFieldError(e.titleError, titleErr)
	setFieldError(e.websiteError, websiteErr)
	e.setTOTPError(totpErr)
	if titleErr != nil {
		return titleErr
	}
	if websiteErr != nil {
		return websiteErr
	}
	return totpErr
}

func (e *LoginEditor) setTOTPError(err error) {
	setFieldError(e.totpError, err)
	if e.form != nil {
		e.form.Refresh()
	}
}

func (e *LoginEditor) validateTOTPSecret(secret string) error {
	normalized := model.NormalizeTOTPSecret(secret)
	if secret != "" && normalized == "" {
		return errors.New("enter a valid secret")
	}
	secret = normalized
	if secret == "" {
		return nil
	}
	credential := e.totpCredential(secret)
	if err := credential.Validate(); err != nil {
		return errors.New("enter a valid secret")
	}
	return nil
}

func (e *LoginEditor) totpCredential(secret string) cxf.TOTP {
	credential := e.totpSettings
	credential.Secret = secret
	return credential
}

// putTOTP validates and persists the authenticator, or removes it when cleared.
func (e *LoginEditor) putTOTP(item *model.Item) error {
	input := e.TOTPSecret.Text
	secret := model.NormalizeTOTPSecret(input)
	if input != "" && secret == "" {
		return errors.New("enter a valid secret")
	}
	if secret == "" {
		if e.totpIndex < 0 {
			return nil
		}
		item.Credentials = append(item.Credentials[:e.totpIndex], item.Credentials[e.totpIndex+1:]...)
		return nil
	}
	if e.totp != nil && e.TOTPSecret.Text == e.initial.totp && e.totpSettings == e.initial.totpSettings {
		return nil
	}
	credential := e.totpCredential(secret)
	if err := credential.Validate(); err != nil {
		return errors.New("enter a valid secret")
	}
	if err := item.SetTOTP(e.totpIndex, credential); err != nil {
		return errors.New("cannot save OTP credential")
	}
	return nil
}

func setFieldError(label *widget.Label, err error) {
	if err == nil {
		label.SetText("")
		label.Hide()
		return
	}
	label.SetText(err.Error())
	label.Show()
}

func updateTitleSaveButton(button *widget.Button, title string) {
	if button == nil {
		return
	}
	if model.ValidateItemTitle(title) != nil {
		button.Disable()
		return
	}
	button.Enable()
}

type loginEditorValues struct {
	title, username, password, totp, notes string
	websites                               []string
	totpSettings                           cxf.TOTP
	passwordMode                           paw.PasswordMode
	passwordLength                         int
	passwordFormat                         paw.Format
}

// passwordSpecFromField adapts saved settings to the generator's temporary state.
func passwordSpecFromField(field *cxf.EditableField) *paw.PasswordSpec {
	settings := model.PasswordSettingsFromField(field)
	password := &paw.PasswordSpec{Mode: settings.Mode, Length: settings.Length, Format: settings.Format}
	if field != nil {
		password.Value = field.Value
	}
	return password
}

func passwordFieldWithSettings(value string, settings *paw.PasswordSpec, previous *cxf.EditableField) (*cxf.EditableField, error) {
	return model.PasswordField(value, model.PasswordSettings{Mode: settings.Mode, Length: settings.Length, Format: settings.Format}, previous)
}

func cloneItem(item *model.Item) *model.Item {
	updated := *item
	updated.Credentials = make([]jsontext.Value, len(item.Credentials))
	for index, credential := range item.Credentials {
		updated.Credentials[index] = append(jsontext.Value(nil), credential...)
	}
	updated.Extensions = append([]jsontext.Value(nil), item.Extensions...)
	if item.CreationAt != nil {
		created := *item.CreationAt
		updated.CreationAt = &created
	}
	if item.ModifiedAt != nil {
		modified := *item.ModifiedAt
		updated.ModifiedAt = &modified
	}
	if item.Subtitle != nil {
		subtitle := *item.Subtitle
		updated.Subtitle = &subtitle
	}
	updated.Scope = cloneCredentialScope(item.Scope)
	return &updated
}

func cloneCredentialScope(scope *cxf.CredentialScope) *cxf.CredentialScope {
	if scope == nil {
		return nil
	}
	updated := *scope
	updated.URLs = append([]string{}, scope.URLs...)
	updated.AndroidApps = append([]cxf.AndroidAppID{}, scope.AndroidApps...)
	return &updated
}
