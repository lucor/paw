# Browser extension browser tests

Playwright Test runs the TypeScript browser integration and end-to-end
specifications in Chromium in an isolated Linux container.

## Requirements

- Docker
- mise

## Run

From the repository root:

    mise run e2e

The task builds the Chrome and Firefox production bundles and runs both
specifications in a disposable container with synthetic vault data, no
network access, and no host mounts. It prints the location of the popup
screenshots on success and the collected diagnostics on failure.

## Browser integration coverage

`autofill.spec.ts` serves the production Chrome popup with simulated
extension APIs to test automatic fill, manual fill, copying, and when the
popup closes.
It reads the unlisted script selected by each production background bundle
using simulated extension APIs and Native Messaging. Both scripts run in
Chromium against local HTML. The test delivers a simulated start message
using the instance ID returned by the bundle.
These tests check field detection, focused input selection, credential
requests, input and change events, single-use listener cleanup, and
rejection of unsafe forms or changes to the fill target.

## Installed-extension end-to-end coverage

`authorization.spec.ts` loads the production Chrome extension in Chromium
and uses the real Paw GUI and Native Messaging host. It checks:

- Native Messaging registration
- Locked vault rejection
- Vault unlock through the GUI
- Browser authorization approval and denial
- Popup interactions, credential copying, and vault selection
- Browser disconnection

The installed-extension scenario verifies real clipboard writes and records
popup close requests in an extension tab. Native toolbar popup dismissal,
focus restoration, and pasting after dismissal require native verification.
Native Firefox and autofill through the installed extension with real Paw
remain outside this suite's coverage.
