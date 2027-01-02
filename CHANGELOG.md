# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## Unreleased

### Added

- feat(browser): add a browser extension with login autofill for Chrome, Chromium, and Firefox
- feat(ios): unlock vaults with Face ID or Touch ID in iPhone builds from source

### Changed

- docs(license): add the App Store Exception to AGPL-3.0-or-later
- feat(android): prefer StrongBox for new biometric keys on supported devices

### Fixed

- fix(cli): preserve TOTP settings with `paw cli edit --totp-stdin`
- fix(ui): keep favicon downloads on HTTPS when following redirects

### Dependencies

- Updated:
  - Fyne to Paw's `v2.9.0-dev.paw.4` tag, which enables the `fyne.Do` threading model by default for builds and tests.
  - `github.com/fyne-io/image` to v0.1.2, which includes the ICO transparency fix.
  - Fyne Tools to the downstream version that packages Face ID and StrongBox support.
  - `go.lucor.dev/favicon` v0.2.0 → v0.3.1, which uses the upstream ICO transparency fix ([fyne-io/image#10](https://github.com/fyne-io/image/pull/10)).
  - `golang.org/x/crypto` v0.60.0 → v0.61.0
  - `golang.org/x/image` v0.47.0 → v0.49.0
  - `golang.org/x/net` v0.63.0 → v0.65.0, which fixes excessive CPU usage when processing long, invalid hostnames ([GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051)).
  - `golang.org/x/sys` v0.50.0 → v0.51.0
  - `golang.org/x/term` v0.48.0 → v0.49.0
  - `golang.org/x/text` v0.44.0 → v0.45.0

## 0.38.0 - 26 Dec 2026

### Added

- feat(android): unlock vaults with biometrics on supported devices [#28](https://github.com/lucor/paw/issues/28)
- feat(cli): add vault name completion to `paw cli export`

### Changed

- feat(cli)!: choose the export format by file extension. Use `.paw` in place of `--paw`, `.cxf.age` for encrypted CXF, or `.cxf` with `--plaintext`.
- ui: move Export vault to Vault settings under Backup. Default to encrypted Paw archives and suggest a filename with the date and time.
- ui: use a one-time password icon for the Codes tab.
- settings: lock vaults after five minutes in the background by default for new profiles.
- settings: turn off automatic favicon downloads by default for new profiles.
- ui: improve contrast in the light and dark themes.
- perf(macOS): speed up locale detection. ([jeandeaual/go-locale#39](https://github.com/jeandeaual/go-locale/pull/39))

### Fixed

- fix(ui): show favicons at a consistent size in lists and login details
- fix(ui): preserve transparency in ICO favicons and show the login initial when the favicon is fully transparent ([fyne-io/image#10](https://github.com/fyne-io/image/pull/10))
- fix(ui): keep the vault appearance preview visible with long names and narrow windows
- fix(ui): show the Android keyboard when confirming the export password
- fix(ui): save Paw archives through the Android file picker

### Dependencies

- Updated:
  - Fyne to Paw's `v2.9.0-dev.paw.2` tag ([lucor/fyne#1](https://github.com/lucor/fyne/pull/1)).
  - `github.com/urfave/cli/v3` v3.15.2 → v3.16.3

## 0.37.0 - 18 Dec 2026

### Added

- feat(cli,ui): support multiple login website URLs
- feat(cli,ui): add Wi-Fi item support #18
- feat(ui): show centered initials for logins without a favicon and offer 12 colors for login initials and vault appearance
- feat(ui): search verification codes by login title, username, or tag
- feat(ui): group verification codes by refresh interval with one shared countdown per group

### Changed

- ui: show the requesting process name, PID, and executable path in the SSH vault unlock dialog when available.
- perf(ui): speed up vault item list updates
- perf(ui): improve Codes view performance by loading verification codes as you scroll
- ui: show a circular countdown next to the verification code in login details
- perf(agent): skip loading SSH keys excluded from the agent during vault unlock and Sync reconciliation.

### Fixed

- fix(storage,ui): prevent stale settings overwrites
- fix(model): derive login summary subtitles from the first BasicAuth username and preserve the original CXF subtitle
- fix(cli): preserve absent usernames during interactive login editing

### Dependencies

- Changed:
  - `github.com/ebitengine/purego` v0.10.1 is now a direct dependency for macOS SSH requester identification.
- Updated:
  - Fyne to Paw's `v2.9.0-dev.paw.1` tag, which includes the Windows notification security fix released in Fyne v2.8.5 ([GHSA-558x-h934-5rwc](https://github.com/fyne-io/fyne/security/advisories/GHSA-558x-h934-5rwc)).
    The downstream patches are tracked in [lucor/fyne#1](https://github.com/lucor/fyne/pull/1).
  - `github.com/urfave/cli` v3.14.0 → v3.15.2

## 0.36.0 - 10 Dec 2026

### Added

- feat(cli,ui): add credit card item support #18
- feat(cli,ui) add support for API key items #18
- feat(cli,ui): add configurable scrypt work factor #30
- feat(cli,ui): support hybrid post-quantum SSH keys #32
- feat(cli,ui): add SSH key comment support

### Changed

- cli: simplify optional field handling and interactive prompts.
- cli: remove the legacy `sync --reconcile` mode.
- chore: replace the icon generation script with a Go command.
- fix(cli)!: standardize built-in field selectors

### Fixed

- all: preserve CXF metadata when editing login, TOTP, SSH key, and note credentials.
- all: preserve SSH key credentials unless explicitly replaced.
- cli: handle missing usernames when editing login items.
- otp: improve TOTP secret normalization and validation.
- all: use consistent password generator defaults and length limits across CLI and GUI.
- all: align TOTP parameter limits across CLI and GUI.
- all: unify item title validation and support titles containing slashes in the CLI.
- ui: prevent duplicate item titles when renaming entries.

### Dependencies

- Updated:
  - `golang.org/x/crypto` v0.59.0 → v0.60.0

## 0.35.1 - 04 Dec 2026

### Fixed

- ui: restore attachment actions in item details.

## 0.35.0 - 02 Dec 2026

### Added

- agent: unlock vaults on demand for SSH signing and automatically load configured SSH keys.
- cli: manage vault authorization sessions and configure their lifetime.
- settings: optionally disable password strength estimates and related audit findings.

### Changed

- agent: separate SSH signing from vault control, preventing forwarded agents from accessing control operations.
- agent: restrict local sockets and named pipes to the current user.
- storage: remove migration support for legacy vault identities and item layouts; see the upgrade note below.

### Fixed

- storage: reject stale vault updates instead of overwriting newer persisted changes.
- agent: update SSH key authorizations when vaults lock or their contents change.
- agent: prevent unresponsive control connections from blocking requests indefinitely.
- ui: report when SSH-agent cleanup cannot be confirmed after vault deletion.
- ui: wait for Sync to stop before navigating, restore menus and shortcuts, and apply pending vault locks after cancellation.
- chore: allow passwords beyond the strength estimator's length limit and continue checking them for reuse and breaches.
- chore: verify that Unicode passwords are preserved exactly and fix their masked character count ([#22](https://github.com/lucor/paw/issues/22)).

### Dependencies

- Added:
  - `github.com/Microsoft/go-winio v0.6.4`
- Updated:
  - `filippo.io/age` v1.3.2 → v1.4.0
  - `go.lucor.dev/zxcvbn` v0.0.0 → v0.1.0
  - `golang.org/x/crypto` v0.58.0 → v0.59.0
  - `golang.org/x/net` v0.61.0 → v0.63.0
  - `golang.org/x/sys` v0.49.0 → v0.50.0
  - `golang.org/x/term` v0.47.0 → v0.48.0
  - `golang.org/x/text` v0.43.0 → v0.44.0
- Removed:
  - `gopkg.in/natefinch/npipe.v2` (replaced by `github.com/Microsoft/go-winio`)

**Upgrade note:** Use Paw v0.34.0 to migrate legacy vault identities and item layouts, and recover interrupted identity or item migrations before upgrading. Restart any running Paw agent when upgrading.

## 0.34.0 - 24 Nov 2026

### Added

- ui: add CXF custom fields to credential details and editors.
- ui: add tag editing, search, and filtering.
- cli: add interactive credential management, custom fields, JSON output, external-editor support for multiline fields, and shell completion.

### Changed

- cli: unify terminal interactions and standardize command behavior and output.
- ui: improve the presentation and editing of long, hidden custom fields.
- deps(cli): add charm.land/huh/v2 for interactive terminal prompts.
- deps(test): add charm.land/bubbletea/v2 for CLI prompt tests.

### Fixed

- otp: generate correct ten-digit codes.

## 0.33.0 - 18 Nov 2026

### Added

- android: build and publish arm64 APKs.
- android: add adaptive launcher icons.
- sync: discover and connect to nearby devices on Android over IPv4 and IPv6.
- settings: configure the local device name shown during sync.

### Changed

- mobile: store app data in the Fyne application directory and avoid creating log files.
- storage: support attachment operations on Android.
- ui: hide the desktop menu on mobile and align page margins consistently.

## 0.32.0 - 16 Nov 2026

### Added

- sync: synchronize and clone vaults directly between devices on the same local network, using the desktop app or CLI
- sync: review conflicting changes during synchronization and choose how to resolve them.
- sync: connect devices directly with a link when network discovery is unavailable.

### Changed

- encryption: use hybrid post-quantum age encryption combining X25519 and ML-KEM-768. Existing vaults are upgraded automatically when unlocked, keeping the same master password.
- cli: commands that select a vault now accept its name, full Vault ID, or a unique ID prefix.
- docs: README now includes Homebrew and Go installation instructions and links to the full documentation.
- chore: bump Go toolchain to 1.27.4

### Fixed

- desktop: open the About screen from vault settings.
- desktop: show the correct release version in packaged application binaries.

## 0.31.0 - 09 Nov 2026

### Added

- add item history with previous version restore
- add encrypted file attachments in CLI and GUI
- add encrypted Paw archive import and export

### Changed

- ci: build Linux packages on Debian Bookworm

### Fixed

- ui: refine search input icons
- ui: align vault selector rows with item list layout
- ui: restore vault selector action after locking a vault
- storage: exclude creation time from content hash calculations

## 0.30.0 - 04 Nov 2026

- ui: rebuild vault navigation, item lists, details, and editors with a consistent Fyne interface
- ui: add Codes for authenticator credentials and a password audit overview with findings
- vault: add appearance settings, master password changes, and deletion controls
- backup: add Paw CXF export and restore flows
- settings: consolidate application preferences and add background auto-lock
- password: use crypto/rand for random passwords and PINs, independent of the vault key
- password: preserve manual edits to generated passwords as custom values
- theme: improve semantic color contrast and support runtime appearance changes
- assets: update the macOS app icon and remove unused Tabler icons
- refactor: centralize credential models and shared operations
- docs: update README features, backup details, and icon credits

Note: Paw v0.30.0 is the last release that includes both automatic migration from Fyne's deprecated data directory and conversion of legacy vaults to CXF. If you skip v0.30.0, install and open it before upgrading so it can convert your vaults. To move data manually, close Paw and move `vaults` from `<UserConfigDir>/fyne/dev.lucor.paw/vaults` to `<PAW_HOME>/.paw/storage` (or `~/.paw/storage` when `PAW_HOME` is unset). Back up the source first; if the destination already exists, do not merge the directories.

## 0.29.0 - 27 Oct 2026

- storage: migrate existing vaults to CXF automatically when they are unlocked, and keep the original vault as a backup
- storage: report item migration errors and leave the active vault unchanged if migration fails
- cli: migrate to urfave/cli v3
- ui: show migration progress and fix SSH key forms and login favicon downloads
- build: use `go.lucor.dev/paw` as the Go module path and depend on the published CXF module

## 0.28.1 - 21 Oct 2026

- build: use Go 1.26.10 for release binaries, including security fixes for TLS certificate verification
- dev: pin the Go toolchain to 1.27.3

## 0.28.0 - 14 Oct 2026

- all: update Fyne to v2.8.2 and age to v1.3.2
- security: update Go dependencies, including a fix for a vulnerability in image processing
- clipboard: update clipboard handling for compatibility with golang.design/x/clipboard v0.11.0
- release: automate Linux, macOS, and Windows package builds and publishing
- docs: add platform installation instructions
- dev: require Go 1.26 or newer and add mise tasks, static analysis, and vulnerability checks

## 0.27.0 - 22 Aug 2025

- all: migrate license from MPL-2.0 to AGPL-3.0-or-later

## 0.26.0 - 16 Aug 2025

- fix: wrap UI calls in fyne.Do/DoAndWait for Fyne 2.6.2 compatibility
- fix: w.Clipboard is deprecated: use App.Clipboard() instead. (SA1019)
- deps update:
  - fyne.io/fyne/v2 v2.6.2
  - github.com/fyne-io/image v0.1.1
  - golang.org/x/crypto v0.33.0
  - golang.org/x/net v0.35.0
  - golang.org/x/term v0.29.0

## 0.25.0 - 13 Feb 2025

- all: update Go toolchain to 1.19
- all: update Fyne to v2.5.4
- all: update age to v1.2.1
- ui: fix a possible nil pointer on loginURL when upgrading paw from previous versions
- systray: enable only if the StatusNotifierWatcher is available on the supported unix system

- deps replace:
  - golang.org/x/mobile with github.com/fyne-io/gomobile-bridge@v0.1.0
    to fix android build by @serialt via #14

- deps update:
  - fyne.io/fyne v2.5.4
  - filippo.io/age v1.2.1
  - golang.org/x/crypto v0.32.0
  - golang.org/x/image v0.24.0
  - golang.org/x/net v0.34.0
  - golang.org/x/sync v0.11.0
  - golang.org/x/term v0.28.0

## 0.24.0 - 02 May 2024

This release focuses on enhancing the user experience by improving favicon downloads,
form validations, and fixing various display issues.
It also paves the way for supporting browser extensions,
introducing an initial implementation of the native messaging protocol.

Details:

- ui: update icon to use tabler.io icon
- ui: improve validation
- ui: improve audit view
- ui: improve favicon downloader
- ui: improve note field display
- ui,preferences: allow to disable favicon downloader
- all: add application state
- all: update to store time in UTC
- browser: initial implementation of native messaging protocol to support browser extensions

- deps add:
  - github.com/fyne-io/image v0.0.0-20220602074514-4956b0afb3d2

- deps update:
  - fyne.io/fyne v2.4.5

## 0.23.0 - 10 March 2024

- storage: allow to set a storage root with `PAW_HOME` env var
- storage: add mock
- paw,ui: add initial support for item autofill
- paw,ui: add support to subtitle
- ui: improve unlock vault view
- ui: remove unused parameter

## 0.22.2 - 17 February 2024

- sshagent: fix SignWithFlags implementation
- ui: update website info into about view
- ui: update SSH key filter label

- deps remove:
  - golang.org/x/text

## 0.22.1 - 15 February 2024

- ui: detail view could not show multiline label correctly

## 0.22.0 - 14 February 2024

- all: improve health service performance creating a lock file
- all: update logo
- all: move main into project root
- all: detach console when running on Windows
- agent: update to use named pipe on Windows
- cli: disable clipboard on FreeBSD
- otp: ensure decoded key is padded
- otp: fix padding issue for the 2fa code
- ui: view could not refresh correctly using menu shortcuts

- deps add:
  - gopkg.in/natefinch/npipe.v2 v2.0.0-20160621034901-c1b8fa8bdcce
- deps upgrade:
  - fyne.io/fyne v2.4.4

## 0.21.2 - 28 January 2024

- mobile: fix `undefined: clipboardWriteTimeout`

## 0.21.1 - 24 January 2024

- cli: disable CLI application on mobile OSes  
- ui: fix background color for the delete button in the edit view

## 0.21.0 - 21 January 2024

- all: merge CLI and GUI apps to provide only a binary
- deps upgrade:
  - fyne.io/fyne v2.4.3
    - golang.org/x/crypto v0.18.0
    - golang.org/x/image v0.15.0
    - golang.org/x/sync v0.6.0
    - golang.org/x/term v0.16.0
    - golang.org/x/text v0.14.0

## 0.20.1 - 15 November 2023

- ui: update the vault layout to focus the search box using shift+tab
- deps: update systray to fix a possible panic

## 0.20.0 - 09 November 2023

- agent: initial implementation of the server agent to handle SSH keys and CLI sessions
- agent: initial implementation of the client agent to manage CLI sessions
- cli,ui: add support for encrypted SSH keys with a passphrase for SSH item
- storage: add SocketAgentPath method to the Storage interface
- ui: update edit view to display a single action instead of the menu
- deps upgrade:
  - filippo.io/age v1.1.1
  - fyne.io/fyne v2.4.1
  - fyne.io/systray v1.10.1-0.20231105182847-18ba13a8fe2b
  - golang.design/x/clipboard 0.7.0
  - golang.org/x/crypto v0.14.0
  - golang.org/x/sync v0.4.0
  - golang.org/x/image v0.13.0
  - golang.org/x/term v0.13.0
  - golang.org/x/text v0.13.0
- deps remove:
  - github.com/mikesmitty/edkey

## 0.19.1 - 01 October 2022

- ui: update preferences view to be scrollable
- ui: disable validation for the note entry

## 0.19.0 - 01 October 2022

- ui: quit from main menu does not quit the app
- ui: add preferences view #9
- ui: allow note entry to receive focus when tab is pressed
- ui: allow item list to receive focus when tab is pressed (via fyne upgrade)

- deps upgrade:
  - fyne.io/fyne v2.2.4-0.20221001083711-23d1052ad20e

## 0.18.0 - 21 September 2022

- ui, storage: initial support for mobile
- ui: systray initial implementation
- import: add ssh key type

- deps upgrade:
  - fyne.io/fyne v2.2.3
  - golang.design/x/clipboard v0.6.2
  - golang.org/x/image v0.0.0-20220601225756-64ec528b34cd
  - golang.org/x/text v0.3.7

## 0.17.1 - 02 April 2022

- gui: fix incorrect value for the public key displayed into thr ssh key view

## 0.17.0 - 29 March 2022

- all: add Ed25519 and RSA SSH keys support
- deps add:
  - github.com/mikesmitty/edkey v0.0.0-20170222072505-3356ea4e686a
- deps upgrade:
  - fyne.io/fyne v2.1.4
  - golang.org/x/crypto v0.0.0-20220321153916-2c7772ba3064
  - golang.org/x/image v0.0.0-20220321031419-a8550c1d254a
  - golang.org/x/sync v0.0.0-20210220032951-036812b2e83c
  - golang.org/x/term v0.0.0-20210927222741-03fcf44c2211

## 0.16.1 - 08 March 2022

- gui: fix item creation should show default content on cancel

## 0.16.0 - 28 February 2022

- all: fix regression about setting item date
- cli: add the "-c, --clip" option to copy password to clipboard
- cli: update messages to printed correctly on stdout and stderr
- cli:list command will show an hint message if no vaults are found
- cli,deps: add golang.design/x/clipboard
- gui,deps: update fyne.io/fyne to v2.1.3

## 0.15.0 - 26 January 2022

- cli: add CLI application #3

## 0.14.0 - 09 January 2022

> This release updates the internal storage, so previous versions won't be compatible.
> Starting from this release the data is encoded in json in place of gob
> and update to use a password protected age key (X25519) to decrypt and encrypt the vault data.
> This allow to decrypt the items using the age tool and have the content directly accessible once decrypted.

- paw: update to use a password protected age key (X25519) to decrypt and encrypt the vault data
- paw: data encoded in json in place of gob
- paw,ui: group vault ItemMetadata by ItemType
- paw,ui: export item UX improvement: items are now decoded concurrently and a progress bar is shown if needed
- ui: show item count into the item select list
- ui: fix renaming an item when a filter is specified could display the vault empty view

## 0.13.1 - 07 January 2022

- paw: item creation was not working correctly
- doc: update screenshot

## 0.13.0 - 07 January 2022

> This release updates the internal storage, so previous versions won't be compatible.

- paw: the website item has be renamed into login to make it more general purpose
- ui: support showing website favicons #8
- favicon: add package favicon that provides a favicon downloader #8
- ico: add package ico that implements a minimal ICO image decoder #8

## 0.12.0 - 03 January 2022

> This release updates the internal storage, so previous versions won't be compatible.

- paw,ui: import items from file #6
- paw,ui: export items to file #7
- haveibeenpwned,ui: improve password audit

## 0.11.0 - 28 December 2021

> This release updates the internal storage, so previous versions won't be compatible.

- paw: items are now stored into dedicated age files
- paw,ui: add passphrase support #4
- paw,ui: add pin password support

## 0.10.0 - 21 December 2021

### Added

- Password audit against data breaches #1
- Add TOTP and HTOP support #5

## 0.9.0 - 11 December 2021

- First release
