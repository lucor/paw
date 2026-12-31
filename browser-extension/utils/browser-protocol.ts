// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

/**
 * Paw's TypeScript browser wire protocol follows the authoritative Go contract.
 */

import { iconPalette } from "./icon-palette.ts";

const vaultIcons = [
  "paw",
  "vault",
  "briefcase-business",
  "house",
  "archive",
  "shield",
  "folder",
  "key-round",
  "laptop",
] as const;

/**
 * SearchVault describes one browser-enabled vault and its current lock state.
 */
export type SearchVault = {
  id: string;
  name: string;
  icon: (typeof vaultIcons)[number];
  color: "none" | keyof typeof iconPalette;
  locked: boolean;
};

/**
 * MAX_REQUEST_SIZE defines the 4,096-byte limit for serialized outgoing
 * requests, measured as UTF-8.
 */
export const MAX_REQUEST_SIZE = 4096;
const MAX_RESPONSE_SIZE = 512 * 1024;
/**
 * MAX_LOGIN_RESULTS defines the maximum of 100 ordered login summaries in a
 * search response.
 */
export const MAX_LOGIN_RESULTS = 100;
/**
 * MAX_FAVICON_SIZE defines the maximum decoded favicon image payload in bytes:
 * 32 KiB.
 */
export const MAX_FAVICON_SIZE = 32 * 1024;

/**
 * ACTION_AUTHORIZE defines the authorization action in Paw's Go protocol.
 */
export const ACTION_AUTHORIZE = "session.authorize";
/**
 * ACTION_LOGIN_SEARCH defines the login search action in Paw's Go protocol.
 */
export const ACTION_LOGIN_SEARCH = "login.search";
/**
 * ACTION_LOGIN_GET defines the credential retrieval action in Paw's Go
 * protocol.
 */
export const ACTION_LOGIN_GET = "login.get";

// ACTION_LOGIN_NEW opens an unsaved draft in the chosen vault.
export const ACTION_LOGIN_NEW = "login.new";
// ACTION_LOGIN_VIEW opens the saved login without requesting credentials.
export const ACTION_LOGIN_VIEW = "login.view";
// ACTION_LOGIN_ADD_WEBSITE proposes an origin for explicit review in Paw.
export const ACTION_LOGIN_ADD_WEBSITE = "login.add_website";

// ACTION_VAULT_OPEN requests navigation in Paw without unlocking the vault.
export const ACTION_VAULT_OPEN = "vault.open";

/**
 * CREDENTIAL_FIELDS defines the credential names that login.get may return.
 */
export const CREDENTIAL_FIELDS = [
  "username",
  "password",
  "totp",
] as const;
/**
 * CredentialField names one credential supported by the browser protocol.
 */
export type CredentialField = (typeof CREDENTIAL_FIELDS)[number];

/**
 * PROTOCOL_ERROR_CODES defines the stable errors emitted by Paw's Go protocol.
 */
export const PROTOCOL_ERROR_CODES = [
  "invalid_request",
  "unsupported_action",
  "browser_integration_unavailable",
  "no_eligible_unlocked_vault",
  "authorization_denied",
  "authorization_cancelled",
  "authorization_timeout",
  "application_busy",
  "authorization_required",
  "request_timeout",
  "response_too_large",
  "login_unavailable",
  "vault_unavailable",
  "credential_unavailable",
  "origin_mismatch",
  "website_already_associated",
] as const;
/**
 * ProtocolErrorCode names one stable error emitted by the backend protocol.
 */
export type ProtocolErrorCode = (typeof PROTOCOL_ERROR_CODES)[number];

/**
 * AuthorizeRequest carries only the optional browser label for the consent dialog.
 */
export type AuthorizeRequest = {
  action: typeof ACTION_AUTHORIZE;
  params: {
    browser_name?: BrowserName;
  };
};

// DEFAULT_BROWSER_NAME labels requests where browser identification is unavailable.
export const DEFAULT_BROWSER_NAME = "Browser";

// CHROMIUM_BROWSER_NAME labels requests that identify only the Chromium family.
export const CHROMIUM_BROWSER_NAME = "Chromium-based browser";

