// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// SSHKeyEditor provides the native form for creating or editing an SSH key.
type SSHKeyEditor struct {
	View                     fyne.CanvasObject
	BackButton               *iconButton
	SaveButton               *widget.Button
	GenerateButton           *widget.Button
	ImportButton             *widget.Button
	GeneratePassphraseButton *iconButton
	RevealPrivateButton      *iconButton
	RevealPassphraseButton   *iconButton
	CopyFingerprintButton    *iconButton
	CopyPublicButton         *iconButton
	ExportPublicButton       *iconButton
	CopyPrivateButton        *iconButton
	ExportPrivateButton      *iconButton
	Title                    *widget.Entry
	KeyComment               *widget.Entry
	Passphrase               *widget.Entry
	AddToAgent               *widget.Check
	PasswordSpec             *paw.PasswordSpec

	item             *model.Item
	sshKey           *cxf.SSHKey
	basicAuth        *cxf.BasicAuth
	sshKeyIndex      int
	basicAuthIndex   int
	initialTitle     string
	initialComment   string
	initialPass      string
	initialAgent     bool
	keyReplaced      bool
	publicText       string
	fingerprint      string
	fingerprintLabel *widget.Label
	keyType          *widget.Label
	publicPreview    *widget.Label
	privateBox       *fyne.Container
	privateLabel     *widget.Label
	titleError       *widget.Label
	commentError     *widget.Label
	headerTitle      *widget.Label
	form             *widget.Form
	customFields     *customFieldsEditor
	customDisclosure *customFieldsDisclosure
	tags             *tagsEditor
}

