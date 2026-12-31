// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// EntryRow contains the public summary displayed in the vault list.
type EntryRow struct {
	Title    string
	Subtitle string
	Category string
	Tags     []string
	Icon     fyne.Resource
	Open     func()
}

// EntryCategory describes a Paw-supported presentation category.
type EntryCategory struct {
	ID, Label string
	Icon      fyne.Resource
}

// EntryKind identifies one of the supported entry creation flows.
type EntryKind string

const (
	EntryNote       EntryKind = "note"
	EntryPassword   EntryKind = "password"
	EntryLogin      EntryKind = "login"
	EntrySSH        EntryKind = "ssh"
	EntryAPIKey     EntryKind = "api_key"
	EntryCreditCard EntryKind = "credit_card"
	EntryWiFi       EntryKind = "wifi"
)

// EntryListOptions connects the list to vault navigation and saved filters.
type EntryListOptions struct {
	VaultName        string
	VaultAppearance  model.VaultAppearance
	Vaults           []VaultChoice
	VaultActions     []*fyne.MenuItem
	Entries          []EntryRow
	Categories       []EntryCategory
	Search, Category string
	Tags             []string
	Tag              string
	AddVault         func()
	AddEntry         func(EntryKind)
	Codes            fyne.CanvasObject
	SetCodesVisible  func(bool) fyne.CanvasObject
	Settings         fyne.CanvasObject
	OnFilterChanged  func(search, category, tag string)
	SectionState     *int
	SetTagFilter     *func(string)
}

