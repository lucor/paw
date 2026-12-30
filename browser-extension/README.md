# Paw browser extension

This directory contains Paw's browser extension for Chrome, Chromium, and Firefox.
It is built with TypeScript and WXT, and its tasks are managed through `mise` from the Paw repository root.

## Build and load from source

Until the extension is published to browser add-on stores, build it from the Paw repository and load it manually in your browser.

### Build

From the Paw repository root using [mise](https://mise.jdx.dev/):

```sh
mise run extension-setup
mise run extension-build          # Chrome and Chromium
mise run extension-build-firefox  # Firefox
```

Or run `bun` directly inside `browser-extension/`:

```sh
bun install --frozen-lockfile
bun run build          # Chrome and Chromium
bun run build:firefox  # Firefox
```

### Load in the browser

- **Chrome and Chromium:** Open `chrome://extensions`, turn on **Developer mode**, click **Load unpacked**, and select `browser-extension/.output/chrome-mv3`.
- **Firefox:** Open `about:debugging#/runtime/this-firefox`, click **Load Temporary Add-on...**, and select `browser-extension/.output/firefox-mv3/manifest.json`.

### Connect to Paw

Use the extension with a Paw desktop build that supports browser integration. Open Paw, unlock a vault, and turn on **Vault settings → Security → Browser integration** for each vault you want to use. When you open the extension and connect, approve the browser request in Paw.

## Keyboard shortcuts

### Browser commands

These shortcuts work from your browser while the Paw popup is closed.

| Command | Windows and Linux | macOS | What it does |
| --- | --- | --- | --- |
| Open popup | Alt+Shift+S | Control+Shift+S | Open Paw and search for logins. |
| Fill login | Alt+Shift+F | Control+Shift+F | Fill the login fields on the current page. |
| New login in Paw | Alt+Shift+C | Control+Shift+C | Create a new login in Paw for the current page. |
| View in Paw | Alt+Shift+V | Control+Shift+V | Open the matching login in Paw. |

On macOS, use the **Control** key (`⌃`) rather than **Command** (`⌘`).

- **Fill login** fills the page automatically when one unlocked, enabled vault item matches the current HTTPS site. If there are no matches or more than one match, it opens the popup so you can choose. Paw never submits the form for you.
- **View in Paw** opens the matching login directly when there is one exact HTTPS match, or opens the popup otherwise.
- **New login in Paw** opens the editor directly when one unlocked vault is enabled for the browser, pre-filling the site URL and page title on HTTPS pages. If multiple vaults are enabled, it opens the popup so you can pick a vault.

If your browser is not authorized yet or no vault is available, these shortcuts open the popup first.

To change a shortcut, open your browser's extension shortcut settings:

- **Chrome and Chromium:** `chrome://extensions/shortcuts`
- **Edge:** `edge://extensions/shortcuts`
- **Firefox:** `about:addons`, click the gear icon, then select **Manage Extension Shortcuts**

### Inside the popup

Use **Alt** on Windows and Linux or **Control** (`⌃`) on macOS for popup actions. Use **Shift** with `U`, `P`, or `O` to fill a single focused field on the page.

| Shortcut | What it does |
| --- | --- |
| Enter | Fill the selected login when **Fill** is focused, or activate the focused button. |
| Escape | Close an open menu or close the popup. |
| Arrow Down | Move from the search box to the first login, or move to the next login. |
| Arrow Up | Move to the previous login, or return to the search box. |
| Alt+U (Control+U on macOS) | Copy the username. |
| Alt+P (Control+P on macOS) | Copy the password. |
| Alt+O (Control+O on macOS) | Copy the current one-time code. |
| Shift+U | Fill the focused page field with the username. |
| Shift+P | Fill the focused page field with the password. |
| Shift+O | Fill the focused page field with the current one-time code. |
| Alt+G (Control+G on macOS) | Open the login's website in a new tab, or show its website list. |
| Alt+C (Control+C on macOS) | Create a new login in Paw. |
| Alt+V (Control+V on macOS) | View the login in Paw. |
| Alt+A (Control+A on macOS) | Add the current HTTPS website to the login. |

When you copy a username, password, or one-time code, the popup closes automatically. To fill a single field with **Shift**, click the field on the page before opening the popup; the selected login must match the page's HTTPS origin.

## Development

From the Paw repository root:

- Run `mise run extension-check` to lint, run unit tests, type-check, build both browser targets, and verify the manifests.
- Run `mise run generate-icons` to refresh shared UI icons in both the desktop app and the extension (or `mise run generate-icons -- globe vault` for specific icons), then commit the updated PNGs in `public/icons/ui/`.
