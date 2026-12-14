// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

/** TypeScript representation of Paw's browser wire protocol; Go is authoritative. */

/** Maximum serialized outgoing request size, measured in UTF-8 bytes. */
export const MAX_REQUEST_SIZE = 4096;
/** Maximum number of ordered login summaries in a search response. */
export const MAX_LOGIN_RESULTS = 100;
/** Maximum decoded favicon image payload size, measured in bytes. */
export const MAX_FAVICON_SIZE = 32 * 1024;

/** Authorization action defined by Paw's Go browser protocol. */
export const ACTION_AUTHORIZE = "session.authorize";
/** Search action defined by Paw's Go browser protocol. */
export const ACTION_LOGIN_SEARCH = "login.search";
/** Credential retrieval action defined by Paw's Go browser protocol. */
export const ACTION_LOGIN_GET = "login.get";

/** Credential fields that login.get may return. */
export const CREDENTIAL_FIELDS = [
  "username",
  "password",
  "totp",
] as const;
/** A credential field supported by the browser protocol. */
export type CredentialField = (typeof CREDENTIAL_FIELDS)[number];

/** Stable error codes defined by Paw's Go browser protocol. */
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
  "credential_unavailable",
  "origin_mismatch",
] as const;
/** A stable backend protocol error code. */
export type ProtocolErrorCode = (typeof PROTOCOL_ERROR_CODES)[number];

/** An authorization request with no parameters. */
export type AuthorizeRequest = {
  action: typeof ACTION_AUTHORIZE;
  params: Record<string, never>;
};

/** A search request with optional text and page URL filters. */
export type SearchRequest = {
  action: typeof ACTION_LOGIN_SEARCH;
  params: {
    query?: string;
    url?: string;
  };
};

type LoginGetBase = {
  vault_id: string;
  item_id: string;
};

/** A request to copy exactly one credential without a URL parameter. */
export type CopyRequest = {
  action: typeof ACTION_LOGIN_GET;
  params: LoginGetBase & {
    mode: "copy";
    fields: [
      CredentialField,
    ];
  };
};

/** A request to fill one or more credentials for a non-empty page URL. */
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

/** Either supported login.get mode. */
export type LoginGetRequest = CopyRequest | FillRequest;
/** Any outgoing browser protocol request. */
export type BrowserRequest = AuthorizeRequest | SearchRequest | LoginGetRequest;

/** A Base64 favicon emitted by Go; display it as an image, never inline SVG or HTML. */
export type Favicon = {
  format: "png" | "svg";
  data: string;
};

/** Credential-free login summary returned by search. */
export type LoginSummary = {
  vault_id: string;
  item_id: string;
  vault_name: string;
  title: string;
  subtitle?: string;
  urls: string[];
  matches_origin: boolean;
  favicon?: Favicon;
};

/**
 * Flattened search fields emitted by Go. Theme remains unrestricted because
 * persisted settings do not guarantee a fixed set of values.
 */
export type SearchResult = {
  logins: LoginSummary[];
  has_locked_vaults: boolean;
  theme: string;
  truncated: boolean;
};

/** Successful authorization response. */
export type AuthorizationResponse = {
  result: {
    authorized: true;
  };
};
/** Successful search response. */
export type SearchResponse = {
  result: SearchResult;
};
/** Available non-empty credentials; the backend may return only a subset of requested fields. */
export type CredentialResult = Partial<Record<CredentialField, string>>;
/** Successful credential response with values preserved exactly as received. */
export type CredentialResponse = {
  result: CredentialResult;
};
/** A valid backend protocol error, distinct from a malformed response. */
export type ProtocolErrorResponse = {
  error: {
    code: ProtocolErrorCode;
  };
};
/** Any valid flattened backend response. */
export type BrowserResponse =
  | AuthorizationResponse
  | SearchResponse
  | CredentialResponse
  | ProtocolErrorResponse;

/** Accepts ordinary data objects, including objects without a prototype. */
function isObject(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return false;
  }
  const prototype = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

/** Rejects properties outside the wire shape defined by Go. */
function hasOnlyKeys(
  value: Record<string, unknown>,
  allowed: readonly string[],
): boolean {
  return Object.keys(value).every((key) => allowed.includes(key));
}

/** Checks string arrays without accepting sparse entries. */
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

/** Checks whether a wire field name is one of the supported credentials. */
function isCredentialField(value: unknown): value is CredentialField {
  return (
    typeof value === "string" &&
    CREDENTIAL_FIELDS.some((field) => field === value)
  );
}

/**
 * Requires Go's canonical padded Base64: the round trip rejects alternate
 * spellings that atob accepts, such as whitespace or missing padding.
 */
function decodeBase64Size(value: string): number | undefined {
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

/** Validates the emitted favicon format, canonical Base64, and decoded byte limit. */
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

/** Checks every summary field while ensuring search never returns credentials. */
function validLoginSummary(value: unknown): value is LoginSummary {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "vault_id",
      "item_id",
      "vault_name",
      "title",
      "subtitle",
      "urls",
      "matches_origin",
      "favicon",
    ])
  ) {
    return false;
  }
  if (
    typeof value.vault_id !== "string" ||
    typeof value.item_id !== "string" ||
    typeof value.vault_name !== "string" ||
    typeof value.title !== "string" ||
    ("subtitle" in value && typeof value.subtitle !== "string") ||
    !isStringArray(value.urls) ||
    typeof value.matches_origin !== "boolean" ||
    ("favicon" in value && !validFavicon(value.favicon))
  ) {
    return false;
  }
  return true;
}

/** Validates a complete flattened search result and its login count limit. */
function validSearchResult(value: unknown): value is SearchResult {
  if (
    !isObject(value) ||
    !hasOnlyKeys(value, [
      "logins",
      "has_locked_vaults",
      "theme",
      "truncated",
    ])
  ) {
    return false;
  }
  return (
    Array.isArray(value.logins) &&
    value.logins.length <= MAX_LOGIN_RESULTS &&
    isDenseLoginSummaryArray(value.logins) &&
    typeof value.has_locked_vaults === "boolean" &&
    typeof value.theme === "string" &&
    typeof value.truncated === "boolean"
  );
}

/** Rejects holes in the login array before validating each summary. */
function isDenseLoginSummaryArray(value: unknown[]): value is LoginSummary[] {
  for (let index = 0; index < value.length; index += 1) {
    if (!(index in value) || !validLoginSummary(value[index])) {
      return false;
    }
  }
  return true;
}

/** Accepts only known stable error codes in an exact error envelope. */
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

/** Validates a request shape without duplicating domain rules owned by Go. */
export function validateRequest(value: unknown): value is BrowserRequest {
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
    return Object.keys(value.params).length === 0;
  }
  if (value.action === ACTION_LOGIN_SEARCH) {
    return (
      hasOnlyKeys(value.params, [
        "query",
        "url",
      ]) &&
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
    // Go treats an empty URL as omitted; the frontend requires copy to omit the property entirely.
    return params.fields.length === 1 && !("url" in params);
  }
  return (
    params.mode === "fill" &&
    typeof params.url === "string" &&
    params.url.length > 0
  );
}

/** Validates request shape and serialized UTF-8 bytes before Native Messaging. */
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
 * Decodes the flattened Go response against its originating request. Known
 * protocol errors are valid responses; malformed envelopes throw. Credential
 * values are copied unchanged, and successful get results may be partial.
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
  } else if (request.action === ACTION_LOGIN_SEARCH) {
    if (validSearchResult(result)) {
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
