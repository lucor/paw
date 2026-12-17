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
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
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
	period          uint16
	requested       bool
	unavailable     bool
}

type codesListItem struct {
	entry  int // negative for a header
	period uint16
}

type codeEntryOpener interface {
	openCodeEntry(itemID string)
}

type loginCodesStore interface {
	LoadLoginCodes(context.Context, *model.Vault) (storage.LoginCodes, error)
	SaveLoginTOTPPeriods(*model.Vault, storage.LoginCodes) error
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
	view := &codesView{opener: a}
	view.readSummaries(a.vault, nil)
	view.build()
	// Let Fyne measure the list before the user opens Codes.
	view.View.MinSize()
	a.preparedCodes = view
}

// Read the live summaries after backfill because storage skips changed items
// and replaces the account slice on success. Unsaved periods last one visit.
func (v *codesView) readSummaries(vault *model.Vault, unsaved *storage.LoginCodes) {
	v.entries = nil
	v.retryIndex = unsaved != nil
	if vault != nil && len(vault.Accounts) == 1 {
		for _, summary := range vault.Accounts[0].Items {
			period, indexed, err := model.LoginTOTPPeriod(&summary)
			if err == nil && !indexed && unsaved != nil {
				period, indexed = unsaved.PeriodForSummary(summary)
			}
			if err != nil || (indexed && period == 0) {
				continue
			}
			entry := newCodesEntry(summary)
			entry.summary = &summary
			entry.period = period
			entry.unavailable = !indexed
			v.entries = append(v.entries, entry)
		}
	}
	v.sortEntries()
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
	view.now = time.Now()
	if view.retryIndex {
		view.readSummaries(a.vault, nil)
		view.indexing = slices.ContainsFunc(view.entries, needsPeriod)
		view.updateContent()
	}
	if len(view.entries) > 0 {
		vault := a.vault
		// The reader replaces the item list with one batch at a time.
		// Copy the account slice so it cannot change the live vault.
		snapshot := *vault
		snapshot.Accounts = slices.Clone(vault.Accounts)
		ctx, cancel := context.WithCancel(context.Background())
		a.codesCancel = cancel
		view.requests = make(chan cxf.Item, len(view.entries))
		var unindexed []cxf.Item
		for _, entry := range view.entries {
			if entry.period == 0 {
				unindexed = append(unindexed, *entry.summary)
			}
		}
		if len(unindexed) > 0 {
			if !view.indexing {
				view.indexing = true
				view.updateContent()
			}
			// Preparation can happen at unlock, before Codes is visible.
			view.activity.Show()
			view.activity.Start()
		}
		go view.load(ctx, store, vault, snapshot, unindexed, view.requests)
		go view.run(ctx)
	}
	view.toolbarCountdown.updateAt(view.now)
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
	entries          []codesEntry
	visible          []codesListItem
	query            string
	rows             []weak.Pointer[codeRow]
	View             fyne.CanvasObject
	list             *widget.List
	opener           codeEntryOpener
	closed           bool
	indexing         bool
	activity         *widget.Activity
	retryIndex       bool
	requests         chan cxf.Item
	count            *widget.Label
	body             *fyne.Container
	toolbarCountdown *codesCountdown
	now              time.Time
}

// newCodesView builds a list using codes that are already loaded.
func newCodesView(ctx context.Context, entries []codesEntry, opener codeEntryOpener) *codesView {
	view := &codesView{opener: opener}
	for _, entry := range entries {
		entry.period = model.UsableTOTPPeriod(entry.Credential)
		if entry.period != 0 {
			view.entries = append(view.entries, entry)
		}
	}
	view.sortEntries()
	view.build()
	if len(view.entries) > 0 {
		go view.run(ctx)
	}
	return view
}

func needsPeriod(entry codesEntry) bool { return entry.period == 0 }

