import {
  createCipheriv,
  createDecipheriv,
  createHash,
  hkdfSync,
  randomBytes,
} from "node:crypto";

import { tokenExpired, type TokenSet } from "./tokens.js";

/**
 * Server-side console session store (SEC-OIDC-13 to SEC-OIDC-16).
 *
 * The browser carries only an opaque 256-bit session ID. Records are keyed by
 * the SHA-256 digest of that ID, and the tokens and identity of each record are
 * sealed with AES-256-GCM under a key derived from SESSION_SECRET, with the
 * digest as additional authenticated data so a ciphertext moved to another
 * record fails to decrypt (SEC-OIDC-14.02).
 */

/** Identity the BFF reads from a session; never sent to the browser as tokens. */
export interface SessionIdentity {
  email?: string;
  name?: string;
  preferredUsername?: string;
  roles: string[];
  sub?: string;
}

/** Decrypted session record content. */
export interface SessionData extends SessionIdentity {
  accessToken: string;
  expiresAt?: number;
  idToken?: string;
  refreshToken?: string;
}

/** A session read from the store, with its absolute expiry. */
export interface StoredSession {
  data: SessionData;
  /** Absolute session expiry, epoch milliseconds. */
  sessionExpiresAtMs: number;
}

/** Raw persisted row. `data` is the sealed record content. */
export interface SessionRow {
  createdAtMs: number;
  data: Buffer;
  digest: Buffer;
  expiresAtMs: number;
}

/** Operations available while the refresh lock of one record is held. */
export interface LockedSessionRow {
  remove(): Promise<void>;
  /** The row, or undefined when it does not exist or has expired. */
  row: SessionRow | undefined;
  update(data: Buffer): Promise<void>;
}

/**
 * Persistence port for session rows. Implementations SHALL throw
 * SessionStoreUnavailableError for every storage failure, and SHALL let errors
 * thrown by the `withLock` callback pass through unchanged.
 */
export interface SessionRepository {
  close(): Promise<void>;
  delete(digest: Buffer): Promise<void>;
  deleteExpired(nowMs: number): Promise<number>;
  find(digest: Buffer, nowMs: number): Promise<SessionRow | undefined>;
  insert(row: SessionRow): Promise<void>;
  migrate(): Promise<void>;
  ping(): Promise<void>;
  /**
   * Runs `work` while holding an exclusive lock on the record. The lock is
   * released when `work` settles, and when the process holding it stops.
   * Waiting for the lock longer than `lockWaitMs` is a store failure.
   */
  withLock<T>(
    digest: Buffer,
    nowMs: number,
    lockWaitMs: number,
    work: (locked: LockedSessionRow) => Promise<T>,
  ): Promise<T>;
}

/** A store operation failed or timed out. Never an authentication failure. */
export class SessionStoreUnavailableError extends Error {
  constructor(message: string, options?: { cause?: unknown }) {
    super(message, options);
    this.name = "SessionStoreUnavailableError";
  }
}

/** Store operation timeout (SEC-OIDC-16). */
export const STORE_OPERATION_TIMEOUT_MS = 2_000;
/** Maximum wait for another replica's refresh (SEC-OIDC-15). */
export const REFRESH_LOCK_WAIT_MS = 10_000;
/** Expired-record sweep interval; records go at most 15 minutes after expiry. */
export const EXPIRED_SWEEP_INTERVAL_MS = 5 * 60_000;

export const SESSION_COOKIE_NAME = "hypershell_session";
const sessionIdBytes = 32;
const sessionIdPattern = /^[A-Za-z0-9_-]{43}$/u;

const sealVersion = 1;
const ivBytes = 12;
const tagBytes = 16;

/** Generates a new opaque session ID: 32 random bytes, unpadded base64url. */
export function newSessionId(): string {
  return randomBytes(sessionIdBytes).toString("base64url");
}

/** Reports whether a cookie value has the shape of a session ID. */
export function isSessionId(value: unknown): value is string {
  return typeof value === "string" && sessionIdPattern.test(value);
}

/** SHA-256 digest of a session ID; the only form the store keeps. */
export function sessionDigest(sessionId: string): Buffer {
  return createHash("sha256").update(sessionId, "utf8").digest();
}

