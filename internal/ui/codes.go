// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// codesEntry combines an item summary with its TOTP credential.
type codesEntry struct {
	Title, Username string
	ItemID          string
	Icon            fyne.Resource
	Credential      cxf.TOTP
}

type codeEntryOpener interface {
	openCodeEntry(itemID string)
}

type loginCodesStore interface {
	LoadLoginCodes(context.Context, *model.Vault) (storage.LoginCodes, error)
	SaveLoginTOTPStatuses(*model.Vault, storage.LoginCodes) error
}

const codesActivityDelay = 200 * time.Millisecond

// setCodesVisible opens the active vault's codes or clears the previous view.
func (a *app) setCodesVisible(visible bool) fyne.CanvasObject {
	a.closeCodesView()
	if !visible {
		return nil
	}
	return a.openCodes(a.storage)
}

func (a *app) openCodes(store loginCodesStore) fyne.CanvasObject {
	vault := a.vault
	if vault == nil || len(vault.Accounts) != 1 || len(vault.Accounts[0].Items) == 0 {
		return newCodesView(context.Background(), nil, nil).View
	}
	// Storage replaces summaries on commit. Capture the current account and item
	// slices before allowing navigation and other vault operations to resume.
	snapshot := *vault
	snapshot.Accounts = slices.Clone(vault.Accounts)
	snapshot.Accounts[0].Items = slices.Clone(vault.Accounts[0].Items)

	ctx, cancel := context.WithCancel(context.Background())
	activity := widget.NewActivity()
	loading := container.NewVBox(activity, newText("Loading verification codes…", bodyStyle))
	loading.Hide()
	page := container.NewStack(container.NewBorder(
		newText("Verification codes", headingStyle), nil, nil, nil, container.NewCenter(loading),
	))
	delay := time.AfterFunc(codesActivityDelay, func() {
		fyne.Do(func() {
			if ctx.Err() == nil && a.codesView == nil {
				loading.Show()
				activity.Start()
			}
		})
	})
	a.codesCancel = func() {
		cancel()
		delay.Stop()
		activity.Stop()
	}
	go func() {
		result, err := store.LoadLoginCodes(ctx, &snapshot)
		delay.Stop()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("could not load all login codes", "component", "ui", "error", err)
		}
		entries := makeCodesEntries(result.Codes)
		fyne.Do(func() {
			if ctx.Err() != nil || a.vault != vault {
				return
			}
			activity.Stop()
			a.codesCancel = cancel
			a.codesView = newCodesView(ctx, entries, a)
			page.Objects = []fyne.CanvasObject{a.codesView.View}
			page.Refresh()
			// Publish legacy flags on the same thread that owns the live vault.
			if err := store.SaveLoginTOTPStatuses(vault, result); err != nil {
				slog.Warn("could not save login TOTP statuses", "component", "ui", "error", err)
			}
		})
	}()
	return page
}

func makeCodesEntries(logins []storage.LoginCode) []codesEntry {
	entries := make([]codesEntry, 0, len(logins))
	for _, login := range logins {
		username := login.Credential.Username
		if username == "" && login.Summary.Subtitle != nil {
			username = *login.Summary.Subtitle
		}
		entries = append(entries, codesEntry{
			Title:      login.Summary.Title,
			Username:   username,
			ItemID:     login.Summary.ID,
			Icon:       summaryIcon(&login.Summary),
			Credential: login.Credential,
		})
	}
	return entries
}

// codesView displays the TOTP credentials belonging to the active vault.
type codesView struct {
	entries  []codesEntry
	displays []*TOTPDisplay
	View     fyne.CanvasObject
	opener   codeEntryOpener
}

// newCodesView creates a scrollable, compact list of verification codes.
func newCodesView(ctx context.Context, entries []codesEntry, opener codeEntryOpener) *codesView {
	view := &codesView{entries: entries, opener: opener}
	objects := []fyne.CanvasObject{}
	for index := range view.entries {
		entry := &view.entries[index]
		display, ok := newTOTPDisplay(entry.Credential)
		if !ok {
			continue
		}
		if len(view.displays) > 0 {
			objects = append(objects, widget.NewSeparator())
		}
		view.displays = append(view.displays, display)
		icon := entry.Icon
		if icon == nil {
			icon = icons.Login
		}
		header := NewActionRow(entry.Title, entry.Username, icon, func() {
			if view.opener != nil {
				view.opener.openCodeEntry(entry.ItemID)
			}
		})
		header.SetLeadingObject(newLoginListIconFrame(entry.Title, icon))
		header.SetFlat(true)
		row := container.NewVBox(header, display.View())
		objects = append(objects, row)
	}
	var content fyne.CanvasObject
	if len(view.displays) == 0 {
		emptyTitle := newText("No verification codes", headingStyle)
		emptyTitle.Alignment = fyne.TextAlignCenter
		emptyDescription := newText("Verification codes from your login items will appear here.", captionStyle)
		emptyDescription.Alignment = fyne.TextAlignCenter
		empty := container.NewVBox(emptyTitle, emptyDescription)
		content = container.NewCenter(empty)
	} else {
		content = container.NewVScroll(container.NewVBox(objects...))
	}
	count := newText(codeCountLabel(len(view.displays)), bodyStyle)
	count.Wrapping = fyne.TextWrapOff
	heading := container.NewBorder(nil, nil, newText("Verification codes", headingStyle), count, nil)
	view.View = container.NewBorder(heading, nil, nil, nil, content)
	if len(view.displays) > 0 {
		go view.run(ctx)
	}
	return view
}

// Clear removes transient code values and TOTP secrets held by the view.
func (v *codesView) Clear() {
	for index := range v.entries {
		v.entries[index].Credential.Secret = ""
	}
	for _, display := range v.displays {
		display.Clear()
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
			fyne.Do(func() {
				if ctx.Err() == nil {
					for _, display := range v.displays {
						display.Update()
					}
				}
			})
		}
	}
}

func codeCountLabel(count int) string {
	if count == 1 {
		return "1 code"
	}
	return fmt.Sprintf("%d codes", count)
}