func (v *codesView) sortEntries() {
	slices.SortStableFunc(v.entries, func(a, b codesEntry) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
}

func (v *codesView) build() {
	v.now = time.Now()
	v.indexing = slices.ContainsFunc(v.entries, needsPeriod)
	v.list = widget.NewList(func() int { return len(v.visible) }, v.createRow, v.bindRow)
	v.list.HideSeparators = true
	v.list.OnSelected = func(index widget.ListItemID) {
		v.list.Unselect(index)
		v.openRow(index)
	}
	v.count = newText("", bodyStyle)
	v.count.Wrapping = fyne.TextWrapOff
	title := newText("Verification codes", titleStyle)
	title.Truncation = fyne.TextTruncateEllipsis
	v.toolbarCountdown = newCodesCountdown()
	toolbar := container.NewHBox(container.NewCenter(v.count), v.toolbarCountdown)
	heading := container.NewBorder(nil, nil, nil, toolbar, title)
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
	count, toolbarPeriod := v.groupVisible()
	v.toolbarCountdown.setPeriod(toolbarPeriod, v.now)
	v.count.SetText(codeCountLabel(count))
	if len(v.visible) > 0 {
		v.body.Objects = []fyne.CanvasObject{v.list}
	} else if v.indexing {
		if v.activity == nil {
			v.activity = widget.NewActivity()
			v.activity.Hide()
		}
		message := newText("Loading verification codes…", bodyStyle)
		message.Wrapping = fyne.TextWrapOff
		status := container.NewHBox(container.NewCenter(v.activity), message)
		v.body.Objects = []fyne.CanvasObject{container.NewCenter(status)}
	} else {
		message, hint := "No verification codes", "Verification codes from your login items will appear here."
		if len(v.entries) > 0 {
			message, hint = "No results found", "Try a different search."
		}
		title := newText(message, headingStyle)
		title.Alignment = fyne.TextAlignCenter
		description := newText(hint, captionStyle)
		description.Alignment = fyne.TextAlignCenter
		content := container.NewVBox(title, description)
		v.body.Objects = []fyne.CanvasObject{container.NewCenter(content)}
	}
	v.View.Refresh()
}

func (v *codesView) groupVisible() (count int, toolbarPeriod uint16) {
	v.visible = v.visible[:0]
	groups := make(map[uint16][]int)
	var periods []uint16
	for index := range v.entries {
		entry := &v.entries[index]
		var tags []string
		if entry.summary != nil {
			tags = entry.summary.Tags
		}
		if !matchesEntrySearch(v.query, entry.Title, entry.Subtitle, tags) {
			continue
		}
		if entry.period > 0 {
			count++
		}
		if v.indexing {
			continue
		}
		if entry.period > 0 && len(groups[entry.period]) == 0 {
			periods = append(periods, entry.period)
		}
		groups[entry.period] = append(groups[entry.period], index)
	}
	slices.Sort(periods)
	if len(periods) == 1 {
		toolbarPeriod = periods[0]
	}
	for _, period := range periods {
		if len(periods) > 1 {
			v.visible = append(v.visible, codesListItem{entry: -1, period: period})
		}
		for _, index := range groups[period] {
			v.visible = append(v.visible, codesListItem{entry: index})
		}
	}
	if unresolved := groups[0]; len(unresolved) > 0 {
		v.visible = append(v.visible, codesListItem{entry: -1})
		for _, index := range unresolved {
			v.visible = append(v.visible, codesListItem{entry: index})
		}
	}
	return count, toolbarPeriod
}

// codeRow uses the same widgets when it shows a different login.
type codeRow struct {
	widget.BaseWidget
	title      *widget.Label
	username   *widget.Label
	preview    *iconPreview
	display    *TOTPDisplay
	countdown  *codesCountdown
	period     *widget.Label
	credential *fyne.Container
	header     *fyne.Container
	content    *fyne.Container
	index      widget.ListItemID
	itemID     string
}

func (r *codeRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (v *codesView) createRow() fyne.CanvasObject {
	row := &codeRow{
		title:     newText(" ", itemTitleStyle),
		username:  newText(" ", captionStyle),
		preview:   newLoginIconPreview("", icons.Login, pawSize(pawSizeNameListIcon)),
		display:   newTOTPCodeDisplay(titleStyle),
		countdown: newCodesCountdown(),
		period:    newText("", sectionTitleStyle),
		index:     -1,
	}
	row.title.Truncation = fyne.TextTruncateEllipsis
	row.username.Wrapping = fyne.TextWrapOff
	row.username.Truncation = fyne.TextTruncateEllipsis
	row.display.code.Alignment = fyne.TextAlignTrailing
	// Reserve room for ten digits and a space when Fyne measures the template.
	row.display.code.SetText("00000 00000")
	actions := container.NewHBox(container.NewCenter(row.display.code), container.NewCenter(row.display.copy))
	icon := container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconFrame)), row.preview))
	// Overlap the labels' empty inner padding to keep the two lines close
	// without applying a separate theme scope to every pooled row.
	insets := 2 * theme.Size(theme.SizeNameInnerPadding)
	text := container.New(layout.NewCustomPaddedVBoxLayout(-insets), layout.NewSpacer(), row.title, row.username, layout.NewSpacer())
	row.credential = container.NewBorder(nil, nil, icon, actions, text)
	period := container.NewVBox(layout.NewSpacer(), row.period, layout.NewSpacer())
	row.header = container.NewBorder(nil, nil, nil, container.NewCenter(row.countdown), period)
	// Both layouts contribute to the fresh template's minimum height, so
	// Fyne can use the same height and its fast scroll path for every item.
	row.content = container.NewStack(row.header, row.credential)
	row.ExtendBaseWidget(row)
	return row
}

