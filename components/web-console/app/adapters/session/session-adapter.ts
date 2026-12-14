/**
 * Host-owned adapter for the BFF browser session resource (`/auth/session`).
 *
 * This exposes only display identity and re-authentication state; it never
 * carries access, refresh, or ID tokens, which remain server-side per
 * WEB-AUTH-01/03. In no-auth mode the endpoint is absent and answers 404, which
 * is the no-auth session. Another non-OK response is an unauthenticated
 * session, with one exception: HTTP 503 (`session_store_unavailable`,
 * SEC-OIDC-16) means the BFF session store is down, so the session state is
 * unknown rather than absent, and the result carries `unavailable` so callers
 * show a retryable state instead of starting a new sign-in. A request that
 * fails before any response rejects, so the session query reports an error and
 * callers render the reader as signed out.
 */
export interface BrowserSessionUser {
  email?: string;
  name?: string;
  preferredUsername?: string;
  sub?: string;
}

export interface BrowserSession {
  authenticated: boolean;
  /** True when the BFF exposes `/auth/session` (OIDC mode). */
  authEnabled: boolean;
  expiresAt?: number;
  roles: string[];
  user?: BrowserSessionUser;
  /**
   * Present when the BFF session store is unavailable (SEC-OIDC-16). The
   * session state is unknown: callers must not treat it as signed out or
   * navigate to `/auth/login`, and should retry after `retryAfterSeconds`.
   */
  unavailable?: SessionUnavailable;
}

export interface SessionUnavailable {
  retryAfterSeconds: number;
}

export interface SessionGateway {
  getSession(signal?: AbortSignal): Promise<BrowserSession>;
}

const noAuthSession: BrowserSession = {
  authenticated: false,
  authEnabled: false,
  roles: [],
};

const unauthenticatedSession: BrowserSession = {
  authenticated: false,
  authEnabled: true,
  roles: [],
};

/** Retry delay used when `Retry-After` is absent or not delta-seconds. */
export const defaultSessionRetryAfterSeconds = 5;
const maxSessionRetryAfterSeconds = 60;

function retryAfterSeconds(header: string | null): number {
  const trimmed = header?.trim() ?? "";
  if (!/^\d+$/.test(trimmed)) {
    return defaultSessionRetryAfterSeconds;
  }
  const seconds = Number.parseInt(trimmed, 10);
  return Math.min(Math.max(seconds, 1), maxSessionRetryAfterSeconds);
}

function unavailableSession(response: Response): BrowserSession {
  return {
    authenticated: false,
    authEnabled: true,
    roles: [],
    unavailable: {
      retryAfterSeconds: retryAfterSeconds(response.headers.get("retry-after")),
    },
  };
}

function optionalString(value: unknown): string | undefined {
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

function toBrowserSession(body: unknown): BrowserSession {
  if (
    typeof body !== "object" ||
    body === null ||
    (body as { authenticated?: unknown }).authenticated !== true
  ) {
    return unauthenticatedSession;
  }
  const record = body as {
    expires_at?: unknown;
    roles?: unknown;
    user?: unknown;
  };
  const rawUser =
    typeof record.user === "object" && record.user !== null
      ? (record.user as Record<string, unknown>)
      : {};
  const user: BrowserSessionUser = {};
  const email = optionalString(rawUser.email);
  const name = optionalString(rawUser.name);
  const preferredUsername = optionalString(rawUser.preferred_username);
  const sub = optionalString(rawUser.sub);
  if (email !== undefined) {
    user.email = email;
  }
  if (name !== undefined) {
    user.name = name;
  }
  if (preferredUsername !== undefined) {
    user.preferredUsername = preferredUsername;
  }
  if (sub !== undefined) {
    user.sub = sub;
  }

  return {
    authenticated: true,
    authEnabled: true,
    ...(typeof record.expires_at === "number"
      ? { expiresAt: record.expires_at }
      : {}),
    roles: Array.isArray(record.roles)
      ? record.roles.filter((role): role is string => typeof role === "string")
      : [],
    user,
  };
}

export function createSessionAdapter(
  fetchImplementation: typeof globalThis.fetch = globalThis.fetch,
): SessionGateway {
  return {
    async getSession(signal) {
      let response: Response;
      try {
        response = await fetchImplementation("/auth/session", {
          credentials: "same-origin",
          headers: { accept: "application/json" },
          ...(signal ? { signal } : {}),
        });
      } catch (error) {
        // A request that fails (network failure or abort) means the session
        // cannot be read. It is not the no-auth mode, which answers 404, so
        // callers render it as signed out (WEB-UDOC-03).
        throw new Error("The browser session could not be read.", {
          cause: error,
        });
      }
      if (response.status === 503) {
        // The BFF session store is down (`session_store_unavailable`). Any 503
        // is treated the same way: the session is unknown, not absent, so a
        // retry - never a new sign-in - is the recovery path.
        return unavailableSession(response);
      }
      if (!response.ok) {
        return response.status === 404 ? noAuthSession : unauthenticatedSession;
      }
      try {
        return toBrowserSession(await response.json());
      } catch {
        return unauthenticatedSession;
      }
    },
  };
}
