// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"weak"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// codesEntry uses summary metadata so a login keeps the same identity and
// remains searchable while its TOTP credential is still being loaded.
type codesEntry struct {
	Title, Subtitle string
	ItemID          string
	Icon            fyne.Resource
	Credential      cxf.TOTP
	summary         *cxf.Item
	requested       bool
	needsCheck      bool
	unavailable     bool
}

type codeEntryOpener interface {
	openCodeEntry(itemID string)
}

type loginCodesStore interface {
	LoadLoginCodes(context.Context, *model.Vault) (storage.LoginCodes, error)
	SaveLoginTOTPStatuses(*model.Vault, storage.LoginCodes) error
}

// setCodesVisible starts or stops loading codes for the current page.
func (a *app) setCodesVisible(visible bool) fyne.CanvasObject {
	if !visible {
		a.hideCodesView()
		return nil
	}
	return a.openCodes(a.storage)
}

// prepareCodesView builds the list from summaries without opening login files.
func (a *app) prepareCodesView() {
	vault := a.vault
	view := &codesView{opener: a}
	if vault != nil && len(vault.Accounts) == 1 {
		for _, summary := range vault.Accounts[0].Items {
			status, err := model.LoginTOTPStatus(&summary)
			if err != nil || status == model.TOTPAbsent {
				continue
			}
			entry := newCodesEntry(summary)
			entry.summary = &summary
			entry.needsCheck = status == model.TOTPUnknown
			view.entries = append(view.entries, entry)
		}
	}
	view.build()
	// Let Fyne measure the list before the user opens Codes.
	view.View.MinSize()
	a.preparedCodes = view
}

func (a *app) openCodes(store loginCodesStore) fyne.CanvasObject {
	if a.codesView != nil {
		return a.codesView.View
	}
	if a.preparedCodes == nil {
		a.prepareCodesView()
	}
	view := a.preparedCodes
	a.codesView = view
	view.closed = false
	if len(view.entries) > 0 {
		vault := a.vault
		// The reader replaces the item list with one batch at a time.
		// Copy the account slice so it cannot change the live vault.
		snapshot := *vault
		snapshot.Accounts = slices.Clone(vault.Accounts)
		ctx, cancel := context.WithCancel(context.Background())
		a.codesCancel = cancel
		view.requests = make(chan cxf.Item, len(view.entries))
		go view.loadVisible(ctx, store, vault, snapshot, view.requests)
		go view.run(ctx)
	}
	return view.View
}

func newCodesEntry(summary cxf.Item) codesEntry {
	entry := codesEntry{
		Title:  summary.Title,
		ItemID: summary.ID,
		Icon:   summaryIcon(&summary),
	}
	if summary.Subtitle != nil {
		entry.Subtitle = *summary.Subtitle
	}
	return entry
}

// codesView displays the TOTP credentials belonging to the active vault.
type codesView struct {
	entries  []codesEntry
	visible  []int
	query    string
	rows     []weak.Pointer[codeRow]
	View     fyne.CanvasObject
	list     *widget.List
	opener   codeEntryOpener
	closed   bool
	requests chan cxf.Item
	count    *widget.Label
	body     *fyne.Container
}

func validCodeCredential(credential cxf.TOTP) bool {
	if totpHasher(credential) == nil || credential.Digits < otp.MinDigits || credential.Digits > otp.MaxDigits {
		return false
	}
	_, err := otp.DecodeBase32Secret(credential.Secret)
	return err == nil
}

// newCodesView builds a list using codes that are already loaded.
func newCodesView(ctx context.Context, entries []codesEntry, opener codeEntryOpener) *codesView {
	view := &codesView{opener: opener}
	for _, entry := range entries {
		if validCodeCredential(entry.Credential) {
			view.entries = append(view.entries, entry)
		}
	}
	view.build()
	if len(view.entries) > 0 {
		go view.run(ctx)
	}
	return view
}

