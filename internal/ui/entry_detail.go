// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// EntryDetailOptions configures the entry detail view and its available actions.
type EntryDetailOptions struct {
	Back        func()
	Edit        func()
	Delete      func()
	OpenHistory func()
	OpenTag     func(string)
	Attachments *attachmentDetailActions
	Historical  bool
	CapturedAt  uint64
	Restore     func()
}

// NewEntryDetail displays the CXF credentials of a supported entry.
func NewEntryDetail(ctx context.Context, item *model.Item, window fyne.Window, options EntryDetailOptions) (fyne.CanvasObject, error) {
	view, clear, err := newEntryDetailWithClear(ctx, item, window, options)
	if err == nil {
		if done := ctx.Done(); done != nil {
			go func() {
				<-done
				fyne.DoAndWait(clear)
			}()
		}
	}
	return view, err
}

// newEntryDetailWithClear builds an item detail and returns its secret-clearing function.
func newEntryDetailWithClear(
	ctx context.Context,
	item *model.Item,
	window fyne.Window,
	options EntryDetailOptions,
) (fyne.CanvasObject, func(), error) {
	if err := item.Validate(); err != nil {
		return nil, nil, err
	}
	var resource fyne.Resource
	switch item.Metadata.Type {
	case model.LoginItemType:
		// The Login preview is built from its title and favicon below.
	case model.PasswordItemType:
		resource = icons.Password
	case model.NoteItemType:
		resource = icons.Note
	case model.SSHKeyItemType:
		resource = icons.SSH
	case model.APIKeyItemType:
		resource = icons.APIKey
	case model.CreditCardItemType:
		resource = icons.CreditCard
	case model.WiFiItemType:
		resource = icons.WiFi
	default:
		return nil, nil, fmt.Errorf("unsupported entry category")
	}
	decoded, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return nil, nil, err
	}
	var bodyObjects []fyne.CanvasObject
	var clearSensitive []*detailSecret
	var clearDisplays []*TOTPDisplay
	var detailPage fyne.CanvasObject
	var bodyScroll *container.Scroll
	var fullValueView *detailFullValueView
	openFullValue := func(title, value string, monospace bool, download func(string)) {
		offset := bodyScroll.Offset
		fullValueView = newDetailFullValueView(title, value, monospace, func() {
			fullValueView.Clear()
			fullValueView = nil
			window.SetContent(detailPage)
			bodyScroll.ScrollToOffset(offset)
		}, download)
		window.SetContent(fullValueView.View)
	}
	switch item.Metadata.Type {
	case model.SSHKeyItemType:
		if decoded.SSHKey == nil {
			return nil, nil, fmt.Errorf("SSH key credential is missing")
		}
		sshDetails, secrets, err := detailSSHKey(window, item.Title, *decoded.SSHKey, decoded.BasicAuth, openFullValue)
		if err != nil {
			return nil, nil, err
		}
		bodyObjects = append(bodyObjects, sshDetails...)
		clearSensitive = append(clearSensitive, secrets...)
	case model.APIKeyItemType:
		if decoded.APIKey == nil {
			return nil, nil, fmt.Errorf("API key credential is missing")
		}
		apiKeyDetails, secrets := detailAPIKey(*decoded.APIKey)
		if apiKeyDetails != nil {
			bodyObjects = append(bodyObjects, apiKeyDetails)
		}
		clearSensitive = append(clearSensitive, secrets...)
	case model.CreditCardItemType:
		if decoded.CreditCard == nil {
			return nil, nil, fmt.Errorf("credit card credential is missing")
		}
		cardDetails, secrets := detailCreditCard(*decoded.CreditCard)
		if cardDetails != nil {
			bodyObjects = append(bodyObjects, cardDetails)
		}
		clearSensitive = append(clearSensitive, secrets...)
	case model.WiFiItemType:
		if decoded.WiFi == nil {
			return nil, nil, fmt.Errorf("Wi-Fi credential is missing")
		}
		wifiDetails, secrets := detailWiFi(*decoded.WiFi)
		if wifiDetails != nil {
			bodyObjects = append(bodyObjects, wifiDetails)
		}
		clearSensitive = append(clearSensitive, secrets...)
	default:
		if auth := decoded.BasicAuth; auth != nil {
			if auth.Username != nil && auth.Username.Value != "" {
				appendDetailSection(&bodyObjects, newDetailField("Username", newText(auth.Username.Value, bodyStyle), newIconButton("Copy Username", icons.Copy, func() { detailCopy("Username", auth.Username.Value) })))
			}
			if auth.Password != nil {
				field, secret := detailSecretField("Password", auth.Password.Value)
				if field != nil {
					appendDetailSection(&bodyObjects, field)
					clearSensitive = append(clearSensitive, secret)
				}
			}
		}
		if item.Scope != nil {
			appendDetailSection(&bodyObjects, detailWebsites(item.Scope.URLs))
		}
		if decoded.TOTP != nil {
			display, view := detailTOTP(ctx, *decoded.TOTP)
			if display != nil {
				clearDisplays = append(clearDisplays, display)
			}
			appendDetailSection(&bodyObjects, view)
		}
		if note := decoded.Note; note != nil && note.Content.Value != "" {
			noteValue := newDetailTextPreview(note.Content.Value, func() {
				openFullValue("Notes", note.Content.Value, false, nil)
			})
			copyNotes := newIconButton("Copy Notes", icons.Copy, func() { detailCopy("Notes", note.Content.Value) })
			appendDetailSection(&bodyObjects, newDetailMultilineField("Notes", noteValue, copyNotes))
		}
	}
	if options.Attachments != nil && !options.Historical {
		appendDetailSection(&bodyObjects, newAttachmentDetailSection(window, *options.Attachments))
	}
	customFields, customSecrets := detailCustomFields(decoded.CustomFields, openFullValue)
	clearSensitive = append(clearSensitive, customSecrets...)
	if customFields != nil {
		appendDetailSection(&bodyObjects, customFields)
	}
	var clearOnce sync.Once
	clear := func() {
		clearOnce.Do(func() {
			clearDetailSecrets(clearSensitive)
			if fullValueView != nil {
				fullValueView.Clear()
				fullValueView = nil
			}
			for _, display := range clearDisplays {
				display.Clear()
			}
		})
	}
	backButton := newIconButton("Back", icons.Back, func() { clear(); options.Back() })
	backButton.Importance = widget.LowImportance
	title := newText(item.Title, titleStyle)
	title.Truncation = fyne.TextTruncateEllipsis
	var entryPreview fyne.CanvasObject
	if item.Metadata.Type == model.LoginItemType {
		entryPreview = newLoginIconPreview(item.Title, item.Metadata.Favicon, pawSize(pawSizeNameDetailIcon))
	} else {
		entryPreview = newIconPreview(resource)
	}
	headerTitle := container.NewBorder(nil, nil, container.NewPadded(newEntryIconPreview(entryPreview)), nil, title)
	var trailing fyne.CanvasObject
	if options.Historical {
		restoreButton := widget.NewButton("Restore", options.Restore)
		restoreButton.Importance = widget.HighImportance
		trailing = restoreButton
	} else {
		more := newIconButton("Entry actions", icons.More, nil)
		more.Importance = widget.LowImportance
		editItem := fyne.NewMenuItem("Edit entry", options.Edit)
		editItem.Icon = icons.Edit
		deleteItem := fyne.NewMenuItem("Delete entry", options.Delete)
		deleteItem.Icon = icons.Delete
		more.OnTapped = func() {
			widget.ShowPopUpMenuAtRelativePosition(fyne.NewMenu("", editItem, fyne.NewMenuItemSeparator(), deleteItem), window.Canvas(), fyne.NewPos(0, more.Size().Height), more)
		}
		editItem.Action = func() { clear(); options.Edit() }
		deleteItem.Action = func() { clear(); options.Delete() }
		trailing = more
	}
	header := newPageHeader(backButton, headerTitle, trailing)
	if options.Historical {
		historyContext := newText("History · "+formatDetailTimestamp(options.CapturedAt), captionStyle)
		historyContext.Alignment = fyne.TextAlignTrailing
		header = container.NewVBox(
			header,
			historyContext,
		)
	}
	dates := []string{}
	for _, date := range []struct {
		label string
		value *uint64
	}{{"Created", item.CreationAt}, {"Modified", item.ModifiedAt}} {
		if date.value == nil {
			continue
		}
		value := formatDetailTimestamp(*date.value)
		dates = append(dates, date.label+" · "+value)
	}
	var footerAction fyne.CanvasObject
	if !options.Historical {
		if history, err := item.History(); err == nil && len(history.Entries) > 0 && options.OpenHistory != nil {
			historyButton := widget.NewButtonWithIcon("History", theme.HistoryIcon(), options.OpenHistory)
			historyButton.Importance = widget.LowImportance
			footerAction = historyButton
		}
	}
	metadataRows := make([]fyne.CanvasObject, 0, 3)
	if len(item.Tags) > 0 {
		tagButtons := make([]fyne.CanvasObject, 0, len(item.Tags))
		for _, tag := range item.Tags {
			button := widget.NewButton(tag, func() {
				if options.OpenTag != nil {
					options.OpenTag(tag)
				}
			})
			button.Importance = widget.LowImportance
			tagButtons = append(tagButtons, button)
		}
		tags := container.New(&tagWrapLayout{gap: theme.Size(theme.SizeNamePadding)}, tagButtons...)
		tagIcon := widget.NewIcon(icons.Tag)
		metadataRows = append(metadataRows, container.NewBorder(nil, nil, tagIcon, nil, tags))
	}
	if len(dates) > 0 {
		if len(item.Tags) > 0 {
			metadataRows = append(metadataRows, widget.NewSeparator())
		}
		dateRow := newDetailMetadata(dates)
		if footerAction != nil {
			dateRow = container.NewBorder(nil, nil, nil, footerAction, dateRow)
			footerAction = nil
		}
		metadataRows = append(metadataRows, dateRow)
	} else if footerAction != nil {
		metadataRows = append(metadataRows, container.NewBorder(nil, nil, nil, footerAction, nil))
	}
	var metadata fyne.CanvasObject
	if len(metadataRows) == 1 {
		metadata = metadataRows[0]
	} else if len(metadataRows) > 1 {
		metadata = container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)), metadataRows...)
	}
	if len(bodyObjects) > 0 {
		bodyObjects = append([]fyne.CanvasObject{widget.NewSeparator()}, bodyObjects...)
	}
	body := newDetailScrollableContent(bodyObjects, metadata)
	bodyScroll = container.NewVScroll(body)
	detailPage = newSecondaryPage(header, nil, bodyScroll)
	return detailPage, clear, nil
}

