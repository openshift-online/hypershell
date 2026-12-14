import pg from "pg";

import type { SessionDatabaseConfig } from "../../config.js";
import {
  type LockedSessionRow,
  type SessionRepository,
  type SessionRow,
  SessionStoreUnavailableError,
  STORE_OPERATION_TIMEOUT_MS,
} from "../../session-store.js";

// Any constant shared by all replicas; serializes concurrent schema upgrades.
const migrationLockKey = 575_001;

/**
 * Versioned, idempotent schema migrations. Append only: never edit an applied
 * entry; add a new version instead.
 */
const migrations: readonly { sql: string; version: number }[] = [
  {
    sql: `
      CREATE TABLE IF NOT EXISTS console_sessions (
        id_digest bytea PRIMARY KEY,
        data bytea NOT NULL,
        created_at timestamptz NOT NULL,
        expires_at timestamptz NOT NULL,
        updated_at timestamptz NOT NULL DEFAULT now()
      );
      CREATE INDEX IF NOT EXISTS console_sessions_expires_at_idx
        ON console_sessions (expires_at);
    `,
    version: 1,
  },
];

interface DbRow {
  created_at: Date;
  data: Buffer;
  expires_at: Date;
  id_digest: Buffer;
}

function toRow(row: DbRow): SessionRow {
  return {
    createdAtMs: row.created_at.getTime(),
    data: row.data,
    digest: row.id_digest,
    expiresAtMs: row.expires_at.getTime(),
  };
}

async function storeCall<T>(operation: () => Promise<T>): Promise<T> {
  try {
    return await operation();
  } catch (error) {
    throw new SessionStoreUnavailableError("session store query failed", {
      cause: error,
    });
  }
}

/**
 * pg reads a per-query `query_timeout` that overrides the pool default, but
 * its type declarations do not include the field.
 */
interface TimedQueryConfig extends pg.QueryConfig {
  query_timeout: number;
}

/** Default connections for lookups, writes, sweeps, and readiness. */
export const DEFAULT_MAX_CONNECTIONS = 10;
/**
 * Default connections that refresh locks may hold. A refresh keeps its
 * connection and transaction open across the IdP exchange, so it draws from a
 * separate pool: a slow identity provider can exhaust only this pool, never
 * the connections that session lookups and readiness use.
 */
export const DEFAULT_MAX_REFRESH_CONNECTIONS = 4;

/**
 * Runs `use` with a client checked out of `pool`. pg-pool removes its error
 * listener while a client is checked out, so a connection the server ends
 * between queries (idle transaction timeout, failover, termination) would
 * raise an unhandled 'error' event and stop the process; this listener keeps
 * it a store failure. A failed checkout destroys the connection instead of
 * returning it to the pool, which also releases any row lock still held.
 */
async function withClient<T>(
  pool: pg.Pool,
  use: (client: pg.PoolClient) => Promise<T>,
): Promise<T> {
  const client = await storeCall(() => pool.connect());
  let broken = false;
  const onError = (): void => {
    broken = true;
  };
  client.on("error", onError);
  try {
    return await use(client);
  } catch (error) {
    broken = true;
    await client.query("ROLLBACK").catch(() => undefined);
    throw error;
  } finally {
    client.removeListener("error", onError);
    client.release(broken);
  }
}

export interface PostgresSessionRepositoryOptions {
  /** Replaces the connection settings built from the Secret, for tests. */
  connection?: pg.PoolConfig;
  /** Maximum connections for lookups, writes, sweeps, and readiness. */
  maxConnections?: number;
  /** Maximum connections held by refresh locks (SEC-OIDC-15). */
  maxRefreshConnections?: number;
}

/**
 * PostgreSQL session repository (SEC-OIDC-13). Connects with TLS and verifies
 * the server certificate and host name against the mounted CA (verify-full).
 */