// NewEntryList builds the unlocked vault interface with bottom navigation and a native list.
func NewEntryList(options EntryListOptions) fyne.CanvasObject {
	entries := append([]EntryRow(nil), options.Entries...)
	sort.SliceStable(entries, func(i, j int) bool { return strings.ToLower(entries[i].Title) < strings.ToLower(entries[j].Title) })
	tags := slices.Clone(options.Tags)
	sort.Strings(tags)
	var visible []EntryRow
	search, category, tag := options.Search, options.Category, options.Tag
	if category == "" {
		category = "all"
	}
	var list *widget.List
	list = widget.NewList(func() int { return len(visible) }, func() fyne.CanvasObject {
		return newNavigationRowWithSubtitle("Entry", " ", navigationRowIcon(icons.Paw), nil)
	}, func(id widget.ListItemID, object fyne.CanvasObject) {
		entry := visible[id]
		row := object.(*navigationRow)
		row.setSubtitle(entry.Subtitle)
		row.update(entry.Title, entryRowIcon(entry), func() { list.Select(id) })
	})
	list.HideSeparators = false
	list.OnSelected = func(id widget.ListItemID) { entry := visible[id]; list.UnselectAll(); entry.Open() }
	emptyTitle := newText("No items yet", headingStyle)
	emptyTitle.Alignment = fyne.TextAlignCenter
	emptyDescription := newText("Use + to add your first item.", captionStyle)
	emptyDescription.Alignment = fyne.TextAlignCenter
	empty := container.NewCenter(container.NewVBox(emptyTitle, emptyDescription))
	if len(options.Categories) == 0 {
		options.Categories = []EntryCategory{{ID: "all", Label: "All items", Icon: icons.List}}
	}
	categoryFor := func(id string) EntryCategory {
		for _, value := range options.Categories {
			if value.ID == id {
				return value
			}
		}
		return options.Categories[0]
	}
	selectedCategory := categoryFor(category)
	var changed func()
	count := newText("0 items", bodyStyle)
	count.Wrapping = fyne.TextWrapOff
	categoryIcon := widget.NewIcon(selectedCategory.Icon)
	categoryLabel := newText(selectedCategory.Label, bodyStyle)
	categoryLabel.Wrapping = fyne.TextWrapOff
	categoryButton := widget.NewButton("", nil)
	categoryButton.OnTapped = func() {
		showEntryFilterPopup(categoryButton, options.Categories, category, func(value string) {
			category = value
			changed()
		})
	}
	categoryDisplay := container.NewStack(categoryButton, container.NewPadded(container.NewBorder(nil, nil, categoryIcon, widget.NewIcon(icons.Down), categoryLabel)))
	tagLabel := newText("Tags", bodyStyle)
	tagLabel.Wrapping = fyne.TextWrapOff
	tagIcon := widget.NewIcon(icons.Tag)
	tagButton := widget.NewButton("", nil)
	tagButton.OnTapped = func() {
		choices := make([]EntryCategory, 0, len(tags)+1)
		choices = append(choices, EntryCategory{ID: "", Label: "All tags", Icon: icons.Tag})
		for _, value := range tags {
			choices = append(choices, EntryCategory{ID: value, Label: value, Icon: icons.Tag})
		}
		showEntryFilterPopup(tagButton, choices, tag, func(value string) {
			tag = value
			changed()
		})
	}
	tagDisplay := container.NewStack(tagButton, container.NewPadded(container.NewBorder(nil, nil, tagIcon, widget.NewIcon(icons.Down), tagLabel)))
	refresh := func() {
		visible = nil
		query := strings.ToLower(strings.TrimSpace(search))
		for _, entry := range entries {
			if (category == "all" || entry.Category == category) && (tag == "" || slices.Contains(entry.Tags, tag)) && matchesEntrySearch(query, entry.Title, entry.Subtitle, entry.Tags) {
				visible = append(visible, entry)
			}
		}
		list.UnselectAll()
		list.Refresh()
		count.SetText(itemCountLabel(len(visible)))
		selected := categoryFor(category)
		categoryIcon.SetResource(selected.Icon)
		categoryLabel.SetText(selected.Label)
		if tag == "" {
			tagLabel.SetText("Tags")
		} else {
			tagLabel.SetText(tag)
		}
		if len(visible) == 0 {
			switch {
			case len(entries) == 0:
				emptyTitle.SetText("No items yet")
				emptyDescription.SetText("Use + to add your first item.")
			case strings.TrimSpace(search) != "":
				emptyTitle.SetText("No results found")
				emptyDescription.SetText("Try a different search.")
			case category != "all":
				emptyTitle.SetText("No items in this category")
				emptyDescription.SetText("Try another category.")
			default:
				emptyTitle.SetText("No results found")
				emptyDescription.SetText("Try a different search.")
			}
			emptyTitle.Show()
			emptyDescription.Show()
			empty.Show()
		} else {
			emptyTitle.Hide()
			emptyDescription.Hide()
			empty.Hide()
		}
	}
	changed = func() {
		refresh()
		if options.OnFilterChanged != nil {
			options.OnFilterChanged(search, category, tag)
		}
	}
	if tag != "" && !slices.Contains(tags, tag) {
		tag = ""
	}
	input := newSearchEntry("Search entries…", search, func(value string) {
		search = value
		changed()
	})
	var vaultButton *iconButton
	vaultButton = newIconButton("Select vault", nil, func() {
		var menu *widget.PopUp
		rows := make([]fyne.CanvasObject, 0, len(options.Vaults)+2)
		for _, vault := range options.Vaults {
			status, resource := "Locked", icons.Lock
			if vault.Unlocked {
				status, resource = "Unlocked", icons.LockOpen
			}
			appearance := container.NewHBox(newVaultIcon(vault.Appearance, vaultIconMedium), widget.NewIcon(resource))
			rows = append(rows, newSelectionMenuRowWithObject(vault.Name+" — "+status, appearance, vault.Active, func() {
				menu.Hide()
				vault.Open()
			}))
		}
		rows = append(rows, widget.NewSeparator(), newSelectionMenuRow("Add vault", icons.Plus, false, func() {
			menu.Hide()
			options.AddVault()
		}))
		menu = widget.NewPopUp(container.NewVBox(rows...), fyne.CurrentApp().Driver().CanvasForObject(vaultButton))
		menu.ShowAtRelativePosition(fyne.NewPos(0, vaultButton.Size().Height), vaultButton)
	})
	vaultLabel := newText(options.VaultName, bodyStyle)
	vaultLabel.Wrapping = fyne.TextWrapOff
	vaultLabel.Truncation = fyne.TextTruncateEllipsis
	vaultControl := container.NewStack(vaultButton, container.NewPadded(container.NewBorder(nil, nil, newVaultIcon(options.VaultAppearance, vaultIconSmall), widget.NewIcon(icons.Down), vaultLabel)))
	add := newIconButton("Add entry", icons.Plus, nil)
	add.Importance = widget.LowImportance
	add.OnTapped = func() {
		items := make([]*fyne.MenuItem, 0, 7)
		for _, entry := range []struct {
			kind EntryKind
			name string
			icon fyne.Resource
		}{
			{EntryNote, "Note", icons.Note}, {EntryPassword, "Password", icons.Password},
			{EntryLogin, "Login", icons.Login}, {EntrySSH, "SSH key", icons.SSH},
			{EntryAPIKey, "API key", icons.APIKey},
			{EntryCreditCard, "Credit card", icons.CreditCard},
			{EntryWiFi, "Wi-Fi", icons.WiFi},
		} {
			kind := entry.kind
			item := fyne.NewMenuItem(entry.name, func() { options.AddEntry(kind) })
			item.Icon = entry.icon
			items = append(items, item)
		}
		widget.ShowPopUpMenuAtRelativePosition(fyne.NewMenu("", items...), fyne.CurrentApp().Driver().CanvasForObject(add), fyne.NewPos(0, add.Size().Height), add)
	}
	more := newIconButton("Vault actions", icons.More, nil)
	more.Importance = widget.LowImportance
	more.OnTapped = func() {
		widget.ShowPopUpMenuAtRelativePosition(fyne.NewMenu("", options.VaultActions...), fyne.CurrentApp().Driver().CanvasForObject(more), fyne.NewPos(0, more.Size().Height), more)
	}
	controls := container.NewHBox(add, more)
	if options.AddEntry == nil {
		add.Hide()
	}
	if len(options.VaultActions) == 0 {
		more.Hide()
	}
	vaultHeader := container.NewBorder(nil, nil, nil, controls, vaultControl)
	filterControls := []fyne.CanvasObject{categoryDisplay}
	if len(tags) > 0 {
		filterControls = append(filterControls, tagDisplay)
	}
	listHeaderObjects := []fyne.CanvasObject{input, container.NewBorder(nil, nil, container.NewHBox(filterControls...), count)}
	listHeader := container.NewVBox(listHeaderObjects...)
	page := container.NewBorder(listHeader, nil, nil, nil, container.NewStack(list, container.NewCenter(empty)))
	navigation := NewNavigation(NavigationItem{icons.Vault, icons.VaultActive}, NavigationItem{icons.Codes, icons.CodesActive}, NavigationItem{icons.Settings, icons.SettingsActive})
	pages := []fyne.CanvasObject{page, options.Codes, options.Settings}
	content := container.NewStack(page)
	navigation.OnSelected = func(index int) {
		if options.SetCodesVisible != nil {
			pages[1] = options.SetCodesVisible(index == 1)
		}
		if options.SectionState != nil {
			*options.SectionState = index
		}
		content.Objects = []fyne.CanvasObject{pages[index]}
		if index == 2 {
			vaultHeader.Hide()
		} else {
			vaultHeader.Show()
		}
		if index == 0 && options.AddEntry != nil {
			add.Show()
		} else {
			add.Hide()
		}
		content.Refresh()
	}
	if options.SetTagFilter != nil {
		*options.SetTagFilter = func(value string) {
			category, tag = "all", value
			input.SetText("")
			changed()
			navigation.Select(0)
		}
	}
	selectedSection := 0
	if options.SectionState != nil {
		selectedSection = *options.SectionState
	}
	if selectedSection > 0 && selectedSection < len(pages) {
		navigation.Select(selectedSection)
	}
	refresh()
	main := newSecondaryPage(vaultHeader, nil, content)
	return container.NewBorder(nil, container.NewVBox(widget.NewSeparator(), navigation), nil, nil, main)
}

