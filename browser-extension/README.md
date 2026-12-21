# Paw browser extension

This directory contains Paw's browser extension for Chrome, Chromium, and
Firefox. It uses vanilla TypeScript and WXT. Development, build, verification,
and packaging workflows are managed through Paw's repository-root mise
configuration.

## Keyboard shortcuts

| Command | Default shortcut | What it does |
| --- | --- | --- |
| Open popup | Alt+Shift+S | Open Paw and focus the login search. |
| Fill login | Alt+Shift+L | Detect the login form and fill its identified credential fields. |
| Fill username | Unassigned | Fill the focused input with the username. Alt+Shift+U is recommended. |
| Fill password | Alt+Shift+K | Fill the focused input with the password. |
| Fill TOTP | Alt+Shift+O | Fill the focused input with the current one-time code. |

Fill shortcuts use logins for the current HTTPS origin. If Paw needs you to
choose an account, it opens the popup for explicit selection. Paw leaves form
submission to you.

To customize a shortcut or assign **Fill username**, find Paw in your browser's
extension shortcut settings and enter the key combination next to the command.

- **Chrome and Chromium:** Open `chrome://extensions/shortcuts`.
- **Firefox:** Open `about:addons`, select the gear icon, then select
  **Manage Extension Shortcuts**.

On macOS, use Option for Alt. If a browser or another extension already uses
the combination, choose an available shortcut in the same settings.

### Inside the popup

| Shortcut | What it does |
| --- | --- |
| Arrow Down | Move from search to the first login, or move to the next login. |
| Arrow Up | Move to the previous login, or return to search from the first login. |
| Alt+U | Copy the username. |
| Alt+K | Copy the password. |
| Alt+O | Copy the current one-time code (TOTP). |
| Alt+G | Open a login's website in a new tab, or show its website choices. |

Search has focus when the popup opens. Copy and website shortcuts use the
focused login or the login whose action menu is open. When a login has
multiple websites, Alt+G focuses the first choice. Press Enter to open
the focused website. Use Option in place of Alt on macOS.

## Development

Run `mise run generate-icons` from the Paw repository root to refresh the GUI
and extension interface icons. The [icon catalog](../cmd/generate-icons/main.go)
marks shared icons with `browser: true`. It uses pinned Lucide SVGs by default
and loads original Paw artwork from `assets/icons/<name>.svg` for custom icons.
To refresh selected icons in both interfaces, run
`mise run generate-icons -- globe vault`.

Commit the generated light and dark PNGs in `public/icons/ui/`. Full generation
also copies the existing Paw vault mark unchanged and writes the complete
Lucide license to `public/THIRD_PARTY_LICENSES`, included in extension packages
and the Firefox source archive. The numbered application icons in
`public/icons/` are maintained separately.