export function createPostgresSessionRepository(
  database: SessionDatabaseConfig,
  options: PostgresSessionRepositoryOptions = {},
): SessionRepository {
  const connection: pg.PoolConfig = options.connection ?? {
    database: database.database,
    host: database.host,
    password: database.password,
    port: database.port,
    ssl: {
      ca: database.sslRootCert,
      rejectUnauthorized: true,
      servername: database.host,
    },
    user: database.user,
  };
  const newPool = (max: number): pg.Pool => {
    const created = new pg.Pool({
      application_name: "hypershell-web-console",
      ...connection,
      // An exhausted pool is a store failure after the operation timeout, not
      // an unbounded wait (SEC-OIDC-16).
      connectionTimeoutMillis: STORE_OPERATION_TIMEOUT_MS,
      idleTimeoutMillis: 30_000,
      max,
      query_timeout: STORE_OPERATION_TIMEOUT_MS,
    });
    // An idle client error (server restart, network drop) must not crash the
    // process; the next query reports the failure through the store.
    created.on("error", () => undefined);
    return created;
  };
  const pool = newPool(options.maxConnections ?? DEFAULT_MAX_CONNECTIONS);
  const refreshPool = newPool(
    options.maxRefreshConnections ?? DEFAULT_MAX_REFRESH_CONNECTIONS,
  );

  return {
    async close() {
      await Promise.all([pool.end(), refreshPool.end()]);
    },
    async delete(digest) {
      await storeCall(() =>
        pool.query("DELETE FROM console_sessions WHERE id_digest = $1", [
          digest,
        ]),
      );
    },
    async deleteExpired(nowMs) {
      const result = await storeCall(() =>
        pool.query("DELETE FROM console_sessions WHERE expires_at <= $1", [
          new Date(nowMs),
        ]),
      );
      return result.rowCount ?? 0;
    },
    async find(digest, nowMs) {
      const result = await storeCall(() =>
        pool.query<DbRow>(
          `SELECT id_digest, data, created_at, expires_at
             FROM console_sessions
            WHERE id_digest = $1 AND expires_at > $2`,
          [digest, new Date(nowMs)],
        ),
      );
      const row = result.rows[0];
      return row === undefined ? undefined : toRow(row);
    },
    async insert(row) {
      await storeCall(() =>
        pool.query(
          `INSERT INTO console_sessions (id_digest, data, created_at, expires_at)
           VALUES ($1, $2, $3, $4)`,
          [
            row.digest,
            row.data,
            new Date(row.createdAtMs),
            new Date(row.expiresAtMs),
          ],
        ),
      );
    },
    async migrate() {
      await withClient(pool, (client) =>
        storeCall(async () => {
          await client.query("BEGIN");
          await client.query("SELECT pg_advisory_xact_lock($1)", [
            migrationLockKey,
          ]);
          await client.query(
            `CREATE TABLE IF NOT EXISTS console_session_schema (
               version integer PRIMARY KEY,
               applied_at timestamptz NOT NULL DEFAULT now()
             )`,
          );
          const applied = await client.query<{ version: number }>(
            "SELECT version FROM console_session_schema",
          );
          const done = new Set(applied.rows.map((row) => row.version));
          for (const migration of migrations) {
            if (done.has(migration.version)) {
              continue;
            }
            await client.query(migration.sql);
            await client.query(
              "INSERT INTO console_session_schema (version) VALUES ($1)",
              [migration.version],
            );
          }
          await client.query("COMMIT");
        }),
      );
    },
    async ping() {
      await storeCall(() => pool.query("SELECT 1"));
    },
    async withLock<T>(
      digest: Buffer,
      nowMs: number,
      lockWaitMs: number,
      work: (locked: LockedSessionRow) => Promise<T>,
    ): Promise<T> {
      return withClient(refreshPool, async (client) => {
        const row = await storeCall(async () => {
          await client.query("BEGIN");
          await client.query(
            `SET LOCAL lock_timeout = '${String(Math.max(1, Math.floor(lockWaitMs)))}ms'`,
          );
          // A holder that vanishes without closing its connection (node loss)
          // must not keep the row lock until TCP keepalive notices: the server
          // ends the idle transaction after the IdP exchange could have run.
          await client.query(
            `SET LOCAL idle_in_transaction_session_timeout = '${String(Math.floor(lockWaitMs) + 35_000)}ms'`,
          );
          // The lock wait may exceed the pool's default query timeout.
          const lockQuery: TimedQueryConfig = {
            query_timeout: lockWaitMs + STORE_OPERATION_TIMEOUT_MS,
            text: `SELECT id_digest, data, created_at, expires_at
                     FROM console_sessions
                    WHERE id_digest = $1 AND expires_at > $2
                    FOR UPDATE`,
            values: [digest, new Date(nowMs)],
          };
          const result = await client.query<DbRow>(lockQuery);
          return result.rows[0];
        });
        const value = await work({
          remove: async () => {
            await storeCall(() =>
              client.query(
                "DELETE FROM console_sessions WHERE id_digest = $1",
                [digest],
              ),
            );
          },
          row: row === undefined ? undefined : toRow(row),
          update: async (data) => {
            await storeCall(() =>
              client.query(
                `UPDATE console_sessions
                    SET data = $2, updated_at = now()
                  WHERE id_digest = $1`,
                [digest, data],
              ),
            );
          },
        });
        await storeCall(() => client.query("COMMIT"));
        return value;
      });
    },
  };
}