// BROWSER_PRODUCT_NAMES lists the recognized products in client hint priority order.
export const BROWSER_PRODUCT_NAMES = [
  "Microsoft Edge",
  "Brave",
  "Google Chrome",
  "Firefox",
  "Ladybird",
] as const;

// BrowserName is a display label accepted by Paw's Go protocol.
export type BrowserName =
  | (typeof BROWSER_PRODUCT_NAMES)[number]
  | typeof CHROMIUM_BROWSER_NAME
  | typeof DEFAULT_BROWSER_NAME;

// isBrowserName checks the display labels accepted by Paw's Go protocol.
export function isBrowserName(value: unknown): value is BrowserName {
  return (
    BROWSER_PRODUCT_NAMES.some((name) => name === value) ||
    value === CHROMIUM_BROWSER_NAME ||
    value === DEFAULT_BROWSER_NAME
  );
}

/**
 * SearchRequest represents a search request with optional text and page URL
 * filters.
 */
export type SearchRequest = {
  action: typeof ACTION_LOGIN_SEARCH;
  params: {
    query?: string;
    vault_id?: string;
    url?: string;
  };
};

type LoginGetBase = {
  vault_id: string;
  item_id: string;
};

/**
 * CopyRequest represents a request to copy exactly one credential without a
 * URL parameter.
 */
export type CopyRequest = {
  action: typeof ACTION_LOGIN_GET;
  params: LoginGetBase & {
    mode: "copy";
    fields: [
      CredentialField,
    ];
  };
};

/**
 * FillRequest represents a request to fill one or more credentials for a
 * non-empty page URL.
 */
export type FillRequest = {
  action: typeof ACTION_LOGIN_GET;
  params: LoginGetBase & {
    mode: "fill";
    url: string;
    fields: [
      CredentialField,
      ...CredentialField[],
    ];
  };
};

/**
 * LoginGetRequest represents either supported login.get mode.
 */
export type LoginGetRequest = CopyRequest | FillRequest;

// LoginViewRequest identifies a login independently of any page or fill target.
export type LoginViewRequest = {
  action: typeof ACTION_LOGIN_VIEW;
  params: {
    vault_id: string;
    item_id: string;
  };
};

// LoginNewRequest supplies optional defaults without any credential fields.
export type LoginNewRequest = {
  action: typeof ACTION_LOGIN_NEW;
  params: {
    vault_id: string;
    title?: string;
    url?: string;
  };
};

// LoginAddWebsiteRequest carries only saved IDs and the current HTTPS origin.
export type LoginAddWebsiteRequest = {
  action: typeof ACTION_LOGIN_ADD_WEBSITE;
  params: LoginViewRequest["params"] & {
    url: string;
  };
};

// VaultOpenRequest identifies a vault in Paw's current catalog.
export type VaultOpenRequest = {
  action: typeof ACTION_VAULT_OPEN;
  params: {
    vault_id: string;
  };
};
/**
 * BrowserRequest represents any outgoing browser protocol request.
 */
export type BrowserRequest =
  AuthorizeRequest | SearchRequest | LoginGetRequest | NavigationRequest;

// NavigationRequest groups operations acknowledged by the same opened reply.
export type NavigationRequest =
  | LoginNewRequest
  | VaultOpenRequest
  | LoginViewRequest
  | LoginAddWebsiteRequest;

// Display favicon data as an image; never insert it as inline SVG or HTML.
/**
 * Favicon represents Base64 image data emitted by Go and returned with a login
 * summary.
 */
export type Favicon = {
  format: "png" | "svg";
  data: string;
};

/**
 * LoginSummary contains search display metadata, which may include usernames
 * and other sensitive text. It has no dedicated password or OTP value fields.
 * Explicit credential retrieval uses login.get.
 */
export type LoginSummary = {
  vault_id: string;
  item_id: string;
  title: string;
  subtitle?: string;
  urls: string[];
  matches_origin: boolean;
  has_totp: boolean;
  favicon?: Favicon;
};

/**
 * SearchResult contains browser-enabled vaults and unlocked login summaries.
 * Theme remains unrestricted because persisted settings do not guarantee a
 * fixed set of values.
 */
export type SearchResult = {
  vaults: SearchVault[];
  logins: LoginSummary[];
  theme: string;
  truncated: boolean;
};

