// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (!linux && !freebsd && !darwin && !windows) || android || ios

package nativehost

// Register is a no-op on platforms without supported desktop browsers.
func Register() []error { return nil }
