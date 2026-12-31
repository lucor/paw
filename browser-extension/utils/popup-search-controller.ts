// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import type { SearchOutcome } from "./session.ts";

const SEARCH_DEBOUNCE_MS = 250;

/**
 * PopupSearchController keeps popup searches serialized and latest-only.
 */
export class PopupSearchController {
  private active = false;
  private lifecycle = 0;
  private revision = 0;
  private query = "";
  private vaultID = "";
  private ready = false;
  private inFlight = false;
  private debounceTimer: ReturnType<typeof setTimeout> | undefined;

  constructor(
    private readonly search: (
      query: string,
      vaultID: string,
    ) => Promise<SearchOutcome>,
    private readonly onSearching: (query: string) => void,
    private readonly onOutcome: (
      outcome: SearchOutcome,
      currentQuery: boolean,
    ) => void,
    private readonly onCommunicationFailure: () => void,
  ) {}

  /**
   * enter starts an immediate empty-query search for a new authorized view.
   */
  enter(): void {
    this.leave();
    this.active = true;
    this.lifecycle += 1;
    this.revision += 1;
    this.query = "";
    this.ready = true;
    this.pump();
  }

  /**
   * setQuery schedules the latest text query after the debounce interval.
   */
  setQuery(query: string): void {
    if (!this.active) {
      return;
    }
    this.revision += 1;
    this.query = query;
    this.ready = false;
    this.clearDebounce();
    this.onSearching(query);
    this.debounceTimer = setTimeout(() => {
      this.debounceTimer = undefined;
      this.ready = true;
      this.pump();
    }, SEARCH_DEBOUNCE_MS);
  }

  /**
   * selectedVault returns the popup's filter or an empty string for all vaults.
   */
  get selectedVault(): string {
    return this.vaultID;
  }

  /**
   * selectVault immediately searches the chosen vault with the latest query.
   */
  selectVault(id: string): void {
    if (!this.active) return;
    this.vaultID = id;
    this.retry();
  }

  /**
   * retry sends the current query immediately without waiting for debounce.
   */
  retry(): void {
    if (!this.active) {
      return;
    }
    this.revision += 1;
    this.ready = true;
    this.clearDebounce();
    this.pump();
  }

  /**
   * leave invalidates rendering and cancels pending debounce work.
   */
  leave(): void {
    this.active = false;
    this.lifecycle += 1;
    this.revision += 1;
    this.query = "";
    this.vaultID = "";
    this.ready = false;
    this.clearDebounce();
  }

  private clearDebounce(): void {
    if (this.debounceTimer !== undefined) {
      clearTimeout(this.debounceTimer);
      this.debounceTimer = undefined;
    }
  }

  private pump(): void {
    if (!this.active || !this.ready || this.inFlight) {
      return;
    }
    this.ready = false;
    this.inFlight = true;
    const lifecycle = this.lifecycle;
    const revision = this.revision;
    const query = this.query;
    this.onSearching(query);
    void this.search(query, this.vaultID).then(
      (outcome) => {
        this.finishRequest(lifecycle, revision, outcome);
      },
      () => {
        this.finishCommunicationFailure(lifecycle);
      },
    );
  }

  // finishRequest keeps a filter while its vault remains available and unlocked.
  private finishRequest(
    lifecycle: number,
    revision: number,
    outcome: SearchOutcome,
  ): void {
    this.inFlight = false;
    if (this.active && lifecycle === this.lifecycle) {
      const currentQuery = revision === this.revision;
      if (currentQuery && outcome.kind === "success" && this.vaultID) {
        const vaults = outcome.result.vaults;
        if (
          !vaults.some((vault) => vault.id === this.vaultID && !vault.locked)
        ) {
          this.selectVault("");
          return;
        }
      }
      // Session loss belongs to the current popup lifecycle even if its query
      // became obsolete while the background request was pending.
      if (
        outcome.kind === "unavailable" ||
        outcome.kind === "superseded" ||
        currentQuery
      ) {
        this.onOutcome(outcome, currentQuery);
      }
    }
    this.pump();
  }

  private finishCommunicationFailure(lifecycle: number): void {
    this.inFlight = false;
    if (this.active && lifecycle === this.lifecycle) {
      this.onCommunicationFailure();
    }
    this.pump();
  }
}
