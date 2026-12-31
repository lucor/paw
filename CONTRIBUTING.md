# Contributing

See: https://lucor.dev/projects/#maintenance-policy

By submitting a contribution to Paw, you agree to license it under the
[GNU Affero General Public License v3.0 or later](LICENSE) (AGPL-3.0-or-later)
with the [App Store Exception](LICENSE-EXCEPTION).

When refreshing `internal/icon/systray.go` with `fyne bundle`, bundle into a
temporary file and replace the generated resource declaration only. Keep the
existing Paw license header, including the Section 7 notice.
`internal/icon/themed_resource.go` is a checked-in adaptation of Fyne code.
When refreshing it, keep both the Paw header and the upstream BSD notice.