func detailWiFi(credential cxf.WiFi) (fyne.CanvasObject, []*detailSecret) {
	var fields []fyne.CanvasObject
	var secrets []*detailSecret
	for _, value := range []struct {
		label     string
		field     *cxf.EditableField
		sensitive bool
	}{
		{label: "SSID", field: credential.SSID},
		{label: "Passphrase", field: credential.Passphrase, sensitive: true},
		{label: "Network security type", field: credential.NetworkSecurityType},
		{label: "Hidden network", field: credential.Hidden},
	} {
		if value.field == nil || value.field.Value == "" {
			continue
		}
		if value.sensitive {
			field, secret := detailSecretField(value.label, value.field.Value)
			fields = append(fields, field)
			secrets = append(secrets, secret)
			continue
		}
		label := value.label
		fieldValue := value.field.Value
		text := newText(fieldValue, bodyStyle)
		text.Wrapping = fyne.TextWrapBreak
		copy := newIconButton("Copy "+label, icons.Copy, func() { detailCopy(label, fieldValue) })
		fields = append(fields, newDetailField(label, text, copy))
	}
	if len(fields) == 0 {
		return nil, secrets
	}
	return container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)), fields...), secrets
}

func detailAPIKey(credential cxf.APIKey) (fyne.CanvasObject, []*detailSecret) {
	var fields []fyne.CanvasObject
	var secrets []*detailSecret
	if credential.Key != nil {
		field, secret := detailSecretField("API key", credential.Key.Value)
		if field != nil {
			fields = append(fields, field)
			secrets = append(secrets, secret)
		}
	}
	for _, value := range []struct {
		label string
		field *cxf.EditableField
	}{
		{label: "Username", field: credential.Username},
		{label: "Key type", field: credential.KeyType},
		{label: "URL", field: credential.URL},
		{label: "Valid from", field: credential.ValidFrom},
		{label: "Expiry date", field: credential.ExpiryDate},
	} {
		if value.field == nil || value.field.Value == "" {
			continue
		}
		label := value.label
		fieldValue := value.field.Value
		text := newText(fieldValue, bodyStyle)
		text.Wrapping = fyne.TextWrapBreak
		copy := newIconButton("Copy "+label, icons.Copy, func() { detailCopy(label, fieldValue) })
		fields = append(fields, newDetailField(label, text, copy))
	}
	if len(fields) == 0 {
		return nil, secrets
	}
	return container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)), fields...), secrets
}