/**
 * AuthorizationResponse represents a successful authorization response.
 */
export type AuthorizationResponse = {
  result: {
    authorized: true;
  };
};
/**
 * SearchResponse represents a successful search response.
 */
export type SearchResponse = {
  result: SearchResult;
};
/**
 * CredentialResult represents available non-empty credentials. The backend may
 * return only a subset of the fields requested.
 */
export type CredentialResult = Partial<Record<CredentialField, string>>;
/**
 * CredentialResponse represents credential values preserved exactly as
 * received.
 */
export type CredentialResponse = {
  result: CredentialResult;
};
/**
 * ProtocolErrorResponse represents a valid backend protocol error, distinct
 * from a malformed response.
 */
export type ProtocolErrorResponse = {
  error: {
    code: ProtocolErrorCode;
  };
};
/**
 * BrowserResponse represents any valid flattened backend response.
 */
export type BrowserResponse =
  | NavigationResponse
  | AuthorizationResponse
  | SearchResponse
  | CredentialResponse
  | ProtocolErrorResponse;

// NavigationResponse confirms navigation without returning credentials.
export type NavigationResponse = {
  result: {
    opened: true;
  };
};

/**
 * isObject reports whether a value is an ordinary data object, including one
 * without a prototype.
 */
export function isObject(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return false;
  }
  const prototype = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

/**
 * hasOnlyKeys reports whether an object contains only the allowed properties.
 */
function hasOnlyKeys(
  value: Record<string, unknown>,
  allowed: readonly string[],
): boolean {
  return Object.keys(value).every((key) => allowed.includes(key));
}

/**
 * isStringArray reports whether a string array contains no sparse entries.
 */
function isStringArray(value: unknown): value is string[] {
  if (!Array.isArray(value)) {
    return false;
  }
  for (let index = 0; index < value.length; index += 1) {
    if (!(index in value) || typeof value[index] !== "string") {
      return false;
    }
  }
  return true;
}

/**
 * isCredentialField reports whether a wire field name is a supported
 * credential.
 */
export function isCredentialField(value: unknown): value is CredentialField {
  return (
    typeof value === "string" &&
    CREDENTIAL_FIELDS.some((field) => field === value)
  );
}

/**
 * decodeBase64Size returns the decoded byte count for canonical padded
 * Base64.
 */
function decodeBase64Size(value: string): number | undefined {
  // Round-tripping rejects alternate spellings that atob accepts, such as
  // whitespace or missing padding, while preserving Go's canonical encoding.
  try {
    const decoded = atob(value);
    if (btoa(decoded) !== value) {
      return undefined;
    }
    return decoded.length;
  } catch {
    return undefined;
  }
}

/**
 * validFavicon validates the image format, canonical Base64, and decoded byte
 * limit.
 */
function validFavicon(value: unknown): value is Favicon {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "format",
      "data",
    ])
  ) {
    return false;
  }
  if (
    (value.format !== "png" && value.format !== "svg") ||
    typeof value.data !== "string"
  ) {
    return false;
  }
  const size = decodeBase64Size(value.data);
  return size !== undefined && size > 0 && size <= MAX_FAVICON_SIZE;
}

/**
 * validLoginSummary validates the allowed search summary fields and their
 * types. It rejects extra fields and permits sensitive text in display metadata.
 */
function validLoginSummary(value: unknown): value is LoginSummary {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "vault_id",
      "item_id",
      "title",
      "subtitle",
      "urls",
      "matches_origin",
      "has_totp",
      "favicon",
    ])
  ) {
    return false;
  }
  if (
    typeof value.vault_id !== "string" ||
    typeof value.item_id !== "string" ||
    typeof value.title !== "string" ||
    ("subtitle" in value && typeof value.subtitle !== "string") ||
    !isStringArray(value.urls) ||
    typeof value.matches_origin !== "boolean" ||
    typeof value.has_totp !== "boolean" ||
    ("favicon" in value && !validFavicon(value.favicon))
  ) {
    return false;
  }
  return true;
}

/**
 * isSearchResult validates a flattened search result and its protocol limits.
 */