func (v *codesView) build() {
	slices.SortStableFunc(v.entries, func(a, b codesEntry) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	v.list = widget.NewList(func() int { return len(v.visible) }, v.createRow, v.bindRow)
	v.list.OnSelected = func(index widget.ListItemID) {
		v.list.Unselect(index)
		v.openRow(index)
	}
	v.count = newText("", bodyStyle)
	v.count.Wrapping = fyne.TextWrapOff
	heading := container.NewBorder(nil, nil, newText("Verification codes", headingStyle), v.count, nil)
	search := newSearchEntry("Search codes…", "", func(value string) {
		query := strings.ToLower(strings.TrimSpace(value))
		if query == v.query {
			return
		}
		v.query = query
		v.updateContent()
		if len(v.visible) > 0 {
			v.list.ScrollToTop()
		}
	})
	v.body = container.NewStack()
	v.View = container.NewBorder(container.NewVBox(heading, search), nil, nil, nil, v.body)
	v.updateContent()
}

func (v *codesView) updateContent() {
	v.visible = v.visible[:0]
	count := 0
	for index := range v.entries {
		entry := &v.entries[index]
		var tags []string
		if entry.summary != nil {
			tags = entry.summary.Tags
		}
		if !matchesEntrySearch(v.query, entry.Title, entry.Subtitle, tags) {
			continue
		}
		v.visible = append(v.visible, index)
		// A login with a missing flag counts only after we find its code.
		if !entry.needsCheck {
			count++
		}
	}
	v.count.SetText(codeCountLabel(count))
	if len(v.visible) > 0 {
		v.body.Objects = []fyne.CanvasObject{v.list}
	} else {
		message, hint := "No verification codes", "Verification codes from your login items will appear here."
		if len(v.entries) > 0 {
			message, hint = "No results found", "Try a different search."
		}
		title := newText(message, headingStyle)
		title.Alignment = fyne.TextAlignCenter
		description := newText(hint, captionStyle)
		description.Alignment = fyne.TextAlignCenter
		v.body.Objects = []fyne.CanvasObject{container.NewCenter(container.NewVBox(title, description))}
	}
	v.body.Refresh()
}

// codeRow uses the same widgets when it shows a different login.
type codeRow struct {
	widget.BaseWidget
	header  *ActionRow
	preview *iconPreview
	display *TOTPDisplay
	content fyne.CanvasObject
	index   widget.ListItemID
	itemID  string
}

func (r *codeRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (v *codesView) createRow() fyne.CanvasObject {
	row := &codeRow{
		preview: newLoginIconPreview("", icons.Login, pawSize(pawSizeNameListIcon)),
		display: newTOTPDisplayWidgets(),
		index:   -1,
	}
	row.header = NewActionRow("Login", " ", icons.Login, func() { v.openRow(row.index) })
	row.header.SetLeadingObject(container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconFrame)), row.preview))
	row.header.SetFlat(true)
	row.content = container.NewVBox(row.header, row.display.View())
	row.ExtendBaseWidget(row)
	return row
}

func (v *codesView) bindRow(index widget.ListItemID, object fyne.CanvasObject) {
	row := object.(*codeRow)
	if v.closed {
		return
	}
	entry := &v.entries[v.visible[index]]
	// The same row can need a new code after the user returns to this page.
	if entry.summary != nil && !entry.requested && v.requests != nil {
		v.requests <- *entry.summary
		entry.requested = true
	}
	row.header.detail.SetText(entry.Subtitle)
	if row.index == index && row.itemID == entry.ItemID {
		return
	}
	if row.index < 0 {
		// Keep track of rows to update and clear their codes.
		// Fyne can still free rows it no longer uses.
		v.rows = append(v.rows, weak.Make(row))
	}
	row.index = index
	row.itemID = entry.ItemID
	row.header.title.SetText(entry.Title)
	favicon, _ := entry.Icon.(*model.Favicon)
	row.preview.SetLogin(entry.Title, favicon)
	row.showCode(entry)
	row.content.Refresh()
}