func newSearchEntry(placeholder, value string, onChanged func(string)) *widget.Entry {
	input := widget.NewEntry()
	clearSearch := widget.NewButtonWithIcon("", theme.ContentClearIcon(), func() { input.SetText("") })
	clearSearch.Importance = widget.LowImportance
	input.ActionItem = clearSearch
	if value == "" {
		clearSearch.Hide()
	}
	input.SetPlaceHolder(placeholder)
	input.SetText(value)
	input.SetIcon(theme.SearchIcon())
	input.OnChanged = func(value string) {
		if value == "" {
			clearSearch.Hide()
		} else {
			clearSearch.Show()
		}
		input.Refresh()
		onChanged(value)
	}
	return input
}

func matchesEntrySearch(query, title, subtitle string, tags []string) bool {
	if query == "" || strings.Contains(strings.ToLower(title+" "+subtitle), query) {
		return true
	}
	for _, tag := range tags {
		if strings.Contains(strings.ToLower(tag), query) {
			return true
		}
	}
	return false
}

// entryRowIcon returns a Login-aware icon for list entries and a category icon otherwise.
func entryRowIcon(entry EntryRow) fyne.CanvasObject {
	if entry.Category == string(EntryLogin) {
		return newLoginNavigationIcon(entry.Title, entry.Icon)
	}
	return navigationRowIcon(entry.Icon)
}

func itemCountLabel(count int) string {
	if count == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", count)
}

func newSelectionMenuRow(text string, icon fyne.Resource, selected bool, tapped func()) fyne.CanvasObject {
	return newSelectionMenuRowWithObject(text, widget.NewIcon(icon), selected, tapped)
}

// showEntryFilterPopup displays category or tag options using the same selection rows.
func showEntryFilterPopup(anchor fyne.CanvasObject, options []EntryCategory, selected string, onSelected func(string)) {
	var menu *widget.PopUp
	rows := make([]fyne.CanvasObject, 0, len(options))
	for _, option := range options {
		value := option.ID
		rows = append(rows, newSelectionMenuRow(option.Label, option.Icon, value == selected, func() {
			menu.Hide()
			onSelected(value)
		}))
	}
	menu = widget.NewPopUp(container.NewVBox(rows...), fyne.CurrentApp().Driver().CanvasForObject(anchor))
	menu.ShowAtRelativePosition(fyne.NewPos(0, anchor.Size().Height), anchor)
}

func newSelectionMenuRowWithObject(text string, icon fyne.CanvasObject, selected bool, tapped func()) fyne.CanvasObject {
	button := widget.NewButton("", tapped)
	button.Importance = widget.LowImportance
	label := newText(text, bodyStyle)
	label.Wrapping = fyne.TextWrapOff
	check := widget.NewIcon(theme.ConfirmIcon())
	if !selected {
		check.Hide()
	}
	iconSize := fyne.NewSquareSize(theme.Size(theme.SizeNameInlineIcon))
	content := container.NewBorder(nil, nil, icon, container.NewCenter(container.NewGridWrap(iconSize, check)), label)
	return container.NewStack(button, container.NewPadded(content))
}
