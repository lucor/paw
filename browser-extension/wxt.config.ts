// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { defineConfig } from "wxt";

const chromePublicKey =
  "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAqSIqM9o0E1xg8dSsALzM" +
  "fLh6c5h9Yjevmxbvh/CwC+UQhDUn8WaUTaiZXzQuRlaaNf/j1yoLFZlrw0bMkaBt" +
  "oqLwIThzkYyIatmSjIW+lxlWZn22NlWtvjmFHfctAtYGzfrl1o6/3eqPj1uz6wT5" +
  "SGKbAOWbK2yMrqFzc3CFvKo8G181QB7VCnqrx5pePavtbSP9JxjktB4Abud8305D" +
  "VhN+UppvlAsMHg2PpAIYWDA82dms7645zbsCNhdvcVvRj1ofbhOI78p2H0gh0wRH" +
  "P7wUqt2zevC9EjF8jSsPUb/y4Ssm1g/WjsyYOXzTO0FwN30B6lewOMfDLwqrIgBY" +
  "BwIDAQAB";
export default defineConfig({
  imports: false,
  // Paw targets MV3 in both browsers; WXT defaults Firefox to MV2.
  manifestVersion: 3,
  webExt: {
    disabled: true,
  },
  zip: {
    includeSources: [
      "entrypoints/**",
      "public/**",
      "utils/**",
      "scripts/**",
      "bun.lock",
      "bunfig.toml",
      "biome.json",
      "package.json",
      "README.md",
      "tsconfig.json",
      "wxt.config.ts",
    ],
    excludeSources: [
      "utils/test-helpers/**",
    ],
  },
  // manifest shares commands and permissions across both browser builds.
  manifest: ({ browser }) => ({
    name: "Paw",
    commands: {
      _execute_action: {
        suggested_key: {
          default: "Alt+Shift+S",
          mac: "MacCtrl+Shift+S",
        },
      },
      "fill-login": {
        description: "Fill login",
        suggested_key: {
          default: "Alt+Shift+F",
          mac: "MacCtrl+Shift+F",
        },
      },
      "new-login": {
        description: "New login in Paw",
        suggested_key: {
          default: "Alt+Shift+C",
          mac: "MacCtrl+Shift+C",
        },
      },
      "view-login": {
        description: "View in Paw",
        suggested_key: {
          default: "Alt+Shift+V",
          mac: "MacCtrl+Shift+V",
        },
      },
    },
    permissions: [
      "nativeMessaging",
      "activeTab",
      "scripting",
      "clipboardWrite",
    ],
    ...(browser === "firefox"
      ? {
          browser_specific_settings: {
            gecko: {
              id: "paw-firefox@lucor.dev",
              data_collection_permissions: {
                required: [
                  "none",
                ],
              },
            },
          },
        }
      : {
          key: chromePublicKey,
        }),
  }),
});
