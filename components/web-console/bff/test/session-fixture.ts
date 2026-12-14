import {
  createSessionStore,
  type LockedSessionRow,
  SESSION_COOKIE_NAME,
  type SessionData,
  type SessionRepository,
  type SessionRow,
  SessionStoreUnavailableError,
} from "../src/session-store.js";

export const testSessionSecret =
  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

/** In-memory session repository shared by every "replica" in a test. */
export interface MemorySessionRepository extends SessionRepository {
  /** When true, every operation fails like an unreachable store. */
  failing: boolean;
  /** Rows keyed by hex digest; read directly to inspect stored data. */
  rows: Map<string, SessionRow>;
}

export function createMemorySessionRepository(): MemorySessionRepository {
  const rows = new Map<string, SessionRow>();
  const locks = new Map<string, Promise<void>>();
  const repository: MemorySessionRepository = {
    failing: false,
    rows,
    close: () => Promise.resolve(),
    delete(digest) {
      check();
      rows.delete(digest.toString("hex"));
      return Promise.resolve();
    },
    deleteExpired(nowMs) {
      check();
      let removed = 0;
      for (const [key, row] of rows) {
        if (row.expiresAtMs <= nowMs) {
          rows.delete(key);
          removed += 1;
        }
      }
      return Promise.resolve(removed);
    },
    find(digest, nowMs) {
      check();
      const row = rows.get(digest.toString("hex"));
      return Promise.resolve(
        row !== undefined && row.expiresAtMs > nowMs ? { ...row } : undefined,
      );
    },
    insert(row) {
      check();
      rows.set(row.digest.toString("hex"), { ...row });
      return Promise.resolve();
    },
    migrate() {
      check();
      return Promise.resolve();
    },
    ping() {
      check();
      return Promise.resolve();
    },
    async withLock<T>(
      digest: Buffer,
      nowMs: number,
      _lockWaitMs: number,
      work: (locked: LockedSessionRow) => Promise<T>,
    ): Promise<T> {
      check();
      const key = digest.toString("hex");
      const previous = locks.get(key) ?? Promise.resolve();
      let release: () => void = () => undefined;
      const held = new Promise<void>((resolve) => {
        release = resolve;
      });
      const chained = previous.then(() => held);
      locks.set(key, chained);
      await previous;
      try {
        const row = rows.get(key);
        return await work({
          remove: () => {
            check();
            rows.delete(key);
            return Promise.resolve();
          },
          row:
            row !== undefined && row.expiresAtMs > nowMs
              ? { ...row }
              : undefined,
          update: (data) => {
            check();
            const current = rows.get(key);
            if (current !== undefined) {
              rows.set(key, { ...current, data });
            }
            return Promise.resolve();
          },
        });
      } finally {
        release();
        if (locks.get(key) === chained) {
          locks.delete(key);
        }
      }
    },
  };
  function check(): void {
    if (repository.failing) {
      throw new SessionStoreUnavailableError("session store unreachable");
    }
  }
  return repository;
}

/** Session data with test defaults. */
export function testSessionData(
  overrides: Partial<SessionData> = {},
): SessionData {
  return {
    accessToken: "test-access-token",
    email: "test@example.com",
    expiresAt: Math.floor(Date.now() / 1000) + 3600,
    idToken: "fake-id-token",
    name: "Test User",
    preferredUsername: "testuser",
    roles: ["admin", "viewer"],
    sub: "user-123",
    ...overrides,
  };
}

/**
 * Stores a session in `repository` and returns its `Cookie` header value.
 */
export async function signIn(
  repository: SessionRepository,
  overrides: Partial<SessionData> = {},
  options: { sessionTtlSeconds?: number } = {},
): Promise<string> {
  const store = createSessionStore({
    exchange: () => Promise.reject(new Error("no exchange in fixtures")),
    repository,
    sessionSecret: Buffer.from(testSessionSecret, "hex"),
    sessionTtlSeconds: options.sessionTtlSeconds ?? 28_800,
  });
  const { id } = await store.create(testSessionData(overrides));
  return `${SESSION_COOKIE_NAME}=${id}`;
}