func (v *codesView) bindRow(index widget.ListItemID, object fyne.CanvasObject) {
	row := object.(*codeRow)
	if v.closed {
		return
	}
	wasCredential := row.index >= 0 && !row.credential.Hidden
	if row.index < 0 {
		// Keep track of rows to update and clear their codes.
		// Fyne can still free rows it no longer uses.
		v.rows = append(v.rows, weak.Make(row))
	}
	row.index = index
	item := v.visible[index]
	if item.entry < 0 {
		if wasCredential {
			row.title.SetText("")
			row.username.SetText("")
		}
		row.itemID = ""
		row.display.Clear()
		row.display.copy.Disable()
		row.credential.Hide()
		if row.header.Hidden || row.countdown.period != item.period || row.period.Text == "" {
			if item.period == 0 {
				row.period.SetText("Unavailable logins")
			} else {
				row.period.SetText(fmt.Sprintf("%d-second codes", item.period))
			}
			row.header.Show()
		}
		row.countdown.setPeriod(item.period, v.now)
		row.header.Layout.Layout(row.header.Objects, row.header.Size())
		row.content.Layout.Layout(row.content.Objects, row.Size())
		return
	}
	entry := &v.entries[item.entry]
	if entry.period != 0 && entry.summary != nil && !entry.requested && v.requests != nil {
		v.requests <- *entry.summary
		entry.requested = true
	}
	if wasCredential && row.itemID == entry.ItemID {
		row.display.updateAt(v.now)
		return
	}
	row.itemID = entry.ItemID
	if row.title.Text != entry.Title {
		row.title.SetText(entry.Title)
	}
	if row.username.Text != entry.Subtitle {
		row.username.SetText(entry.Subtitle)
	}
	favicon, _ := entry.Icon.(*model.Favicon)
	row.preview.SetLogin(entry.Title, favicon)
	row.showCode(entry.Credential, entry.unavailable, v.now)
	row.header.Hide()
	row.countdown.setPeriod(0, v.now)
	row.credential.Show()
	row.content.Layout.Layout(row.content.Objects, row.Size())
}

func (row *codeRow) showCode(credential cxf.TOTP, unavailable bool, now time.Time) {
	row.display.settings = credential
	row.display.codeValue = ""
	if row.display.updateAt(now) {
		row.display.copy.Enable()
	} else {
		row.display.copy.Disable()
		status := "…"
		if unavailable {
			status = "Unavailable"
		}
		if row.display.code.Text != status {
			row.display.code.SetText(status)
		}
	}
	// Reallocate the text column when binding a code with a different
	// length. Paw's tabular digits preserve this width at rollover.
	row.credential.Layout.Layout(row.credential.Objects, row.credential.Size())
}