func detailCreditCard(credential cxf.CreditCard) (fyne.CanvasObject, []*detailSecret) {
	var fields []fyne.CanvasObject
	var secrets []*detailSecret
	for _, value := range []struct {
		label     string
		field     *cxf.EditableField
		sensitive bool
	}{
		{label: "Card number", field: credential.Number, sensitive: true},
		{label: "Full name", field: credential.FullName},
		{label: "Card type", field: credential.CardType},
		{label: "Expiry date", field: credential.ExpiryDate},
		{label: "Verification number", field: credential.VerificationNumber, sensitive: true},
		{label: "PIN", field: credential.PIN, sensitive: true},
		{label: "Valid from", field: credential.ValidFrom},
	} {
		if value.field == nil || value.field.Value == "" {
			continue
		}
		if value.sensitive {
			field, secret := detailSecretField(value.label, value.field.Value)
			fields = append(fields, field)
			secrets = append(secrets, secret)
			continue
		}
		label := value.label
		fieldValue := value.field.Value
		text := newText(fieldValue, bodyStyle)
		text.Wrapping = fyne.TextWrapBreak
		copy := newIconButton("Copy "+label, icons.Copy, func() { detailCopy(label, fieldValue) })
		fields = append(fields, newDetailField(label, text, copy))
	}
	if len(fields) == 0 {
		return nil, secrets
	}
	return container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNamePadding)), fields...), secrets
}

