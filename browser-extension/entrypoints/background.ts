// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { browser } from "wxt/browser";
import { defineBackground } from "wxt/utils/define-background";
import { Autofill } from "../utils/autofill.ts";
import { identifyBrowser } from "../utils/browser-name.ts";
import { NativeMessagingClient } from "../utils/native-messaging.ts";
import { createNavigationHandler } from "../utils/navigation.ts";
import { AuthorizationSession } from "../utils/session.ts";
import { createSessionMessageHandler } from "../utils/session-messages.ts";

// defineBackground shares one authorized session across popup and browser commands.
export default defineBackground(() => {
  const session = new AuthorizationSession(
    () => new NativeMessagingClient(browser.runtime.connectNative("paw")),
    identifyBrowser(browser.runtime, navigator),
    () => browser.runtime.sendMessage("session.disconnected"),
  );
  const handleMessage = createSessionMessageHandler(
    session,
    browser.runtime.id,
    browser.runtime.getURL("/popup.html"),
  );
  browser.runtime.onMessage.addListener(handleMessage);
  // autofill rejects overlapping requests from either entry point.
  const autofill = new Autofill(browser, session);
  browser.runtime.onMessage.addListener(autofill.onMessage);
  browser.commands.onCommand.addListener(autofill.onCommand);
  browser.commands.onCommand.addListener(
    createNavigationHandler(browser, session),
  );
});