/** Derives the record encryption key from SESSION_SECRET. */
export function deriveRecordKey(sessionSecret: Buffer): Buffer {
  return Buffer.from(
    hkdfSync(
      "sha256",
      sessionSecret,
      Buffer.alloc(0),
      "hypershell-web-console-session-record-v1",
      32,
    ),
  );
}

/** Seals record content bound to its digest. */
export function sealRecord(
  key: Buffer,
  digest: Buffer,
  data: SessionData,
): Buffer {
  const iv = randomBytes(ivBytes);
  const cipher = createCipheriv("aes-256-gcm", key, iv);
  cipher.setAAD(digest);
  const ciphertext = Buffer.concat([
    cipher.update(JSON.stringify(data), "utf8"),
    cipher.final(),
  ]);
  return Buffer.concat([
    Buffer.from([sealVersion]),
    iv,
    cipher.getAuthTag(),
    ciphertext,
  ]);
}

/** Opens sealed record content; undefined when it does not authenticate. */
export function openRecord(
  key: Buffer,
  digest: Buffer,
  sealed: Buffer,
): SessionData | undefined {
  if (sealed.length < 1 + ivBytes + tagBytes || sealed[0] !== sealVersion) {
    return undefined;
  }
  try {
    const iv = sealed.subarray(1, 1 + ivBytes);
    const tag = sealed.subarray(1 + ivBytes, 1 + ivBytes + tagBytes);
    const decipher = createDecipheriv("aes-256-gcm", key, iv);
    decipher.setAAD(digest);
    decipher.setAuthTag(tag);
    const plaintext = Buffer.concat([
      decipher.update(sealed.subarray(1 + ivBytes + tagBytes)),
      decipher.final(),
    ]).toString("utf8");
    return parseSessionData(JSON.parse(plaintext) as unknown);
  } catch {
    return undefined;
  }
}

function optionalString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function parseSessionData(value: unknown): SessionData | undefined {
  if (typeof value !== "object" || value === null) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  if (typeof record.accessToken !== "string") {
    return undefined;
  }
  const data: SessionData = {
    accessToken: record.accessToken,
    roles: Array.isArray(record.roles)
      ? record.roles.filter((role): role is string => typeof role === "string")
      : [],
  };
  if (typeof record.expiresAt === "number") {
    data.expiresAt = record.expiresAt;
  }
  for (const field of [
    "email",
    "idToken",
    "name",
    "preferredUsername",
    "refreshToken",
    "sub",
  ] as const) {
    const fieldValue = optionalString(record[field]);
    if (fieldValue !== undefined) {
      data[field] = fieldValue;
    }
  }
  return data;
}

/** Login-flow state held in the short-lived `hypershell_login` cookie. */
export interface LoginFlowState {
  nonce: string;
  pkceVerifier: string;
  returnTo?: string;
  state: string;
}

export const LOGIN_COOKIE_NAME = "hypershell_login";
const loginFlowAad = Buffer.from("hypershell-login-flow-v1", "utf8");

/** Derives the login-flow cookie key from SESSION_SECRET. */
export function deriveLoginFlowKey(sessionSecret: Buffer): Buffer {
  return Buffer.from(
    hkdfSync(
      "sha256",
      sessionSecret,
      Buffer.alloc(0),
      "hypershell-web-console-login-flow-v1",
      32,
    ),
  );
}

/** Seals login-flow state into an encrypted, authenticated cookie value. */
export function sealLoginFlow(key: Buffer, state: LoginFlowState): string {
  const iv = randomBytes(ivBytes);
  const cipher = createCipheriv("aes-256-gcm", key, iv);
  cipher.setAAD(loginFlowAad);
  const ciphertext = Buffer.concat([
    cipher.update(JSON.stringify(state), "utf8"),
    cipher.final(),
  ]);
  return Buffer.concat([
    Buffer.from([sealVersion]),
    iv,
    cipher.getAuthTag(),
    ciphertext,
  ]).toString("base64url");
}

