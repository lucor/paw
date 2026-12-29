# Paw browser extension

This directory contains Paw's browser extension for Chrome, Chromium, and
Firefox. It uses vanilla TypeScript and WXT. Development, build, verification,
and packaging workflows are managed through Paw's repository-root mise
configuration.

## Build and load from source

Until the extension is published to browser add-on stores, build it from the
Paw repository and load the unpacked output in your browser.

### Build

From the Paw repository root using [mise](https://mise.jdx.dev/):

```sh
mise run extension-setup
mise run extension-build          # Chrome and Chromium
mise run extension-build-firefox  # Firefox
```

Or run `bun` directly from `browser-extension/`:

```sh
bun install --frozen-lockfile
bun run build          # Chrome and Chromium
bun run build:firefox  # Firefox
```

### Load in the browser

- **Chrome and Chromium:** Open `chrome://extensions`, enable **Developer mode**,
  select **Load unpacked**, and choose `browser-extension/.output/chrome-mv3`.
- **Firefox:** Open `about:debugging#/runtime/this-firefox`, select **Load
  Temporary Add-on...**, and choose
  `browser-extension/.output/firefox-mv3/manifest.json`.

### Connect to Paw

Use the extension with a Paw desktop build that supports browser integration.
Launch Paw, unlock a vault, and turn on **Vault settings → Security → Browser
integration** for each vault you want to use. When you open the extension and
connect, approve the browser connection in Paw.

## Keyboard shortcuts

### Browser commands

These shortcuts work from the browser while the Paw popup is closed.

| Command | Windows and Linux | macOS | What it does |
| --- | --- | --- | --- |
| Open popup | Alt+Shift+S | Control+Shift+S | Open Paw and search for logins. |
| Fill login | Alt+Shift+F | Control+Shift+F | Detect and fill the login's credential fields. |
| New login in Paw | Alt+Shift+C | Control+Shift+C | Open an unsaved login in Paw or choose a destination in the popup. |
| View in Paw | Alt+Shift+V | Control+Shift+V | Open a matching login in Paw or choose one in the popup. |

On macOS, use the physical Control key (⌃) for these commands. Command (⌘)
does not activate them by default.

Fill login fills detected fields directly when exactly one available login
matches the current HTTPS origin and the match list is complete. Only enabled,
unlocked vaults contribute logins. A locked vault does not block a unique match.
Paw sorts exact matches first and trims results from the end, so even a truncated
search includes every match if it shows an unrelated login.

If there are no matches, several matches, or too few results to confirm
uniqueness, Paw opens the popup for explicit selection. However you open it,
the popup searches afresh. With an empty search across all vaults, it tells you
when no available login matches the website. You choose when to fill and submit.

View in Paw uses the same exact HTTPS match and completeness rules as Fill
login. Without a confirmed unique match or a valid HTTPS origin, it opens
the popup. Neither navigation command reads credentials or fills fields.

New login in Paw opens the editor directly only when exactly one vault is
enabled for the browser and it is unlocked. On HTTPS pages, Paw suggests the
origin and available page title. Other pages supply neither default. You
review and save the login yourself. With multiple enabled vaults, you choose
the destination in the popup even if only one vault is unlocked.

Both commands open the normal popup if you need to authorize the browser
or no vault is available. The popup starts a fresh search once authorized.
The command never resumes automatically. Use Alt+C or Alt+V in the popup
(Control+C or Control+V on macOS) to start the action yourself.

Fill login also supports pages that manage sign-in without an HTML form.
On those pages a username needs an explicit `autocomplete="username"` hint
when filling it alongside a password or one-time code.
Paw checks that recognized credential fields share the same form association.

Some forms use the non-standard `autocomplete="true"` to enable autocomplete.
Like `on` and `off`, standalone `true` gives Paw no information about the
field's purpose. Paw can use a text or email field marked `true` as the
username only if it is the sole positional candidate in the same form,
precedes the password and passes the usual validation checks.
The hint alone cannot trigger an identifier-only fill.

If Paw finds no primary credential candidates (username, password or one-time
code), Fill login looks for exactly one identifier across the page. It accepts
`autocomplete="email"` or standalone `autocomplete="webauthn"` on text or
email inputs, and `autocomplete="tel"` or
`autocomplete="tel-national"` on text or telephone (`type="tel"`) inputs.
Multiple matches are ambiguous, even if one is an email field and another is
a telephone field. Paw never retries this fallback after rejecting a primary
candidate.

Paw fills the identifier with the saved username unchanged, whether it is an
email address or a phone number. The usual field and form checks still apply.

Standalone `webauthn` serves only as an identifier hint. Paw does not perform
passkey authentication. In `username webauthn` and `email webauthn`, the first
token still determines the field's role.

Some identifier-first pages include a password input for a later step. To avoid
blocking the first step, Fill login ignores a password with no explicit purpose
or with `current-password` when it has no rendering box (for example, under
`display: none`) or when `visibility: hidden` hides it directly or through
inheritance from a container. A password hidden this way cannot receive focus
even though it may still occupy space. Paw also ignores such a password when
it is both structurally concealed by `hidden`, `inert` or `aria-hidden="true"`
and visually hidden.

Opacity alone can leave a transparent password interactive. Paw keeps it as
a primary candidate, so the visibility check blocks the entire automatic fill.

For both Fill login and focused Fill, Paw trusts the original HTTPS document
only when its origin exactly matches the saved login. Form actions and their
overrides must use HTTPS and may point to another origin.

During multi-step sign-in, the browser can report a different fragment in
`sender.url` even when the tab and document agree. Paw therefore checks the
full URL of the active tab and the original top-level document instead of
requiring `sender.url` to match. The sender must still have the exact HTTPS
origin. The operation stays bound to its original window, tab and document
and ends on navigation or timeout.

To reduce the risk of placing credentials in URLs, Paw refuses to fill a
password or one-time code if the form or any associated submit button
explicitly declares GET. Username-only fills are exempt. Paw allows missing,
empty or unrecognized methods even though browsers may default to GET.
Paw never submits the form and cannot guarantee how the site sends credentials.

Fill login compares an existing username with the selected login without
changing the input. The username must match exactly, and the original input
must remain in the same document with its form association and recorded
constraints unchanged. It may be disabled, read-only, hidden or offscreen.
Only fields Paw fills must be empty, visible and editable.

To customize a browser command, find Paw in your browser's
extension shortcut settings and enter the key combination next to the command.

- **Chrome and Chromium:** Open `chrome://extensions/shortcuts`.
- **Edge:** Open `edge://extensions/shortcuts`.
- **Firefox:** Open `about:addons`, select the gear icon, then select
  **Manage Extension Shortcuts**.

If the operating system, browser or another extension already uses
the combination, choose an available shortcut in the same settings.

### Inside the popup

Use the Control (⌃) key on macOS or Alt on Windows and Linux for popup
actions. Use Shift alone to fill the focused page input. U selects the
username, P the password, and O the current OTP.
While editing the search, Shift still types uppercase letters.

| Shortcut | What it does |
| --- | --- |
| Enter | Fill the selected login when Fill has focus, or activate the focused button. |
| Escape | Dismiss the open menu or close the popup. |
| Arrow Down | Move from search to the first login, or move to the next login. |
| Arrow Up | Move to the previous login, or return to search from the first login. |
| Alt+U (Control+U on macOS) | Copy the username. |
| Alt+P (Control+P on macOS) | Copy the password. |
| Alt+O (Control+O on macOS) | Copy the current OTP. |
| Shift+U | Fill the focused page input with the username. |
| Shift+P | Fill the focused page input with the password. |
| Shift+O | Fill the focused page input with the current OTP. |
| Alt+G (Control+G on macOS) | Open a login's website in a new tab, or show its website choices. |
| Alt+C (Control+C on macOS) | Create a login in Paw. In All vaults, choose an unlocked destination. |
| Alt+V (Control+V on macOS) | View the login in Paw. |
| Alt+A (Control+A on macOS) | Add the current HTTPS website to the login when available. |

Search has focus while logins load. The first matching login's Fill button
receives focus when the initial search finishes, unless you've already
interacted with the popup. With no match, focus stays in search. Opening
the popup alone never retrieves credentials or fills a login.

The arrow keys focus each login's enabled Fill button when available, or
its action menu button otherwise. New login works even while editing search
or when there are no results. Other letter shortcuts use the login with
keyboard focus or the login whose action menu is open. The popup
closes as soon as the username, password, or OTP is copied to the clipboard.
Focus the page input before opening Paw to fill a single field. The selected
login must match the page's exact HTTPS origin. When a login has
multiple websites, Alt+G (Control+G on macOS) focuses the first choice.
Press Enter to open the focused website.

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