// NewSSHKeyEditor builds the create or edit screen for an SSH key item.
func NewSSHKeyEditor(item *model.Item, isNew bool) (*SSHKeyEditor, error) {
	if item == nil {
		return nil, errors.New("SSH key item is missing")
	}
	if err := item.Validate(); err != nil {
		return nil, err
	}
	if item.Metadata.Type != model.SSHKeyItemType {
		return nil, errors.New("item is not an SSH key")
	}
	item = cloneItem(item)
	decoded, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return nil, err
	}
	if decoded.SSHKey == nil || decoded.BasicAuth == nil {
		return nil, errors.New("SSH key credentials are incomplete")
	}
	customFields, err := newCustomFieldsEditor(item)
	if err != nil {
		return nil, err
	}
	tags := newTagsEditor(item, nil)
	customDisclosure := newCustomFieldsDisclosure(customFields)
	_, public, fingerprint, err := model.FormatSSHKey(*decoded.SSHKey)
	if err != nil {
		return nil, err
	}
	passphrase := ""
	if decoded.BasicAuth.Password != nil {
		passphrase = decoded.BasicAuth.Password.Value
	}
	keyComment := decoded.SSHKey.KeyComment
	editor := &SSHKeyEditor{
		item: item, sshKey: decoded.SSHKey, basicAuth: decoded.BasicAuth,
		sshKeyIndex: decoded.SSHKeyIndex, basicAuthIndex: decoded.BasicAuthIndex,
		Title: widget.NewEntry(), KeyComment: widget.NewEntry(), Passphrase: widget.NewPasswordEntry(),
		AddToAgent:   widget.NewCheck("Add to SSH agent", nil),
		PasswordSpec: passwordSpecFromField(decoded.BasicAuth.Password),
		initialTitle: "", initialComment: keyComment, initialPass: passphrase, initialAgent: item.Metadata.AddToAgent,
		publicText: public, fingerprint: fingerprint,
		fingerprintLabel: newText(fingerprint, bodyStyle),
		keyType:          newText(strings.ToUpper(strings.TrimPrefix(decoded.SSHKey.KeyType, "ssh-")), bodyStyle),
		publicPreview:    newText(compactSSHPreview(public), bodyStyle),
		privateBox:       container.NewVBox(), titleError: newErrorText(""), commentError: newErrorText(""), customFields: customFields,
		customDisclosure: customDisclosure, tags: tags,
	}
	editor.KeyComment.SetText(keyComment)
	editor.commentError.Hide()
	editor.KeyComment.OnChanged = func(string) {
		setFieldError(editor.commentError, editor.validateComment())
		editor.HidePrivateKey()
		editor.refreshKeyRepresentations()
	}
	if !isNew {
		editor.Title.SetText(item.Title)
		editor.initialTitle = item.Title
	}
	editor.Passphrase.SetText(passphrase)
	editor.AddToAgent.SetChecked(item.Metadata.AddToAgent)
	editor.keyType.Wrapping = fyne.TextWrapOff
	editor.keyType.Refresh()
	editor.publicPreview.Wrapping = fyne.TextWrapBreak
	editor.publicPreview.Refresh()
	editor.titleError.Hide()
	editor.Title.OnChanged = func(value string) {
		updateTitleSaveButton(editor.SaveButton, value)
		if editor.titleError.Visible() && model.ValidateItemTitle(value) == nil {
			editor.titleError.Hide()
		}
	}
	editor.RevealPassphraseButton = newIconButton("Show passphrase", icons.Show, func() { editor.togglePassphrase() })
	editor.GeneratePassphraseButton = newIconButton("Generate passphrase", icons.Generate, nil)
	passwordActions := container.NewHBox(
		editor.RevealPassphraseButton,
		editor.GeneratePassphraseButton,
		newIconButton("Copy passphrase", icons.Copy, func() { fyne.CurrentApp().Clipboard().SetContent(editor.Passphrase.Text) }),
	)
	passphraseRow := container.NewBorder(nil, nil, nil, passwordActions, editor.Passphrase)
	commentRow := container.NewVBox(editor.KeyComment, editor.commentError)
	iconPreview := newEntryIcon(icons.SSH)
	titleRow := container.NewBorder(nil, nil, iconPreview, nil, editor.Title)
	keyHeading := container.NewBorder(nil, nil, newText("SSH key", captionStyle), editor.keyType, nil)
	replacementHint := newText("Generate or import replaces the key on save.", captionStyle)
	replacementHint.Wrapping = fyne.TextWrapOff
	replacementHint.Refresh()
	keyActions := container.NewGridWithColumns(2, editor.generateButton(), editor.importButton())
	copyFingerprint := newIconButton("Copy fingerprint", icons.Copy, nil)
	copyPublic := newIconButton("Copy public key", icons.Copy, nil)
	exportPublic := newIconButton("Export public key", icons.Download, nil)
	publicActions := container.NewHBox(copyPublic, exportPublic)
	publicHeader := container.NewBorder(nil, nil, newText("Public key", captionStyle), publicActions, widget.NewLabel(""))
	privateActions := container.NewHBox()
	privateRow := container.NewBorder(nil, nil, newText("Private key", captionStyle), privateActions, widget.NewLabel(""))
	help := newText("Stored securely in this vault", captionStyle)
	editor.form = widget.NewForm(
		widget.NewFormItem("Title", container.NewVBox(titleRow, editor.titleError)),
		widget.NewFormItem("Comment", commentRow),
		widget.NewFormItem("Key passphrase", passphraseRow),
	)
	editor.form.Orientation = widget.Vertical
	editor.CopyFingerprintButton = copyFingerprint
	editor.CopyPublicButton = copyPublic
	editor.ExportPublicButton = exportPublic
	editor.RevealPrivateButton = newIconButton("Reveal private key", icons.Show, func() { editor.RevealPrivateKey() })
	editor.CopyPrivateButton = newIconButton("Copy private key", icons.Copy, nil)
	editor.ExportPrivateButton = newIconButton("Export private key", icons.Download, nil)
	privateActions.Add(editor.RevealPrivateButton)
	privateActions.Add(editor.CopyPrivateButton)
	privateActions.Add(editor.ExportPrivateButton)
	keySections := []fyne.CanvasObject{}
	keySummary := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)*2), keyHeading, replacementHint, keyActions)
	appendDetailSection(&keySections, keySummary)
	appendDetailSection(&keySections, newDetailField("Fingerprint", editor.fingerprintLabel, copyFingerprint))
	appendDetailSection(&keySections, container.NewVBox(publicHeader, editor.publicPreview))
	appendDetailSection(&keySections, container.NewVBox(privateRow, help, editor.privateBox))
	sectionObjects := append([]fyne.CanvasObject{widget.NewSeparator()}, keySections...)
	section := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)), sectionObjects...)
	editor.BackButton = newIconButton("Back", icons.Back, nil)
	editor.BackButton.Importance = widget.LowImportance
	editor.SaveButton = widget.NewButton("Save", nil)
	editor.SaveButton.Importance = widget.HighImportance
	updateTitleSaveButton(editor.SaveButton, editor.Title.Text)
	title := "Edit SSH key"
	if isNew {
		title = "New SSH key"
	}
	editor.headerTitle = newText(title, titleStyle)
	header := newPageHeader(editor.BackButton, editor.headerTitle, editor.SaveButton)
	optionalFields := container.NewVBox(editor.customDisclosure.View, widget.NewSeparator(), editor.tags.View)
	body := container.New(layout.NewCustomPaddedVBoxLayout(pawSize(pawSizeNameFormSpacing)), editor.form, editor.AddToAgent, section, optionalFields)
	editor.View = newSecondaryPage(header, nil, container.NewVScroll(body))
	return editor, nil
}

