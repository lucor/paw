// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"log"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/logging"
	"go.lucor.dev/paw/internal/model"
)

// TestBackgroundAutoLockLogging checks both legacy and structured output at debug level.
func TestBackgroundAutoLockLogging(t *testing.T) {
	previousLogger := slog.Default()
	previousOutput := log.Writer()
	previousFlags := log.Flags()
	// restoreLogging restores both destinations changed by logging.Configure.
	restoreLogging := func() {
		slog.SetDefault(previousLogger)
		log.SetOutput(previousOutput)
		log.SetFlags(previousFlags)
	}
	t.Cleanup(restoreLogging)
	t.Setenv("PAW_LOG_LEVEL", "debug")
	var output bytes.Buffer
	require.NoError(t, logging.Configure(&output))

	now := time.Now()
	locks := 0
	// countLock records expiration without opening a vault.
	countLock := func() { locks++ }
	controller := newBackgroundAutoLock(countLock)
	// currentTime lets the test reach the deadline without sleeping.
	currentTime := func() time.Time { return now }
	controller.now = currentTime
	t.Cleanup(controller.close)
	controller.configure("")
	controller.configure(model.AutoLockNever)
	controller.configure(model.AutoLockOneMinute)
	controller.exitedForeground()
	now = now.Add(time.Minute)
	controller.expire(controller.generation)
	controller.enteredForeground()
	require.Equal(t, 1, locks)
	require.Empty(t, output.String())

	controller.configure("1m0s")
	require.Zero(t, controller.delay)
	require.Contains(t, output.String(), "level=WARN")
	require.Contains(t, output.String(), "component=ui.auto_lock")
	require.Contains(t, output.String(), "unsupported timeout")
	require.Contains(t, output.String(), "key=1m0s")
}

func TestAutoLockOptionsUseSupportedKeys(t *testing.T) {
	for _, label := range autoLockLabels() {
		key := autoLockKey(label)
		require.Equal(t, label, autoLockLabel(key))
		if label != "Never" {
			_, ok := autoLockByKey(key)
			require.True(t, ok, label)
		}
	}
}

func TestAutoLockAcceptsOnlyStableKeys(t *testing.T) {
	delay, enabled := autoLockByKey("1m0s")
	require.False(t, enabled)
	require.Zero(t, delay)
	require.Equal(t, settingsAutoLockNever, autoLockLabel("1m0s"))
}

func TestBackgroundAutoLockRejectsStaleTimer(t *testing.T) {
	now := time.Now()
	locked := 0
	c := newBackgroundAutoLock(func() { locked++ })
	c.now = func() time.Time { return now }
	t.Cleanup(c.close)
	c.configure(model.AutoLockOneMinute)
	c.exitedForeground()
	old := c.generation
	c.enteredForeground()
	c.exitedForeground()
	now = now.Add(2 * time.Minute)
	c.expire(old)
	require.Zero(t, locked)
	c.expire(c.generation)
	require.Equal(t, 1, locked)
}

func TestBackgroundAutoLockRecalculatesFromBackgroundEntry(t *testing.T) {
	now := time.Now()
	locked := 0
	c := newBackgroundAutoLock(func() { locked++ })
	c.now = func() time.Time { return now }
	t.Cleanup(c.close)
	c.configure(model.AutoLockFiveMinutes)
	c.exitedForeground()
	now = now.Add(2 * time.Minute)
	c.configure(model.AutoLockOneMinute)
	require.Equal(t, 1, locked)
	c.close()
	c.expire(c.generation)
	require.Equal(t, 1, locked)
}

func TestBackgroundAutoLockLocksAfterConfiguredDeadline(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	locked := 0
	controller := newBackgroundAutoLock(func() { locked++ })
	controller.now = func() time.Time { return now }
	controller.configure(model.AutoLockOneMinute)
	controller.exitedForeground()
	now = now.Add(59 * time.Second)
	controller.enteredForeground()
	require.Zero(t, locked)

	controller.exitedForeground()
	now = now.Add(61 * time.Second)
	controller.enteredForeground()
	require.Equal(t, 1, locked)
}

func TestBackgroundAutoLockNeverCancelsPendingLock(t *testing.T) {
	now := time.Now()
	locked := 0
	controller := newBackgroundAutoLock(func() { locked++ })
	controller.now = func() time.Time { return now }
	controller.configure(model.AutoLockOneMinute)
	controller.exitedForeground()
	controller.configure(model.AutoLockNever)
	now = now.Add(2 * time.Minute)
	controller.enteredForeground()
	require.Zero(t, locked)
}