func (row *codeRow) showCode(entry *codesEntry) {
	row.display.Clear()
	if entry.Credential.Secret != "" {
		row.display.settings = entry.Credential
		row.display.Update()
		row.display.copy.Enable()
		return
	}
	row.display.copy.Disable()
	if entry.unavailable {
		row.display.code.SetText("Unavailable")
	} else {
		row.display.code.SetText("…")
	}
}

func (v *codesView) loadVisible(ctx context.Context, store loginCodesStore, vault *model.Vault, snapshot model.Vault, requests <-chan cxf.Item) {
	for {
		select {
		case <-ctx.Done():
			return
		case summary := <-requests:
			if ctx.Err() != nil {
				return
			}
			summaries := []cxf.Item{summary}
			// Read rows that Fyne showed together in one storage call.
			for range len(requests) {
				summaries = append(summaries, <-requests)
			}
			snapshot.Accounts[0].Items = summaries
			result, err := store.LoadLoginCodes(ctx, &snapshot)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				slog.Warn("could not load all visible login codes", "component", "ui")
			}
			fyne.DoAndWait(func() {
				if ctx.Err() != nil {
					return
				}
				v.applyCodes(summaries, result)
				if err := store.SaveLoginTOTPStatuses(vault, result); err != nil {
					slog.Warn("could not save login TOTP statuses", "component", "ui", "error", err)
				}
			})
		}
	}
}

func (v *codesView) applyCodes(summaries []cxf.Item, codes storage.LoginCodes) {
	// An item can be read successfully without having a code.
	loaded := make(map[string]codesEntry, len(summaries))
	for _, summary := range summaries {
		loaded[summary.ID] = codesEntry{}
	}
	for _, code := range codes.Codes {
		if validCodeCredential(code.Credential) {
			loaded[code.Summary.ID] = codesEntry{Credential: code.Credential}
		}
	}
	changed := false
	entries := v.entries[:0]
	for _, entry := range v.entries {
		result, found := loaded[entry.ItemID]
		if found {
			available := result.Credential.Secret != ""
			if entry.needsCheck {
				switch codes.DiscoveredTOTPStatus(entry.ItemID) {
				case model.TOTPAbsent:
					changed = true
					continue
				case model.TOTPPresent:
					changed = true
					entry.needsCheck = false
				}
			}
			entry.unavailable = !available
			if available {
				entry.Credential = result.Credential
			}
			loaded[entry.ItemID] = entry
		}
		entries = append(entries, entry)
	}
	clear(v.entries[len(entries):])
	v.entries = entries
	for _, pointer := range v.rows {
		row := pointer.Value()
		if row == nil {
			continue
		}
		entry := loaded[row.itemID]
		if entry.ItemID != "" {
			row.showCode(&entry)
			row.content.Refresh()
		}
	}
	if changed {
		v.updateContent()
	}
}

func (v *codesView) openRow(index widget.ListItemID) {
	if !v.closed && index >= 0 && index < len(v.visible) && v.opener != nil {
		v.opener.openCodeEntry(v.entries[v.visible[index]].ItemID)
	}
}

// Clear removes code values and secrets so the list can be shown again safely.
func (v *codesView) Clear() {
	v.closed = true
	v.requests = nil
	for index := range v.entries {
		entry := &v.entries[index]
		entry.Credential = cxf.TOTP{}
		entry.requested = false
		entry.unavailable = false
	}
	for _, pointer := range v.rows {
		if row := pointer.Value(); row != nil {
			row.header.detail.SetText("")
			row.showCode(&codesEntry{})
		}
	}
}

func (v *codesView) run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fyne.DoAndWait(func() {
				if ctx.Err() == nil {
					v.updateDisplays(time.Now())
				}
			})
		}
	}
}

func (v *codesView) updateDisplays(now time.Time) {
	live := v.rows[:0]
	for _, pointer := range v.rows {
		if row := pointer.Value(); row != nil {
			row.display.updateAt(now)
			live = append(live, pointer)
		}
	}
	v.rows = live
}

func codeCountLabel(count int) string {
	if count == 1 {
		return "1 code"
	}
	return fmt.Sprintf("%d codes", count)
}
