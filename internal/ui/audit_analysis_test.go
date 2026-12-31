// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"crypto/sha1"
	json "encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
	"go.lucor.dev/zxcvbn"
)

type auditTestStore struct {
	items map[string]*model.Item
	fail  bool
}

func (s *auditTestStore) LoadItem(_ *model.Vault, id string) (*model.Item, error) {
	if s.fail {
		return nil, errors.New("missing item")
	}
	return s.items[id], nil
}

type auditTestChecker struct {
	exposed [sha1.Size]byte
	err     error
	started chan struct{}
}

func (c *auditTestChecker) SearchHash(ctx context.Context, hash [sha1.Size]byte) (bool, int, error) {
	if c.started != nil {
		c.started <- struct{}{}
		<-ctx.Done()
		return false, 0, ctx.Err()
	}
	return hash == c.exposed, 1, c.err
}

func auditServiceFixture(t *testing.T, passwords ...string) (*PasswordAuditor, *auditTestStore, *auditTestChecker) {
	t.Helper()
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	store := &auditTestStore{items: map[string]*model.Item{}}
	for _, password := range passwords {
		item, err := model.NewPassword("Item", password, model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		summary, err := item.Summary()
		require.NoError(t, err)
		vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
		store.items[item.ID] = item
	}
	checker := &auditTestChecker{}
	return NewPasswordAuditor(vault, store, checker, false), store, checker
}

func TestPasswordAuditorDistinctItems(t *testing.T) {
	strong := "9g&TQ2#zK7!mR8$wV5@xL3"
	auditor, _, checker := auditServiceFixture(t, "password", "password", strong, "")
	checker.exposed = sha1.Sum([]byte(strong))
	progress := make(chan AuditProgress, 4)
	result := auditor.Run(context.Background(), progress)
	require.Equal(t, 3, result.Passwords)
	require.Equal(t, 3, result.ExposedChecked)
	require.True(t, result.LocalComplete)
	require.Len(t, result.Findings, 3, "an item with several problems is counted once")
	require.Equal(t, 0, result.Findings[0].Score)
	require.Equal(t, 2, result.Findings[0].ReuseCount)
	require.NotZero(t, result.Findings[0].ReuseGroup)
	require.Equal(t, result.Findings[0].ReuseGroup, result.Findings[1].ReuseGroup)
	require.Zero(t, result.Findings[2].ReuseGroup)
	require.True(t, result.Findings[2].Exposed)
	require.Equal(t, 1, result.Findings[2].ExposedCount)
	var updates []AuditProgress
	for update := range progress {
		updates = append(updates, update)
	}
	require.Equal(t, []AuditProgress{
		{Total: 3, Phase: AuditPhaseBreaches},
		{Done: 1, Total: 3, Phase: AuditPhaseBreaches},
		{Done: 2, Total: 3, Phase: AuditPhaseBreaches},
		{Done: 3, Total: 3, Phase: AuditPhaseBreaches},
	}, updates)
	encoded, err := json.Marshal(result, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "password")
	require.NotContains(t, string(encoded), strong)
}

func TestPasswordAuditorRecordsLoginItemType(t *testing.T) {
	auditor, store, _ := auditServiceFixture(t, "password")
	login, err := model.NewLogin("GitHub", "dev@example.com", "login-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	login.Metadata.Favicon = &model.Favicon{Host: "github.com"}
	summary, err := login.Summary()
	require.NoError(t, err)
	auditor.vault.Accounts[0].Items = append(auditor.vault.Accounts[0].Items, *summary)
	store.items[login.ID] = login

	result := auditor.Run(context.Background(), nil)

	var finding AuditFinding
	for _, candidate := range result.Findings {
		if candidate.ID == login.ID {
			finding = candidate
			break
		}
	}
	require.Equal(t, model.LoginItemType, finding.Type)
	require.Equal(t, icons.Login, finding.Icon, "an empty stored favicon uses the generic Login icon")
}

func TestPasswordAuditorSkipsStrengthWhenEstimatorDisabled(t *testing.T) {
	weakPassword := "123456"
	score, err := zxcvbn.Estimate(weakPassword)
	require.NoError(t, err)
	require.LessOrEqual(t, score, 1)
	auditor, store, _ := auditServiceFixture(t, "password", "password", weakPassword)
	auditor.estimatorDisabled = true

	result := auditor.Run(context.Background(), nil)

	require.Len(t, result.Findings, 2)
	itemIDsForPassword := func(password string) []string {
		var ids []string
		for id, item := range store.items {
			for _, raw := range item.Credentials {
				var credential cxf.BasicAuth
				if json.Unmarshal(raw, &credential) == nil && credential.Password != nil && credential.Password.Value == password {
					ids = append(ids, id)
					break
				}
			}
		}
		return ids
	}
	require.Len(t, itemIDsForPassword(weakPassword), 1)
	reuseIDs := itemIDsForPassword("password")
	require.Len(t, reuseIDs, 2)
	var findingIDs []string
	for _, finding := range result.Findings {
		findingIDs = append(findingIDs, finding.ID)
		require.Equal(t, -1, finding.Score)
		require.Equal(t, 2, finding.ReuseCount)
	}
	require.ElementsMatch(t, reuseIDs, findingIDs)
	require.NotContains(t, findingIDs, itemIDsForPassword(weakPassword)[0])
}

func TestPasswordAuditorChecksPasswordsBeyondEstimatorLimit(t *testing.T) {
	password := strings.Repeat("x", 257)
	_, err := zxcvbn.Estimate(password)
	require.Error(t, err)
	auditor, _, checker := auditServiceFixture(t, password, password)
	checker.exposed = sha1.Sum([]byte(password))

	result := auditor.Run(context.Background(), nil)

	require.Equal(t, 2, result.Passwords)
	require.Equal(t, 2, result.ExposedChecked)
	require.True(t, result.LocalComplete)
	require.Len(t, result.Findings, 2)
	for _, finding := range result.Findings {
		require.Equal(t, -1, finding.Score)
		require.Equal(t, 2, finding.ReuseCount)
		require.NotZero(t, finding.ReuseGroup)
		require.True(t, finding.Exposed)
		require.Equal(t, 1, finding.ExposedCount)
	}
}

func TestPasswordAuditorHashesAndGroupsExactUnicodeBytes(t *testing.T) {
	nfc := "caf\u00e9 \U0001f600"
	nfd := "cafe\u0301 \U0001f600"
	auditor, _, checker := auditServiceFixture(t, nfc, nfc, nfd, nfd)
	checker.exposed = sha1.Sum([]byte(nfc))
	result := auditor.Run(context.Background(), nil)
	require.Equal(t, 4, result.Passwords)
	require.Len(t, result.Findings, 4)
	var exposedCount, unexposedCount int
	var exposedGroups, unexposedGroups []int
	for _, finding := range result.Findings {
		if finding.Exposed {
			exposedCount++
			exposedGroups = append(exposedGroups, finding.ReuseGroup)
			continue
		}
		unexposedCount++
		unexposedGroups = append(unexposedGroups, finding.ReuseGroup)
	}
	require.Equal(t, 2, exposedCount)
	require.Equal(t, 2, unexposedCount)
	require.Equal(t, exposedGroups[0], exposedGroups[1])
	require.Equal(t, unexposedGroups[0], unexposedGroups[1])
	require.NotEqual(t, exposedGroups[0], unexposedGroups[0])
}

func TestPasswordAuditorOfflineAndCancellation(t *testing.T) {
	auditor, _, checker := auditServiceFixture(t, "password", "password")
	checker.err = errors.New("offline")
	result := auditor.Run(context.Background(), nil)
	require.True(t, result.ExposedFailed)
	require.True(t, result.LocalComplete)
	require.Zero(t, result.ExposedChecked)
	require.Len(t, result.Findings, 2)
	require.Equal(t, 2, result.Findings[0].ReuseCount)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	progress := make(chan AuditProgress)
	result = auditor.Run(ctx, progress)
	require.True(t, result.Cancelled)
	require.False(t, result.LocalComplete)
	require.Empty(t, result.Findings)
	_, open := <-progress
	require.False(t, open)
}

func TestPasswordAuditorKeepsEveryReuseGroupMember(t *testing.T) {
	strong := "9g&TQ2#zK7!mR8$wV5@xL3"
	auditor, _, _ := auditServiceFixture(t, "password", strong, "password", strong)
	result := auditor.Run(context.Background(), nil)
	require.Len(t, result.Findings, 4)
	first, second := result.Findings[0].ReuseGroup, result.Findings[1].ReuseGroup
	require.NotZero(t, first)
	require.NotZero(t, second)
	require.NotEqual(t, first, second)
	require.Equal(t, first, result.Findings[2].ReuseGroup)
	require.Equal(t, second, result.Findings[3].ReuseGroup)
	for _, finding := range result.Findings {
		require.Equal(t, 2, finding.ReuseCount)
	}
}

func TestPasswordAuditorMissingAndEmpty(t *testing.T) {
	auditor, store, _ := auditServiceFixture(t, "password")
	store.fail = true
	result := auditor.Run(context.Background(), nil)
	require.Equal(t, 1, result.LoadErrors)
	require.False(t, result.LocalComplete)
	auditor, _, _ = auditServiceFixture(t, "")
	result = auditor.Run(context.Background(), nil)
	require.True(t, result.LocalComplete)
	require.Zero(t, result.Passwords)
}

func TestCancelDuringBreachLookupKeepsLocalFindings(t *testing.T) {
	auditor, _, checker := auditServiceFixture(t, "password")
	checker.started = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan AuditResult, 1)
	go func() { finished <- auditor.Run(ctx, nil) }()
	<-checker.started
	cancel()
	result := <-finished
	require.True(t, result.Cancelled)
	require.True(t, result.LocalComplete)
	require.Len(t, result.Findings, 1)
	require.Equal(t, 0, result.Findings[0].Score)
}

func TestCancellationUnblocksProgressDelivery(t *testing.T) {
	auditor, _, checker := auditServiceFixture(t, "password")
	checker.started = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	progress := make(chan AuditProgress)
	finished := make(chan AuditResult, 1)
	go func() { finished <- auditor.Run(ctx, progress) }()
	<-progress // Receive the HIBP phase transition before blocking later progress updates.
	// Cancel an active lookup without receiving subsequent progress updates.
	<-checker.started
	cancel()
	select {
	case result := <-finished:
		require.True(t, result.Cancelled)
	case <-time.After(time.Second):
		t.Fatal("audit did not stop after cancellation")
	}
	_, open := <-progress
	require.False(t, open)
}
