// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	pawsync "go.lucor.dev/paw/internal/sync"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

type syncFailedView struct {
	view fyne.CanvasObject
	done *widget.Button
}

func newSyncFailedView(deviceName string, plan *pawsync.Plan, result pawsync.ExecutionResult, done func()) *syncFailedView {
	recovery := "Run Sync again to verify the state of your vaults."
	if result.Failed != nil && (result.Failed.Decision == pawsync.CopyLocalToRemote || result.Failed.Decision == pawsync.DeleteRemote) {
		recovery = "The current operation may have completed on the other device. " + recovery
	}
	return newFailedView(failedViewOptions{
		PageTitle:       "Sync",
		Title:           "Sync failed",
		Summary:         "The vaults may contain partial changes.",
		RecoveryMessage: recovery,
		DeviceName:      deviceName,
		Plan:            plan,
		Result:          result,
		ShowOperations:  true,
		Done:            done,
	})
}

type cloneFailedOptions struct {
	DeviceName     string
	Plan           *pawsync.Plan
	Result         pawsync.ExecutionResult
	CleanupFailed  bool
	PairingRemoved bool
	Done           func()
}

func newCloneFailedView(options cloneFailedOptions) *syncFailedView {
	summary := "The clone from " + options.DeviceName + " did not complete."
	var recovery []string
	if options.CleanupFailed {
		recovery = append(recovery, "Paw could not remove the incomplete vault.")
	} else {
		recovery = append(recovery, "The incomplete vault was removed.")
	}
	if options.PairingRemoved {
		recovery = append(recovery, "The temporary pairing was removed.")
	} else {
		recovery = append(recovery, "The Source may still have the temporary pairing.")
	}
	return newFailedView(failedViewOptions{
		PageTitle:       "Clone",
		Title:           "Clone failed",
		Summary:         summary,
		RecoveryMessage: strings.Join(recovery, " "),
		DeviceName:      options.DeviceName,
		Plan:            options.Plan,
		Result:          options.Result,
		Done:            options.Done,
	})
}

func newCloneSourceFailedView(deviceName string, done func()) *syncFailedView {
	plan := &pawsync.Plan{}
	return newFailedView(failedViewOptions{
		PageTitle:       "Clone",
		Title:           "Clone failed",
		Summary:         "The clone to " + deviceName + " did not complete.",
		RecoveryMessage: "The temporary pairing was removed.",
		DeviceName:      deviceName,
		Plan:            plan,
		Done:            done,
	})
}

func newCloneSourceUnknownView(deviceName string, done func()) *syncFailedView {
	return newFailedView(failedViewOptions{
		PageTitle:       "Clone",
		Title:           "Connection lost",
		Summary:         "The clone outcome is unknown.",
		RecoveryMessage: "Check the other device. The pairing may still be present.",
		DeviceName:      deviceName,
		Plan:            &pawsync.Plan{},
		Done:            done,
	})
}

func newSyncConnectionLostView(deviceName string, done func()) *syncFailedView {
	return newFailedView(failedViewOptions{
		PageTitle:       "Sync",
		Title:           "Connection lost",
		Summary:         "The sync outcome is unknown.",
		RecoveryMessage: "Run Sync again to verify the state of your vaults.",
		DeviceName:      deviceName,
		Plan:            &pawsync.Plan{},
		Done:            done,
	})
}

func newSyncCancelledView(deviceName string, done func()) *syncFailedView {
	return newFailedView(failedViewOptions{
		PageTitle:       "Sync",
		Title:           "Sync cancelled",
		Summary:         "The other device cancelled Sync.",
		RecoveryMessage: "Run Sync again to verify the state of your vaults.",
		DeviceName:      deviceName,
		Plan:            &pawsync.Plan{},
		Done:            done,
	})
}

type failedViewOptions struct {
	PageTitle       string
	Title           string
	Summary         string
	RecoveryMessage string
	DeviceName      string
	Plan            *pawsync.Plan
	Result          pawsync.ExecutionResult
	ShowOperations  bool
	Done            func()
}

func newFailedView(options failedViewOptions) *syncFailedView {
	summary := options.Summary
	back := widget.NewButtonWithIcon("", icons.Back, options.Done)
	back.Importance = widget.LowImportance
	header := newPageHeader(back, newText(options.PageTitle, titleStyle), nil)
	errorIcon := container.NewGridWrap(
		fyne.NewSquareSize(pawSize(pawSizeNameDetailIconArea)),
		container.NewCenter(widget.NewIcon(icons.CircleX)),
	)
	if options.ShowOperations {
		total := syncOperationCount(options.Plan.Summary())
		completed := 0
		for _, entry := range options.Result.Completed {
			if entry.Decision != pawsync.Skip {
				completed++
			}
		}
		summary = fmt.Sprintf("%d of %d operations completed.", completed, total)
	}
	content := []fyne.CanvasObject{
		container.NewCenter(errorIcon),
		container.NewCenter(newText(options.Title, headingStyle)),
		container.NewCenter(wrappedCenteredText(summary, sectionTitleStyle)),
	}
	completedIDs := make(map[string]bool, len(options.Result.Completed))
	for _, entry := range options.Result.Completed {
		completedIDs[entry.ItemID] = true
	}
	unattemptedIDs := make(map[string]bool, len(options.Result.Unattempted))
	for _, entry := range options.Result.Unattempted {
		unattemptedIDs[entry.ItemID] = true
	}
	rows := make([]fyne.CanvasObject, 0, len(options.Plan.Entries))
	for _, entry := range options.Plan.Entries {
		if !options.ShowOperations {
			break
		}
		if entry.Decision == pawsync.Skip {
			continue
		}
		icon := icons.Timer
		if completedIDs[entry.ItemID] {
			icon = icons.Check
		} else if !unattemptedIDs[entry.ItemID] {
			icon = icons.Bug
		}
		direction, _ := syncConfirmAction(entry.Decision, options.DeviceName)
		label := "Copied to " + options.DeviceName
		switch entry.Decision {
		case pawsync.CopyRemoteToLocal:
			label = "Copied to this device"
		case pawsync.DeleteLocal:
			label = "Deleted from this device"
		case pawsync.DeleteRemote:
			label = "Deleted from " + options.DeviceName
		}
		rows = append(rows, container.NewBorder(
			nil,
			widget.NewSeparator(),
			widget.NewIcon(direction),
			widget.NewIcon(icon),
			newText(label, bodyStyle),
		))
	}
	if len(rows) > 0 {
		content = append(content, widget.NewSeparator())
		content = append(content, rows...)
	}
	content = append(content, wrappedCenteredText(options.RecoveryMessage, bodyStyle))
	view := &syncFailedView{}
	view.done = widget.NewButton("Done", options.Done)
	view.done.Importance = widget.HighImportance
	footer := container.NewBorder(widget.NewSeparator(), nil, nil, view.done, nil)
	view.view = newSecondaryPage(header, footer, container.NewVScroll(container.NewVBox(content...)))
	return view
}

func wrappedCenteredText(value string, style textStyle) *widget.Label {
	label := newText(value, style)
	label.Alignment = fyne.TextAlignCenter
	label.Wrapping = fyne.TextWrapWord
	label.Truncation = fyne.TextTruncateOff
	return label
}
