<div align="center">
    <img alt="Paw" src="logo/paw.png" height="128" />
</div>

# Simply a password manager

Paw stores your data locally in files encrypted with [age](https://age-encryption.org). It works offline and doesn't require an account.

Free and open source.

Paw provides a desktop app and command-line interface in a single binary, plus mobile apps for Android and iPhone. Run `paw` to open the desktop app or `paw cli` to use the command line. Both access the same local vaults.

See the [documentation](https://paw.pm/docs/) for installation and usage instructions.

## Screenshots

<table>
    <tr>
        <td><a href="images/list.png"><img alt="Paw vault showing login items and a Wi-Fi item" src="images/list.png" width="240" /></a></td>
        <td><a href="images/details.png"><img alt="Paw login showing two website URLs and a verification code with a circular countdown" src="images/details.png" width="240" /></a></td>
        <td><a href="images/codes.png"><img alt="Paw verification codes grouped by refresh interval, with a shared countdown for each group" src="images/codes.png" width="240" /></a></td>
    </tr>
</table>

## Main features

* Desktop application for Linux, macOS, Windows, and FreeBSD
* Android app for arm64 devices
* iPhone app for iOS 15 or later, built from source
* Biometric vault unlock on supported Android and iOS devices
* Desktop GUI and CLI modes from the same executable
* Browser extension for Chrome, Chromium, and Firefox with login autofill and one-time codes
* Hybrid post-quantum age encryption (X25519 and ML-KEM-768)
* Vault synchronization and cloning directly between devices on the local network
* Vault-integrated SSH agent
* Password audits for exposed, weak, and reused passwords
* Authenticator code (TOTP) support
* File attachments for Login and Secure Note items
* CXF-based credential storage
* Password-protected `.paw` archive backup and restore, including attachments and history
* CXF-compatible backup export and restore, plus SSH key import and export

### Later goals

* CXF import from other password managers
* Support for additional CXF credential types, including passkeys and identity documents
* Email masking support

## Installation

Install Paw using Homebrew on macOS and Linux, download a pre-built package from GitHub Releases, or install with Go.

### Homebrew (macOS and Linux)

Install the [Lucor Homebrew tap](https://github.com/lucor/homebrew-tap):

```sh
brew install --cask lucor/tap/paw
```

The qualified command adds the tap if needed. You can also add the tap first:

```sh
brew tap lucor/tap
brew install --cask lucor/tap/paw
```

On Linux, a current Homebrew installation with Linux cask support is required. The Homebrew `bin` directory must be on the `PATH` used by your desktop session for the Paw desktop launcher to run.

### Download a release

Download the latest stable packages from the [Releases page](https://github.com/lucor/paw/releases/latest). Packages are available for Linux (amd64 and arm64), macOS (Intel and Apple Silicon), Windows (amd64), FreeBSD (amd64 and arm64), and Android (arm64).

#### Android

Download the arm64 `.apk` from the [Releases page](https://github.com/lucor/paw/releases/latest) to your device and open it to install Paw. Android may ask you to allow the browser or file manager opening the APK to install unknown apps. Enable **Allow from this source**, return to the APK, and complete the installation. You can turn off this permission afterward.

Biometric vault unlock is available on Android 11 or later on devices with supported biometrics. After unlocking a vault, go to **Vault settings → Security → Biometric unlock** and confirm your master password. Enable it separately for each vault and device. You can still unlock the vault with your master password.

#### Linux

Download the `.tar.xz` package for your architecture and extract it. From the extracted directory containing the `Makefile`, run `make user-install` to install Paw for your user, or `sudo make install` to install it system-wide.

#### macOS

Download the `.dmg` package for your Mac: `darwin_amd64` for Intel or `darwin_arm64` for Apple Silicon. Open the disk image and drag Paw to Applications. Because Paw is not notarized, remove the quarantine attribute after copying it:

```sh
xattr -r -d com.apple.quarantine /Applications/Paw.app
```

Run this command again after upgrading Paw.

Launch Paw from `/Applications/Paw.app` before using browser integration. Its
per-user browser registration points directly to the executable inside that
application bundle.

#### Windows

Download and run the `.exe` package for amd64.

#### FreeBSD

Download and extract the `.tar.xz` package for your architecture. Install GNU Make (`gmake`) if needed, then from the extracted directory containing the `Makefile`, run `gmake user-install` to install Paw for your user, or `sudo gmake install` to install it system-wide.

### Install with Go

You need a version of Go supported by Paw, a C compiler, and the platform libraries listed in the [Fyne build requirements](https://docs.fyne.io/started/).

Run the install command from a Paw checkout so Go uses the Fyne replacement in Paw's `go.mod`.

```sh
git clone https://github.com/lucor/paw.git
cd paw
go install -tags migrated_fynedo .
```

Go installs `paw` in `GOBIN`, or in `GOPATH/bin` when `GOBIN` is not set. Add that directory to your `PATH` to run `paw` and `paw cli`.

### Build for iPhone

On macOS with Xcode, run `go tool fyne package --os ios --tags migrated_fynedo` from a Paw checkout to build `Paw.app`. Use Apple development signing and a provisioning profile for your iPhone to install the finished bundle.

To enable Face ID or Touch ID, unlock a vault and go to **Vault settings → Security → Biometric unlock**. Enable it separately for each vault and device.

## Usage

Run `paw` to open the desktop app, or use `paw cli` for command-line operations:

```sh
# Create a vault
paw cli init Personal

# Add an item (Paw prompts for the fields)
paw cli add login Personal GitHub

# Show an item (use --clip to copy the password instead of printing it)
paw cli show Personal/login/GitHub
```

Commands that select an existing vault accept its name, full Vault ID, or a unique Vault ID prefix of at least 7 characters (for example, `paw cli unlock Personal` and `paw cli unlock mjqxgz2` select the same vault).

Details: [Command reference](https://paw.pm/docs/cli/commands/) and [Desktop app](https://paw.pm/docs/desktop/).

### Browser extension

Use the extension with a version of the Paw desktop app that supports browser
integration. Launch Paw, unlock a vault, and turn on **Vault settings → Security →
Browser integration**. Enable it for each vault you want to use. When you open
the extension and connect, approve the browser connection in Paw.

Use the extension to find saved logins, fill or copy usernames, passwords, and
one-time codes, or open and create login items in Paw. Autofill requires an exact
match to the saved website's HTTPS origin. You submit the form yourself.

See the [extension keyboard shortcuts](browser-extension/README.md#keyboard-shortcuts).

### Shell completion

Install the generated script for your shell:

* **Bash** with `bash-completion` initialized: run `paw cli completion bash > ~/.paw-completion.bash` and add `source ~/.paw-completion.bash` to `~/.bashrc`.
* **Zsh**: add `source <(paw cli completion zsh)` to `~/.zshrc` after `compinit`.
* **Fish**: run `paw cli completion fish > ~/.config/fish/completions/paw.fish`.

Completion suggests commands, subcommands, flags, and vault names. For
`show` and `edit`, it also suggests vault and item type paths. Enter the item
title yourself. Vault names with shell punctuation are omitted, and Bash's
generated script does not reliably complete names containing spaces.
Some commands do not suggest flags when their arguments are incomplete.
PowerShell completion for `paw cli` is not supported.

## How vaults and passwords work

### Vault initialization

Paw stores credentials in one or more local vaults. Each vault uses a hybrid post-quantum age identity combining X25519 and ML-KEM-768, protected by the master password with age's scrypt-based password encryption. All vault data is encrypted at rest; only the vault name, icon, and color are stored unencrypted in `metadata.json` so Paw can list locked vaults.

Details: [Vault encryption](https://paw.pm/docs/security/vault-encryption/) and [Storage layout](https://paw.pm/docs/security/storage-layout/).

### Items

Paw supports Login, Password, Secure note, SSH key, API key, Credit card, and Wi-Fi items, with item history and encrypted file attachments. Login items can store multiple website URLs.

Details: [Items and history](https://paw.pm/docs/data/items-history/).

### SSH agent

Mark an SSH key with **Add to SSH agent** to make it available when its vault is unlocked. The desktop app can prompt you to unlock a locked vault when an SSH operation needs its key. The CLI also supports timed vault authorization sessions and loads marked keys on unlock.

Paw uses separate endpoints for SSH operations and Paw control, so forwarding the SSH agent does not expose vault control. See the [SSH agent guide](https://paw.pm/docs/ssh-agent/) for setup and session management.

### Password generation

Passwords, passphrases, and PINs are generated with Go's `crypto/rand` and do not depend on the vault key. You can also enter a password manually.

Details: [Password generator](https://paw.pm/docs/desktop/) and the [`pwgen` command](https://paw.pm/docs/cli/commands/).

### Backups

Open **Vault settings → Backup → Export vault**. Paw defaults to a password-protected `.paw` archive that includes attachments and item history. You can also export password-encrypted `.cxf.age` or plaintext `.cxf` documents. Neither CXF format supports attachments. Paw suggests a filename based on the vault name and local date and time.

Choose **Add vault → Restore from backup** to create a separate vault with a new master password. Existing vaults stay unchanged.

Details: [Backup and restore](https://paw.pm/docs/backup-restore/).

### Vault synchronization and cloning

Paw synchronizes and clones vaults directly between devices on the same local network, without cloud servers. Sync uses mDNS discovery, mutual TLS 1.3 with post-quantum key exchange, and ML-DSA-44 authentication. First-time pairing requires confirming a 6-digit code on both devices.

* **In the desktop app**: see [Vault synchronization](https://paw.pm/docs/desktop/).
* **In the CLI**: run `paw cli sync <vault>` to synchronize or `paw cli sync --clone` to clone. If mDNS discovery is unavailable, connect directly with `--link`.
* **Protocol details**: [Sync protocol & cryptography](https://paw.pm/docs/security/sync-protocol/).

The device Sync identity is stored in the local vault directory as `sync.age`. It is device-specific; do not copy this file to another device.

## Threat model

The threat model of Paw assumes there are no attackers on your local machine. Paw relies on established cryptography (such as age) rather than custom schemes, though the application itself has not yet undergone an independent third-party security audit. See the full [threat model](https://paw.pm/docs/security/threat-model/).

To report a security issue or vulnerability, follow the [security policy](https://github.com/lucor/paw/security/policy).

## License

Unless otherwise noted, Paw is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE) (AGPL-3.0-or-later) with the [App Store Exception](LICENSE-EXCEPTION) under Section 7.

Some components may be licensed under different terms - see individual file headers for specific licensing information and the [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) file for third-party dependencies.

## Contribute

See <https://lucor.dev/projects/#maintenance-policy>

## Credits

Paw is built with:

* [Go](https://go.dev/) — programming language
* [age](https://age-encryption.org) — encryption
* [Fyne](https://github.com/fyne-io/fyne) — graphical interface
* [Lucide](https://lucide.dev/) — icons
* [zxcvbn](https://github.com/lucor/zxcvbn) — password strength estimation (adapted fork)

Paw also uses [Have I Been Pwned](https://haveibeenpwned.com/Passwords) for optional compromised-password checks.

Also thanks to [pass](https://www.passwordstore.org/) and the other open-source password managers that inspired Paw.
