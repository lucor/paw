// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(fileURLToPath(import.meta.url));
const extensionRoot = join(root, "..");
const expectedChromeID = "ohjpkogjiflbfojapbclppikjgdianon";
const expectedFirefoxID = "paw-firefox@lucor.dev";
const packageJSON = JSON.parse(
  readFileSync(join(extensionRoot, "package.json"), "utf8"),
);
const forbiddenFields = [
  "optional_permissions",
  "host_permissions",
  "optional_host_permissions",
  "content_scripts",
  "service_worker",
  "web_accessible_resources",
  "content_security_policy",
];

function readManifest(browser) {
  const path = join(
    extensionRoot,
    ".output",
    `${browser}-mv3`,
    "manifest.json",
  );
  return JSON.parse(readFileSync(path, "utf8"));
}

// verifyCommonManifest checks production commands, permissions, assets and license notices.
function verifyCommonManifest(browser, manifest) {
  assert.equal(manifest.manifest_version, 3);
  assert.equal(manifest.name, "Paw");
  assert.equal(manifest.version, packageJSON.version);
  assert.equal(manifest.description, packageJSON.description);
  assert.equal(manifest.action.default_popup, "popup.html");
  assert.deepEqual(manifest.commands, {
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
  });
  assert.equal(Object.hasOwn(manifest.action, "default_icon"), false);
  assert.deepEqual(manifest.permissions, [
    "nativeMessaging",
    "activeTab",
    "scripting",
    "clipboardWrite",
  ]);

  const popupPath = join(
    extensionRoot,
    ".output",
    `${browser}-mv3`,
    manifest.action.default_popup,
  );
  assert.ok(existsSync(popupPath), `${browser} popup entrypoint is missing`);

  for (const file of [
    "LICENSE",
    "LICENSE-EXCEPTION",
  ]) {
    assert.deepEqual(
      readFileSync(join(extensionRoot, ".output", `${browser}-mv3`, file)),
      readFileSync(join(extensionRoot, "..", file)),
      `${browser} must include the complete ${file}`,
    );
  }

  for (const field of forbiddenFields) {
    assert.equal(
      Object.hasOwn(manifest, field),
      false,
      `${browser} manifest has ${field}`,
    );
  }

  for (const size of [
    16,
    32,
    48,
    128,
  ]) {
    const iconPath = manifest.icons[size];
    assert.equal(
      iconPath,
      `icons/${size}.png`,
      `${browser} discovered ${size}px icon`,
    );

    const icon = readFileSync(
      join(extensionRoot, ".output", `${browser}-mv3`, iconPath),
    );
    assert.equal(
      icon.readUInt32BE(16),
      size,
      `${browser} ${size}px icon width`,
    );
    assert.equal(
      icon.readUInt32BE(20),
      size,
      `${browser} ${size}px icon height`,
    );
  }
}

const chromeManifest = readManifest("chrome");
verifyCommonManifest("chrome", chromeManifest);
assert.deepEqual(chromeManifest.background, {
  service_worker: "background.js",
});
assert.ok(
  existsSync(
    join(
      extensionRoot,
      ".output",
      "chrome-mv3",
      chromeManifest.background.service_worker,
    ),
  ),
  "Chrome background service worker is missing",
);
assert.equal(Object.hasOwn(chromeManifest, "browser_specific_settings"), false);
assert.equal(typeof chromeManifest.key, "string");

const publicKeyDER = Buffer.from(chromeManifest.key, "base64");
const publicKeyHash = createHash("sha256").update(publicKeyDER).digest();
const extensionID = Array.from(publicKeyHash.subarray(0, 16), (byte) => {
  const high = String.fromCharCode("a".charCodeAt(0) + (byte >> 4));
  const low = String.fromCharCode("a".charCodeAt(0) + (byte & 0x0f));
  return high + low;
}).join("");
assert.equal(extensionID, expectedChromeID);

const firefoxManifest = readManifest("firefox");
verifyCommonManifest("firefox", firefoxManifest);
assert.deepEqual(firefoxManifest.background, {
  scripts: [
    "background.js",
  ],
});
for (const script of firefoxManifest.background.scripts) {
  assert.ok(
    existsSync(join(extensionRoot, ".output", "firefox-mv3", script)),
    `Firefox background script ${script} is missing`,
  );
}
assert.equal(Object.hasOwn(firefoxManifest, "key"), false);
assert.equal(
  firefoxManifest.browser_specific_settings.gecko.id,
  expectedFirefoxID,
);
assert.deepEqual(
  firefoxManifest.browser_specific_settings.gecko.data_collection_permissions
    .required,
  [
    "none",
  ],
);

console.log("Production manifests and browser identifiers are valid.");