func detailSSHKey(window fyne.Window, title string, credential cxf.SSHKey, passphrase *cxf.BasicAuth, openFullValue func(string, string, bool, func(string))) ([]fyne.CanvasObject, []*detailSecret, error) {
	privateText, publicText, fingerprint, err := model.FormatSSHKey(credential)
	if err != nil {
		return nil, nil, err
	}
	var details []fyne.CanvasObject
	var secrets []*detailSecret
	if passphrase != nil && passphrase.Password != nil {
		field, secret := detailSecretField("Passphrase", passphrase.Password.Value)
		if field != nil {
			appendDetailSection(&details, field)
			secrets = append(secrets, secret)
		}
	}
	algorithm := newText(strings.ToUpper(strings.TrimPrefix(credential.KeyType, "ssh-")), bodyStyle)
	algorithm.Wrapping = fyne.TextWrapOff
	appendDetailSection(&details, container.NewBorder(nil, nil, newText("SSH key", sectionTitleStyle), algorithm, nil))
	fingerprintValue := newText(fingerprint, bodyStyle)
	fingerprintValue.TextStyle.Monospace = true
	fingerprintValue.Wrapping = fyne.TextWrapBreak
	copyFingerprint := newIconButton("Copy fingerprint", icons.Copy, func() { detailCopy("Fingerprint", fingerprint) })
	appendDetailSection(&details, newDetailField("Fingerprint", fingerprintValue, copyFingerprint))
	if credential.KeyComment != "" {
		comment := newText(credential.KeyComment, bodyStyle)
		comment.Wrapping = fyne.TextWrapBreak
		comment.Selectable = true
		copyComment := newIconButton("Copy comment", icons.Copy, func() { detailCopy("Comment", credential.KeyComment) })
		appendDetailSection(&details, newDetailField("Comment", comment, copyComment))
	}

	publicKey := newText(publicText, bodyStyle)
	publicKey.TextStyle.Monospace = true
	publicKey.Wrapping = fyne.TextWrapBreak
	publicKey.Selectable = true
	filename := sshKeyFilename(title)
	copyPublic := newIconButton("Copy public key", icons.Copy, func() { detailCopy("Public key", publicText) })
	downloadPublic := newIconButton("Download public key", icons.Download, func() { detailDownload(window, filename+".pub", publicText) })
	appendDetailSection(&details, newDetailMultilineField("Public key", publicKey, copyPublic, downloadPublic))
	privateValue := &detailSecret{value: privateText, label: "private key"}
	copyPrivate := newIconButton("Copy private key", icons.Copy, func() { detailCopy("Private key", privateValue.value) })
	downloadPrivate := newIconButton("Download private key", icons.Download, func() {
		detailDownload(window, filename+".key", privateValue.value)
	})
	toggle := newIconButton("Show private key", icons.Show, func() {
		openFullValue("Private key", privateValue.value, true, func(value string) {
			detailDownload(window, filename+".key", value)
		})
	})
	appendDetailSection(&details, newDetailFieldHeader("Private key", toggle, copyPrivate, downloadPrivate))
	secrets = append(secrets, privateValue)
	return details, secrets, nil
}