export function isSearchResult(value: unknown): value is SearchResult {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "vaults",
      "logins",
      "theme",
      "truncated",
    ])
  ) {
    return false;
  }
  if (!Array.isArray(value.vaults)) return false;
  const lockStates = new Map<string, boolean>();
  for (const vault of value.vaults) {
    if (
      !isObject(vault) ||
      !hasOnlyKeys(vault, [
        "id",
        "name",
        "icon",
        "color",
        "locked",
      ]) ||
      typeof vault.id !== "string" ||
      !vault.id ||
      lockStates.has(vault.id) ||
      typeof vault.name !== "string" ||
      !vault.name ||
      !vaultIcons.some((icon) => icon === vault.icon) ||
      typeof vault.color !== "string" ||
      (vault.color !== "none" && !Object.hasOwn(iconPalette, vault.color)) ||
      typeof vault.locked !== "boolean"
    )
      return false;
    lockStates.set(vault.id, vault.locked);
  }
  return (
    Array.isArray(value.logins) &&
    value.logins.length <= MAX_LOGIN_RESULTS &&
    isDenseLoginSummaryArray(value.logins, lockStates) &&
    typeof value.theme === "string" &&
    typeof value.truncated === "boolean" &&
    new TextEncoder().encode(
      JSON.stringify({
        result: value,
      }),
    ).length <= MAX_RESPONSE_SIZE
  );
}

/**
 * isDenseLoginSummaryArray reports whether each array slot contains a valid
 * summary belonging to an unlocked vault.
 */
function isDenseLoginSummaryArray(
  value: unknown[],
  lockStates: ReadonlyMap<string, boolean>,
): value is LoginSummary[] {
  for (let index = 0; index < value.length; index += 1) {
    const login = value[index];
    if (
      !(index in value) ||
      !validLoginSummary(login) ||
      lockStates.get(login.vault_id) !== false
    ) {
      return false;
    }
  }
  return true;
}

/**
 * validProtocolError accepts only a known stable error code in an exact error
 * envelope.
 */
function validProtocolError(value: unknown): value is ProtocolErrorResponse {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "error",
    ]) ||
    !isObject(value.error)
  ) {
    return false;
  }
  const error = value.error;
  return (
    hasOnlyKeys(error, [
      "code",
    ]) &&
    typeof error.code === "string" &&
    PROTOCOL_ERROR_CODES.some((code) => code === error.code)
  );
}

/**
 * validateRequest validates a request shape without duplicating domain rules
 * owned by Go.
 */
export function validateRequest(value: unknown): value is BrowserRequest {
  // Go remains authoritative for domain-specific browser protocol rules.
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "action",
      "params",
    ]) ||
    !isObject(value.params)
  ) {
    return false;
  }
  if (value.action === ACTION_AUTHORIZE) {
    return (
      hasOnlyKeys(value.params, [
        "browser_name",
      ]) &&
      (!("browser_name" in value.params) ||
        isBrowserName(value.params.browser_name))
    );
  }
  if (
    value.action === ACTION_LOGIN_VIEW ||
    value.action === ACTION_LOGIN_NEW ||
    value.action === ACTION_LOGIN_ADD_WEBSITE
  ) {
    const keys = [
      "vault_id",
    ];
    const creating = value.action === ACTION_LOGIN_NEW;
    if (creating) {
      keys.push("title");
      if (
        "title" in value.params &&
        (typeof value.params.title !== "string" || !value.params.title.trim())
      )
        return false;
    } else {
      keys.push("item_id");
      if (typeof value.params.item_id !== "string" || !value.params.item_id)
        return false;
    }
    if (
      value.action === ACTION_LOGIN_ADD_WEBSITE ||
      (creating && "url" in value.params)
    ) {
      keys.push("url");
      const url = value.params.url;
      // URL parsing alone would discard empty suffixes and normalize paths.
      if (
        typeof url !== "string" ||
        !/^https:\/\/[^\s/?#@\\%]+$/i.test(url) ||
        url.endsWith(":") ||
        !URL.canParse(url)
      )
        return false;
    }
    return (
      hasOnlyKeys(value.params, keys) &&
      typeof value.params.vault_id === "string" &&
      value.params.vault_id.length > 0
    );
  }
  if (value.action === ACTION_VAULT_OPEN) {
    return (
      hasOnlyKeys(value.params, [
        "vault_id",
      ]) &&
      typeof value.params.vault_id === "string" &&
      value.params.vault_id.length > 0
    );
  }
  if (value.action === ACTION_LOGIN_SEARCH) {
    return (
      hasOnlyKeys(value.params, [
        "query",
        "vault_id",
        "url",
      ]) &&
      (!("vault_id" in value.params) ||
        (typeof value.params.vault_id === "string" &&
          value.params.vault_id.length > 0)) &&
      (!("query" in value.params) || typeof value.params.query === "string") &&
      (!("url" in value.params) || typeof value.params.url === "string")
    );
  }
  if (
    value.action !== ACTION_LOGIN_GET ||
    !hasOnlyKeys(value.params, [
      "vault_id",
      "item_id",
      "mode",
      "url",
      "fields",
    ])
  ) {
    return false;
  }
  const params = value.params;
  if (
    typeof params.vault_id !== "string" ||
    params.vault_id.length === 0 ||
    typeof params.item_id !== "string" ||
    params.item_id.length === 0 ||
    !Array.isArray(params.fields) ||
    params.fields.length === 0
  ) {
    return false;
  }
  const seenFields = new Set<CredentialField>();
  for (let index = 0; index < params.fields.length; index += 1) {
    const field = params.fields[index];
    if (
      !(index in params.fields) ||
      !isCredentialField(field) ||
      seenFields.has(field)
    ) {
      return false;
    }
    seenFields.add(field);
  }
  if (params.mode === "copy") {
    // Copy requests must omit the URL property entirely.
    return params.fields.length === 1 && !("url" in params);
  }
  return (
    params.mode === "fill" &&
    typeof params.url === "string" &&
    params.url.length > 0
  );
}