// PublicKey returns the complete OpenSSH public key.
func (e *SSHKeyEditor) PublicKey() string { return e.publicText }

// Fingerprint returns the complete SSH fingerprint.
func (e *SSHKeyEditor) Fingerprint() string { return e.fingerprint }

func (e *SSHKeyEditor) generateButton() *widget.Button {
	e.GenerateButton = widget.NewButtonWithIcon("Generate", icons.GenerateKey, nil)
	e.GenerateButton.Importance = widget.MediumImportance
	return e.GenerateButton
}

func (e *SSHKeyEditor) importButton() *widget.Button {
	e.ImportButton = widget.NewButtonWithIcon("Import", icons.ImportKey, nil)
	e.ImportButton.Importance = widget.MediumImportance
	return e.ImportButton
}

func (e *SSHKeyEditor) togglePassphrase() {
	e.Passphrase.Password = !e.Passphrase.Password
	if e.Passphrase.Password {
		e.RevealPassphraseButton.Icon = icons.Show
		e.RevealPassphraseButton.label = "Show passphrase"
	} else {
		e.RevealPassphraseButton.Icon = icons.Hide
		e.RevealPassphraseButton.label = "Hide passphrase"
	}
	e.RevealPassphraseButton.Refresh()
	e.Passphrase.Refresh()
}

// SetCredential stages an explicit replacement and updates the displayed key and passphrase.
func (e *SSHKeyEditor) SetCredential(credential cxf.SSHKey, passphrase string) error {
	credential.KeyComment = e.KeyComment.Text
	_, _, fingerprint, err := model.FormatSSHKey(credential)
	if err != nil {
		return err
	}
	e.HidePrivateKey()
	e.sshKey = &credential
	e.keyReplaced = true
	e.fingerprint = fingerprint
	e.fingerprintLabel.SetText(fingerprint)
	e.keyType.SetText(strings.ToUpper(strings.TrimPrefix(credential.KeyType, "ssh-")))
	e.Passphrase.SetText(passphrase)
	e.PasswordSpec.Value = passphrase
	e.refreshKeyRepresentations()
	return nil
}

func (e *SSHKeyEditor) effectiveCredential() cxf.SSHKey {
	credential := *e.sshKey
	credential.KeyComment = e.KeyComment.Text
	return credential
}

func (e *SSHKeyEditor) validateComment() error {
	if e.KeyComment.Text == e.initialComment {
		return nil
	}
	return model.ValidateSSHKeyComment(e.KeyComment.Text)
}

func (e *SSHKeyEditor) refreshKeyRepresentations() {
	if e.sshKey == nil || e.validateComment() != nil {
		e.publicText = ""
		e.publicPreview.SetText("")
		return
	}
	_, public, fingerprint, err := model.FormatSSHKey(e.effectiveCredential())
	if err != nil {
		e.publicText = ""
		e.publicPreview.SetText("")
		return
	}
	e.publicText = public
	e.fingerprint = fingerprint
	e.publicPreview.SetText(compactSSHPreview(public))
}

// RevealPrivateKey displays the complete key as read-only text.
func (e *SSHKeyEditor) RevealPrivateKey() error {
	if e.sshKey == nil {
		return errors.New("SSH key is no longer available")
	}
	if err := e.validateComment(); err != nil {
		return err
	}
	private, _, _, err := model.FormatSSHKey(e.effectiveCredential())
	if err != nil {
		return err
	}
	e.privateLabel = newText(private, bodyStyle)
	e.privateLabel.TextStyle.Monospace = true
	e.privateLabel.Wrapping = fyne.TextWrapBreak
	e.privateLabel.Selectable = true
	e.privateLabel.Refresh()
	e.privateBox.Objects = []fyne.CanvasObject{e.privateLabel}
	e.privateBox.Refresh()
	e.RevealPrivateButton.Icon = icons.Hide
	e.RevealPrivateButton.label = "Hide private key"
	e.RevealPrivateButton.OnTapped = func() { e.HidePrivateKey() }
	return nil
}

// HidePrivateKey removes the private text from the editor UI.
func (e *SSHKeyEditor) HidePrivateKey() {
	if e.privateLabel != nil {
		e.privateLabel.SetText("")
		e.privateLabel = nil
	}
	e.privateBox.Objects = nil
	e.privateBox.Refresh()
	if e.RevealPrivateButton != nil {
		e.RevealPrivateButton.Icon = icons.Show
		e.RevealPrivateButton.label = "Reveal private key"
		e.RevealPrivateButton.OnTapped = func() {
			if err := e.RevealPrivateKey(); err != nil {
				return
			}
		}
		e.RevealPrivateButton.Refresh()
	}
}