// detailCustomFields renders the groups and returns their reveal controls for cleanup.
func detailCustomFields(groups []model.CustomFieldsGroup, openFullValue func(string, string, bool, func(string))) (fyne.CanvasObject, []*detailSecret) {
	var secrets []*detailSecret
	var ungrouped []fyne.CanvasObject
	var named []model.CustomFieldsGroup
	for _, group := range groups {
		if group.Credential.Label == "" {
			for _, field := range group.Credential.Fields {
				if object, secret := detailCustomField(field, openFullValue); object != nil {
					if len(ungrouped) > 0 {
						ungrouped = append(ungrouped, widget.NewSeparator())
					}
					ungrouped = append(ungrouped, object)
					if secret != nil {
						secrets = append(secrets, secret)
					}
				}
			}
			continue
		}
		named = append(named, group)
	}

	sections := make([]fyne.CanvasObject, 0, 2)
	if len(ungrouped) > 0 {
		sections = append(sections, container.NewVBox(ungrouped...))
	}
	if len(ungrouped) > 0 && len(named) > 0 {
		sections = append(sections, widget.NewSeparator())
	}
	for _, group := range named {
		var fields []fyne.CanvasObject
		for _, field := range group.Credential.Fields {
			if object, secret := detailCustomField(field, openFullValue); object != nil {
				if len(fields) > 0 {
					fields = append(fields, widget.NewSeparator())
				}
				fields = append(fields, object)
				if secret != nil {
					secrets = append(secrets, secret)
				}
			}
		}
		if len(fields) == 0 {
			fields = append(fields, newText("Empty", captionStyle))
		}
		item := widget.NewAccordionItem(group.Credential.Label, container.NewPadded(container.NewVBox(fields...)))
		item.Open = true
		accordion := widget.NewAccordion(item)
		sections = append(sections, newCustomFieldsSectionCard(accordion))
	}
	if len(sections) == 0 {
		return nil, nil
	}
	return container.NewVBox(sections...), secrets
}

func detailCustomField(field cxf.EditableField, openFullValue func(string, string, bool, func(string))) (fyne.CanvasObject, *detailSecret) {
	if field.Label == "" && field.Value == "" {
		return nil, nil
	}
	if field.FieldType == cxf.FieldTypeConcealedString && isLongText(field.Value) {
		title := field.Label
		if title == "" {
			title = "Custom field"
		}
		value := &detailSecret{value: field.Value, label: title}
		eye := newIconButton("Show "+title, icons.Show, func() { openFullValue(title, value.value, false, nil) })
		copy := newIconButton("Copy "+title, icons.Copy, func() { detailCopy(title, value.value) })
		return newDetailFieldHeader(field.Label, eye, copy), value
	}
	if field.FieldType == cxf.FieldTypeConcealedString {
		if field.Value == "" {
			if field.Label == "" {
				return newText("", bodyStyle), nil
			}
			return newDetailField(field.Label, newText("", bodyStyle)), nil
		}
		return detailSecretField(field.Label, field.Value)
	}
	value := newText(field.Value, bodyStyle)
	value.Wrapping = fyne.TextWrapBreak
	value.Selectable = true
	copyLabel := field.Label
	if copyLabel == "" {
		copyLabel = "value"
	}
	copy := newIconButton("Copy "+copyLabel, icons.Copy, func() { detailCopy(copyLabel, field.Value) })
	if isLongText(field.Value) {
		preview := newDetailTextPreview(field.Value, func() { openFullValue(copyLabel, field.Value, false, nil) })
		return newDetailField(field.Label, preview, copy), nil
	}
	if field.Label == "" {
		return container.NewBorder(nil, nil, nil, copy, value), nil
	}
	return newDetailField(field.Label, value, copy), nil
}