/**
 * validateOutgoingRequest validates request shape and serialized UTF-8 bytes
 * before Native Messaging.
 */
export function validateOutgoingRequest(
  value: unknown,
): value is BrowserRequest {
  if (!validateRequest(value)) {
    return false;
  }
  const encoded = JSON.stringify(value);
  return new TextEncoder().encode(encoded).byteLength <= MAX_REQUEST_SIZE;
}

/**
 * decodeResponse decodes the flattened Go response against its originating
 * request. It returns valid protocol errors unchanged and throws for malformed
 * envelopes. Credential values are copied unchanged, and successful login.get
 * responses may be partial.
 */
export function decodeResponse(
  request: BrowserRequest,
  value: unknown,
): BrowserResponse {
  if (validProtocolError(value)) {
    return value;
  }
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "result",
    ]) ||
    !isObject(value.result)
  ) {
    throw new Error("invalid browser response");
  }

  const result = value.result;
  if (request.action === ACTION_AUTHORIZE) {
    if (
      hasOnlyKeys(result, [
        "authorized",
      ]) &&
      result.authorized === true
    ) {
      return {
        result: {
          authorized: true,
        },
      };
    }
  } else if (
    request.action === ACTION_VAULT_OPEN ||
    request.action === ACTION_LOGIN_NEW ||
    request.action === ACTION_LOGIN_VIEW ||
    request.action === ACTION_LOGIN_ADD_WEBSITE
  ) {
    if (
      hasOnlyKeys(result, [
        "opened",
      ]) &&
      result.opened === true
    ) {
      return {
        result: {
          opened: true,
        },
      };
    }
  } else if (request.action === ACTION_LOGIN_SEARCH) {
    if (
      isSearchResult(result) &&
      (!request.params.vault_id ||
        result.logins.every(
          (login) => login.vault_id === request.params.vault_id,
        ))
    ) {
      return {
        result,
      };
    }
  } else if (request.action === ACTION_LOGIN_GET) {
    const credentials: CredentialResult = {};
    let credentialCount = 0;
    for (const [field, credential] of Object.entries(result)) {
      if (
        !isCredentialField(field) ||
        !request.params.fields.includes(field) ||
        typeof credential !== "string" ||
        credential.length === 0
      ) {
        throw new Error("invalid browser response");
      }
      credentials[field] = credential;
      credentialCount += 1;
    }
    if (credentialCount > 0) {
      return {
        result: credentials,
      };
    }
  }
  throw new Error("invalid browser response");
}