// PrivateKeyText returns the complete OpenSSH private key for copy and export actions.
func (e *SSHKeyEditor) PrivateKeyText() (string, error) {
	if e.sshKey == nil {
		return "", errors.New("SSH key is no longer available")
	}
	if err := e.validateComment(); err != nil {
		return "", err
	}
	private, _, _, err := model.FormatSSHKey(e.effectiveCredential())
	return private, err
}

// KeyReplaced reports whether an explicit SSH credential replacement is staged.
func (e *SSHKeyEditor) KeyReplaced() bool {
	return e.keyReplaced
}

// IsDirty reports whether any editable SSH-key value changed.
func (e *SSHKeyEditor) IsDirty() bool {
	return e.Title.Text != e.initialTitle || e.KeyComment.Text != e.initialComment || e.Passphrase.Text != e.initialPass || e.customFields.IsDirty() || e.tags.IsDirty() ||
		e.AddToAgent.Checked != e.initialAgent || e.KeyReplaced()
}

// HasValidationErrors reports whether the editor displays a field error.
func (e *SSHKeyEditor) HasValidationErrors() bool {
	return e.titleError.Visible() || e.commentError.Visible()
}

// UpdatedItem validates the fields and returns an updated item copy. It updates
// the comment in the existing credential unless a replacement has been staged.
func (e *SSHKeyEditor) UpdatedItem() (*model.Item, error) {
	if err := model.ValidateItemTitle(e.Title.Text); err != nil {
		setFieldError(e.titleError, err)
		return nil, err
	}
	setFieldError(e.titleError, nil)
	if err := e.validateComment(); err != nil {
		setFieldError(e.commentError, err)
		return nil, err
	}
	setFieldError(e.commentError, nil)
	commentChanged := e.KeyComment.Text != e.initialComment
	updated := cloneItem(e.item)
	updated.Title = e.Title.Text
	updated.Metadata.AddToAgent = e.AddToAgent.Checked
	// Preserve original credential JSON unless its comment changes or the key is replaced.
	if e.keyReplaced {
		credential := e.effectiveCredential()
		if err := updated.ReplaceSSHKey(e.sshKeyIndex, credential); err != nil {
			return nil, err
		}
	} else if commentChanged {
		if err := updated.SetSSHKeyComment(e.sshKeyIndex, e.KeyComment.Text); err != nil {
			return nil, err
		}
	}
	credential := *e.basicAuth
	e.PasswordSpec.Value = e.Passphrase.Text
	var err error
	credential.Password, err = passwordFieldWithSettings(e.Passphrase.Text, e.PasswordSpec, credential.Password)
	if err != nil {
		return nil, err
	}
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

// ClearSensitive removes transient key and passphrase values from editor widgets.
func (e *SSHKeyEditor) ClearSensitive() {
	e.HidePrivateKey()
	e.Passphrase.SetText("")
	e.PasswordSpec.Value = ""
	if e.item != nil {
		for index := range e.item.Credentials {
			for byteIndex := range e.item.Credentials[index] {
				e.item.Credentials[index][byteIndex] = 0
			}
			e.item.Credentials[index] = nil
		}
	}
	e.item = nil
	e.sshKey = nil
	e.basicAuth = nil
	e.initialPass = ""
	e.initialComment = ""
	e.KeyComment.OnChanged = nil
	e.KeyComment.SetText("")
	e.commentError.SetText("")
	e.commentError.Hide()
	e.keyReplaced = false
	e.publicText = ""
	e.fingerprint = ""
	e.publicPreview.SetText("")
	e.GenerateButton.OnTapped = nil
	e.ImportButton.OnTapped = nil
	e.GeneratePassphraseButton.OnTapped = nil
	e.RevealPrivateButton.OnTapped = nil
	e.RevealPassphraseButton.OnTapped = nil
	e.CopyFingerprintButton.OnTapped = nil
	e.CopyPublicButton.OnTapped = nil
	e.ExportPublicButton.OnTapped = nil
	e.CopyPrivateButton.OnTapped = nil
	e.ExportPrivateButton.OnTapped = nil
	e.SaveButton.OnTapped = nil
	e.BackButton.OnTapped = nil
}

func compactSSHPreview(public string) string {
	line := strings.TrimSpace(public)
	if len(line) > 64 {
		return line[:61] + "..."
	}
	return line
}