func sshKeyFilename(title string) string {
	filename := strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(strings.TrimSpace(title))
	if filename == "" || filename == "." || filename == ".." {
		return "ssh-key"
	}
	return filename
}

func detailDownload(window fyne.Window, filename, value string) {
	save := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		if writer == nil {
			return
		}
		data := []byte(value)
		written, err := writer.Write(data)
		if err == nil && written != len(data) {
			err = io.ErrShortWrite
		}
		if err != nil {
			_ = writer.Close()
			dialog.ShowError(err, window)
			return
		}
		if err := writer.Close(); err != nil {
			dialog.ShowError(err, window)
			return
		}
		fyne.CurrentApp().SendNotification(&fyne.Notification{Title: "Paw", Content: filename + " saved"})
	}, window)
	save.SetFileName(filename)
	configureFilePicker(save)
	save.Show()
}

func detailCopy(label, value string) {
	fyne.CurrentApp().Clipboard().SetContent(value)
	fyne.CurrentApp().SendNotification(&fyne.Notification{Title: "Paw", Content: label + " copied"})
}

func detailWebsites(addresses []string) fyne.CanvasObject {
	rows := make([]fyne.CanvasObject, 0, len(addresses))
	for _, address := range addresses {
		if row := detailWebsiteRow(address); row != nil {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	label := "Websites"
	if len(rows) == 1 {
		label = "Website"
	}
	return newDetailField(label, container.NewVBox(rows...))
}

func detailWebsiteRow(address string) fyne.CanvasObject {
	if strings.TrimSpace(address) == "" {
		return nil
	}
	copyWebsite := newIconButton("Copy Website", icons.Copy, func() { detailCopy("Website", address) })
	var value fyne.CanvasObject
	var rowActions []fyne.CanvasObject
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		value = newText(address, bodyStyle)
		rowActions = []fyne.CanvasObject{copyWebsite}
	} else {
		link := widget.NewHyperlink(address, parsed)
		link.SizeName = bodyStyle.size
		link.Wrapping = fyne.TextWrapBreak
		open := newIconButton("Open website", icons.External, func() {
			if err := fyne.CurrentApp().OpenURL(parsed); err != nil {
				fyne.LogError("could not open website", err)
			}
		})
		value = link
		rowActions = []fyne.CanvasObject{open, copyWebsite}
	}
	actions := container.NewVBox(detailActions(rowActions...), layout.NewSpacer())
	return container.NewBorder(nil, nil, nil, actions, value)
}

// preserveLineEdgeSpaces keeps leading and trailing spaces visible in Fyne labels.
func preserveLineEdgeSpaces(value string) string {
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		leading := len(line) - len(strings.TrimLeft(line, " "))
		trailing := len(line) - len(strings.TrimRight(line, " "))
		if leading+trailing > len(line) {
			trailing = len(line) - leading
		}
		lines[index] = strings.Repeat("\u00a0", leading) + line[leading:len(line)-trailing] + strings.Repeat("\u00a0", trailing)
	}
	return strings.Join(lines, "\n")
}

func detailTOTP(ctx context.Context, credential cxf.TOTP) (*TOTPDisplay, fyne.CanvasObject) {
	display, ok := newTOTPDisplay(credential)
	if !ok {
		return nil, nil
	}
	go display.Run(ctx)
	return display, container.NewVBox(newText("Verification code", sectionTitleStyle), display.View())
}
