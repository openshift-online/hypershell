import { SDKAPIError } from "@openshift-online/hypershell-sdk";

/*
 * JSON transport for the platform policy endpoints the generated SDK does not
 * model (evaluate, findings, the settings singleton, and a gateway's effective
 * policies) and for the platform service account endpoints. It uses the same
 * correlated, trace-propagating fetch as the SDK client and raises the SDK's
 * error type so adapters map failures identically.
 */

export type PolicyRequestMethod = "DELETE" | "GET" | "PATCH" | "POST";

export interface PolicyRequestOptions {
  body?: unknown;
  signal?: AbortSignal;
}

/** A successful response: the HTTP status and the parsed JSON body. */
export interface PolicyTransportResponse {
  /** `undefined` for `204 No Content`. */
  body: unknown;
  status: number;
}

export interface PolicyTransport {
  request(
    method: PolicyRequestMethod,
    path: string,
    options?: PolicyRequestOptions,
  ): Promise<unknown>;
  /**
   * Like `request`, and also returns the status, for endpoints whose success
   * codes carry meaning (for example `200` applied and `202` accepted).
   * `createPolicyTransport` always provides it; test fakes may omit it.
   */
  requestWithStatus?(
    method: PolicyRequestMethod,
    path: string,
    options?: PolicyRequestOptions,
  ): Promise<PolicyTransportResponse>;
}

export type PolicyTransportFactory = (correlationId: string) => PolicyTransport;

function text(value: unknown, fallback: string): string {
  return typeof value === "string" ? value : fallback;
}

/**
 * The SDK error type with the parsed error body kept, so an adapter can read
 * error fields beyond `code` and `reason` (for example the `gateway_ids` and
 * `hidden_count` of a `409` refusal).
 */
export class PolicyTransportError extends SDKAPIError {
  readonly body: Readonly<Record<string, unknown>>;
  /** The raw `Retry-After` header, for example of a `429` (WEB-REPO-07). */
  readonly retryAfter?: string;

  constructor(
    error: ConstructorParameters<typeof SDKAPIError>[0],
    body: Readonly<Record<string, unknown>>,
    retryAfter?: string,
  ) {
    super(error);
    this.body = body;
    if (retryAfter !== undefined) {
      this.retryAfter = retryAfter;
    }
  }
}

async function apiError(response: Response): Promise<PolicyTransportError> {
  let body: Record<string, unknown> = {};
  try {
    const parsed: unknown = await response.json();
    if (typeof parsed === "object" && parsed !== null) {
      body = parsed as Record<string, unknown>;
    }
  } catch {
    // A non-JSON error body still maps by status code.
  }
  return new PolicyTransportError(
    {
      code: text(body.code, "unknown_error"),
      href: text(body.href, ""),
      id: text(body.id, ""),
      kind: text(body.kind, "Error"),
      operation_id: text(body.operation_id, ""),
      reason: text(body.reason, `HTTP ${String(response.status)}`),
      status_code: response.status,
    },
    body,
    response.headers.get("Retry-After") ?? undefined,
  );
}

export function createPolicyTransport(
  fetchImplementation: typeof globalThis.fetch,
): Required<PolicyTransport> {
  async function requestWithStatus(
    method: PolicyRequestMethod,
    path: string,
    options: PolicyRequestOptions = {},
  ): Promise<PolicyTransportResponse> {
    const headers: Record<string, string> = {};
    if (options.body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    const response = await fetchImplementation(path, {
      body:
        options.body === undefined ? undefined : JSON.stringify(options.body),
      credentials: "same-origin",
      headers,
      method,
      signal: options.signal,
    });
    if (!response.ok) {
      throw await apiError(response);
    }
    if (response.status === 204) {
      return { body: undefined, status: response.status };
    }
    return {
      body: (await response.json()) as unknown,
      status: response.status,
    };
  }

  return {
    async request(method, path, options) {
      return (await requestWithStatus(method, path, options)).body;
    },
    requestWithStatus,
  };
}