func (v *codesView) load(ctx context.Context, store loginCodesStore, vault *model.Vault, snapshot model.Vault, unindexed []cxf.Item, requests <-chan cxf.Item) {
	if len(unindexed) > 0 {
		v.indexPeriods(ctx, store, vault, snapshot, unindexed)
	}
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
			})
		}
	}
}

func (v *codesView) indexPeriods(ctx context.Context, store loginCodesStore, vault *model.Vault, snapshot model.Vault, unindexed []cxf.Item) {
	snapshot.Accounts[0].Items = unindexed
	result, err := store.LoadLoginCodes(ctx, &snapshot)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		slog.Warn("could not index all login codes", "component", "ui")
	}
	result.Codes = nil
	fyne.DoAndWait(func() {
		if ctx.Err() != nil {
			return
		}
		var unsaved *storage.LoginCodes
		if err := store.SaveLoginTOTPPeriods(vault, result); err != nil {
			slog.Warn("could not save login TOTP periods", "component", "ui", "error", err)
			unsaved = &result
		}
		v.readSummaries(vault, unsaved)
		v.stopActivity()
		v.indexing = false
		// Backfill needs only the discovered periods. The viewport will
		// request credentials if and when their rows are shown.
		v.updateContent()
	})
}

func (v *codesView) applyCodes(summaries []cxf.Item, codes storage.LoginCodes) {
	loaded := make(map[string]cxf.TOTP, len(summaries))
	for _, summary := range summaries {
		loaded[summary.ID] = cxf.TOTP{}
	}
	for _, code := range codes.Codes {
		loaded[code.Summary.ID] = code.Credential
	}
	for index := range v.entries {
		entry := &v.entries[index]
		if credential, found := loaded[entry.ItemID]; found {
			entry.Credential = credential
			entry.unavailable = credential.Secret == ""
		}
	}
	for _, pointer := range v.rows {
		row := pointer.Value()
		if row == nil || row.itemID == "" {
			continue
		}
		if credential, found := loaded[row.itemID]; found {
			row.showCode(credential, credential.Secret == "", v.now)
		}
	}
}

func (v *codesView) openRow(index widget.ListItemID) {
	if !v.closed && index >= 0 && index < len(v.visible) && v.opener != nil {
		if entry := v.visible[index].entry; entry >= 0 {
			v.opener.openCodeEntry(v.entries[entry].ItemID)
		}
	}
}

func (v *codesView) stopActivity() {
	if v.activity != nil {
		v.activity.Stop()
		v.activity.Hide()
	}
}

// Clear removes code values and secrets so the list can be shown again safely.
func (v *codesView) Clear() {
	v.closed = true
	v.stopActivity()
	v.requests = nil
	for index := range v.entries {
		entry := &v.entries[index]
		entry.Credential = cxf.TOTP{}
		entry.requested = false
		if entry.period != 0 {
			entry.unavailable = false
		}
	}
	for _, pointer := range v.rows {
		if row := pointer.Value(); row != nil {
			row.itemID = ""
			row.username.SetText("")
			row.display.Clear()
			row.display.copy.Disable()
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
	if v.closed {
		return
	}
	v.now = now
	v.toolbarCountdown.updateAt(now)
	live := v.rows[:0]
	for _, pointer := range v.rows {
		if row := pointer.Value(); row != nil {
			live = append(live, pointer)
			if v.rowInViewport(row) {
				if row.credential.Visible() {
					row.display.updateAt(now)
				} else {
					row.countdown.updateAt(now)
				}
			}
		}
	}
	v.rows = live
}

func (v *codesView) rowInViewport(row *codeRow) bool {
	if row.index < 0 || row.index >= len(v.visible) || row.Size().Height == 0 {
		return false
	}
	// List uses a fixed row height plus theme padding even with separators hidden.
	top := float32(row.index) * (row.Size().Height + v.list.Theme().Size(theme.SizeNamePadding))
	offset := v.list.GetScrollOffset()
	return top+row.Size().Height >= offset && top <= offset+v.list.Size().Height
}

func codeCountLabel(count int) string {
	if count == 1 {
		return "1 code"
	}
	return fmt.Sprintf("%d codes", count)
}