/** Opens a login-flow cookie value; undefined when it does not authenticate. */
export function openLoginFlow(
  key: Buffer,
  value: string | undefined,
): LoginFlowState | undefined {
  if (value === undefined || value === "") {
    return undefined;
  }
  const sealed = Buffer.from(value, "base64url");
  if (sealed.length < 1 + ivBytes + tagBytes || sealed[0] !== sealVersion) {
    return undefined;
  }
  try {
    const decipher = createDecipheriv(
      "aes-256-gcm",
      key,
      sealed.subarray(1, 1 + ivBytes),
    );
    decipher.setAAD(loginFlowAad);
    decipher.setAuthTag(sealed.subarray(1 + ivBytes, 1 + ivBytes + tagBytes));
    const parsed = JSON.parse(
      Buffer.concat([
        decipher.update(sealed.subarray(1 + ivBytes + tagBytes)),
        decipher.final(),
      ]).toString("utf8"),
    ) as Record<string, unknown>;
    if (
      typeof parsed.nonce !== "string" ||
      typeof parsed.pkceVerifier !== "string" ||
      typeof parsed.state !== "string"
    ) {
      return undefined;
    }
    return {
      nonce: parsed.nonce,
      pkceVerifier: parsed.pkceVerifier,
      ...(typeof parsed.returnTo === "string"
        ? { returnTo: parsed.returnTo }
        : {}),
      state: parsed.state,
    };
  } catch {
    return undefined;
  }
}

/** Result of a coordinated refresh. */
export type RefreshOutcome =
  { accessToken: string; kind: "fresh" } | { kind: "reauth" };

/** Exchanges a refresh token at the identity provider. */
export type TokenExchange = (refreshToken: string) => Promise<TokenSet>;

export interface SessionStore {
  close(): Promise<void>;
  /** Creates a record and returns its new session ID. */
  create(data: SessionData): Promise<{ expiresAtMs: number; id: string }>;
  delete(sessionId: string): Promise<void>;
  /** Removes expired records; safe to run on several replicas at once. */
  deleteExpired(): Promise<number>;
  /** Returns the live session, or undefined for unknown/expired/undecryptable. */
  get(sessionId: string): Promise<StoredSession | undefined>;
  /** Creates or upgrades the schema. */
  migrate(): Promise<void>;
  ping(): Promise<void>;
  /**
   * Returns a usable access token for the session, exchanging the refresh token
   * at most once across all replicas (SEC-OIDC-15).
   *
   * `staleAccessToken` is the token the caller holds. With `force` (an upstream
   * 401), a stored token that differs from it is used without an exchange.
   * Without `force`, the stored token is used while it is outside the skew
   * window. A terminal refresh failure deletes the record and returns reauth.
   */
  refresh(
    sessionId: string,
    staleAccessToken: string,
    force: boolean,
  ): Promise<RefreshOutcome>;
}

export interface SessionStoreOptions {
  exchange: TokenExchange;
  lockWaitMs?: number;
  nowMs?: () => number;
  operationTimeoutMs?: number;
  repository: SessionRepository;
  sessionSecret: Buffer;
  sessionTtlSeconds: number;
}

async function withTimeout<T>(
  operation: () => Promise<T>,
  timeoutMs: number,
): Promise<T> {
  let timer: NodeJS.Timeout | undefined;
  const timeout = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(() => {
      reject(new SessionStoreUnavailableError("session store timed out"));
    }, timeoutMs);
  });
  try {
    return await Promise.race([operation(), timeout]);
  } catch (error) {
    if (error instanceof SessionStoreUnavailableError) {
      throw error;
    }
    throw new SessionStoreUnavailableError("session store operation failed", {
      cause: error,
    });
  } finally {
    clearTimeout(timer);
  }
}

class TokenExchangeFailedError extends Error {}

