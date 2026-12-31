// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"go.lucor.dev/paw/internal/model"
)

// makeShowItemView displays an item's full credentials and metadata.
func (a *app) makeShowItemView(item *model.Item) fyne.CanvasObject {
	return a.makeShowItemViewWithBack(item, nil)
}

// makeShowItemViewWithBack displays an item's detail with an optional return destination.
func (a *app) makeShowItemViewWithBack(item *model.Item, back func()) fyne.CanvasObject {
	a.closeItemDetail()
	ctx, cancel := context.WithCancel(context.Background())
	a.detailCancel = cancel
	if back == nil {
		back = a.showCurrentVaultView
		if a.audit != nil {
			back = func() { a.closeItemDetail(); a.audit.DetailBack() }
		}
	}
	attachments, err := a.attachmentDetailActions(item, back)
	if err != nil {
		a.closeItemDetail()
		dialog.ShowError(err, a.win)
		return a.main
	}
	view, clear, err := newEntryDetailWithClear(ctx, item, a.win, EntryDetailOptions{
		Back: back,
		Edit: func() {
			a.showEditItemView(item, false)
		},
		Delete: func() {
			a.deleteItem(item)
		},
		OpenHistory: func() {
			a.showItemHistory(item.ID, back)
		},
		OpenTag:     a.filterDetailByTag,
		Attachments: attachments,
	})
	if err == nil {
		a.detailClear = clear
		a.currentDetail = view
		return view
	}
	a.closeItemDetail()
	dialog.ShowError(err, a.win)
	return a.main
}

func (a *app) showItemViewWithBack(item *model.Item, back func()) {
	a.win.SetContent(a.makeShowItemViewWithBack(item, back))
}

func (a *app) filterDetailByTag(tag string) {
	if a.filterListByTag != nil {
		a.filterListByTag(tag)
		a.showCurrentVaultView()
	}
}

// showCodesItem opens a login detail and returns to the existing Codes list.
func (a *app) showCodesItem(item *model.Item) {
	back := func() {
		a.closeItemDetail()
		a.win.SetContent(a.main)
	}
	a.win.SetContent(a.makeShowItemViewWithBack(item, back))
}

// openCodeEntry loads a login from the active vault and opens its detail view.
func (a *app) openCodeEntry(itemID string) {
	if a.vault == nil {
		return
	}
	item, err := a.storage.LoadItem(a.vault, itemID)
	if err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	a.showCodesItem(item)
}
