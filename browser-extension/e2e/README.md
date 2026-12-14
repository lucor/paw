# Browser extension E2E tests

End-to-end tests for the Paw browser extension using the real Paw GUI,
Chromium, and Native Messaging in an isolated Linux container.

## Requirements

- Docker
- mise

## Run

From the repository root:

    mise run e2e

The task builds the image and runs the tests in a disposable container with
synthetic vault data, no network access, and no host mounts.

On failure, the path to the collected logs and Playwright diagnostics is
printed.

## Coverage

- Native Messaging registration
- Locked vault rejection
- Vault unlock through the GUI
- Browser authorization approval and denial
- Browser disconnection