/** Builds the session store over a repository. */
export function createSessionStore(options: SessionStoreOptions): SessionStore {
  const key = deriveRecordKey(options.sessionSecret);
  const nowMs = options.nowMs ?? Date.now;
  const timeoutMs = options.operationTimeoutMs ?? STORE_OPERATION_TIMEOUT_MS;
  const lockWaitMs = options.lockWaitMs ?? REFRESH_LOCK_WAIT_MS;
  const repository = options.repository;
  const inFlight = new Map<string, Promise<RefreshOutcome>>();

  const runRefresh = async (
    sessionId: string,
    staleAccessToken: string,
    force: boolean,
  ): Promise<RefreshOutcome> => {
    const digest = sessionDigest(sessionId);
    try {
      return await withTimeout(
        () =>
          repository.withLock(digest, nowMs(), lockWaitMs, async (locked) => {
            if (locked.row === undefined) {
              return { kind: "reauth" } as const;
            }
            const current = openRecord(key, digest, locked.row.data);
            if (current === undefined) {
              await locked.remove();
              return { kind: "reauth" } as const;
            }
            const storedUsable = !tokenExpired(current.expiresAt, nowMs());
            if (
              storedUsable &&
              (!force || current.accessToken !== staleAccessToken)
            ) {
              // Another request or replica already refreshed the session.
              return {
                accessToken: current.accessToken,
                kind: "fresh",
              } as const;
            }
            if (current.refreshToken === undefined) {
              await locked.remove();
              return { kind: "reauth" } as const;
            }
            let tokens: TokenSet;
            try {
              tokens = await options.exchange(current.refreshToken);
            } catch (error) {
              throw new TokenExchangeFailedError("token exchange failed", {
                cause: error,
              });
            }
            const next: SessionData = {
              ...current,
              accessToken: tokens.accessToken,
            };
            if (tokens.expiresAt === undefined) {
              delete next.expiresAt;
            } else {
              next.expiresAt = tokens.expiresAt;
            }
            if (tokens.refreshToken !== undefined) {
              next.refreshToken = tokens.refreshToken;
            }
            if (tokens.idToken !== undefined) {
              next.idToken = tokens.idToken;
            }
            await locked.update(sealRecord(key, digest, next));
            return { accessToken: next.accessToken, kind: "fresh" } as const;
          }),
        // The lock wait bounds the wait for another replica; the IdP exchange
        // runs on top of it under openid-client's own request timeout.
        lockWaitMs + timeoutMs + 30_000,
      );
    } catch (error) {
      if (
        error instanceof SessionStoreUnavailableError &&
        error.cause instanceof TokenExchangeFailedError
      ) {
        // Terminal refresh failure: revoke the session on every replica.
        await withTimeout(() => repository.delete(digest), timeoutMs);
        return { kind: "reauth" };
      }
      throw error;
    }
  };

  return {
    close: () => repository.close(),
    async create(data) {
      const id = newSessionId();
      const digest = sessionDigest(id);
      const createdAtMs = nowMs();
      const expiresAtMs = createdAtMs + options.sessionTtlSeconds * 1000;
      await withTimeout(
        () =>
          repository.insert({
            createdAtMs,
            data: sealRecord(key, digest, data),
            digest,
            expiresAtMs,
          }),
        timeoutMs,
      );
      return { expiresAtMs, id };
    },
    async delete(sessionId) {
      await withTimeout(
        () => repository.delete(sessionDigest(sessionId)),
        timeoutMs,
      );
    },
    deleteExpired: () =>
      withTimeout(() => repository.deleteExpired(nowMs()), timeoutMs),
    async get(sessionId) {
      const digest = sessionDigest(sessionId);
      const row = await withTimeout(
        () => repository.find(digest, nowMs()),
        timeoutMs,
      );
      if (row === undefined) {
        return undefined;
      }
      const data = openRecord(key, digest, row.data);
      if (data === undefined) {
        return undefined;
      }
      return { data, sessionExpiresAtMs: row.expiresAtMs };
    },
    migrate: () => repository.migrate(),
    ping: () => withTimeout(() => repository.ping(), timeoutMs),
    refresh(sessionId, staleAccessToken, force) {
      // In-process single-flight keeps a burst on one replica off the lock.
      // A digest keeps the key small however large the access token is.
      const flightKey = createHash("sha256")
        .update(force ? "1" : "0")
        .update("\0")
        .update(sessionId)
        .update("\0")
        .update(staleAccessToken)
        .digest("base64url");
      const existing = inFlight.get(flightKey);
      if (existing) {
        return existing;
      }
      const pending = runRefresh(sessionId, staleAccessToken, force);
      inFlight.set(flightKey, pending);
      void pending
        .catch(() => undefined)
        .finally(() => {
          inFlight.delete(flightKey);
        });
      return pending;
    },
  };
}
