// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { execFileSync } from "node:child_process";

function command(program: string, args: string[]): string {
  return execFileSync(program, args, {
    encoding: "utf8",
    stdio: [
      "ignore",
      "pipe",
      "pipe",
    ],
    timeout: 5_000,
  });
}

function pawWindow(): string {
  const window = process.env.PAW_WINDOW_ID;
  if (!window) {
    throw new Error("Paw window ID is unavailable");
  }
  return window;
}

/** hidePaw hides the window so Connect must bring it back. */
export function hidePaw(): void {
  command("xdotool", [
    "windowunmap",
    "--sync",
    pawWindow(),
  ]);
}

/** pawHasFocus reports whether Paw receives keyboard input on the virtual desktop. */
export function pawHasFocus(): boolean {
  const focused = command("xdotool", [
    "getwindowfocus",
    "-f",
  ]);
  return focused.trim() === pawWindow();
}

/**
 * lockActiveVault chooses the last action in Paw's vault menu.
 */
export function lockActiveVault(): void {
  command("xdotool", [
    "mousemove",
    "--window",
    pawWindow(),
    "378",
    "52",
    "click",
    "1",
    "key",
    "Up",
    "Return",
  ]);
}

// clickLoginHeader activates Save or Back in Paw's fixed desktop header.
export function clickLoginHeader(action: "Save" | "Back"): void {
  command("xdotool", [
    "windowraise",
    pawWindow(),
    "windowfocus",
    "--sync",
    pawWindow(),
    "mousemove",
    "--window",
    pawWindow(),
    action === "Save" ? "365" : "22",
    "52",
    "click",
    "1",
  ]);
}

/** unlockSyntheticVault enters the synthetic password through Paw's real unlock screen. */
export function unlockSyntheticVault(password: string): void {
  // Paw starts with More focused, so one Tab moves to the password entry.
  command("xdotool", [
    "key",
    "Tab",
  ]);
  command("xdotool", [
    "type",
    "--clearmodifiers",
    "--delay",
    "25",
    password,
  ]);
  command("xdotool", [
    "key",
    "Return",
  ]);
}

/** activateAuthorizationButton selects the named confirmation control by its focus order. */
export function activateAuthorizationButton(label: "Allow" | "Deny"): void {
  // Fyne orders the dialog controls Deny, then Allow; Space activates a focused button.
  const tabs = label === "Allow" ? 2 : 1;
  for (let index = 0; index < tabs; index += 1) {
    command("xdotool", [
      "key",
      "Tab",
    ]);
  }
  command("xdotool", [
    "key",
    "space",
  ]);
}
