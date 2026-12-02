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

export interface PostgresSessionRepositoryOptions {
  /** Overrides pool construction, for tests. */
  pool?: pg.Pool;
}

/**
 * PostgreSQL session repository (SEC-OIDC-13). Connects with TLS and verifies
 * the server certificate and host name against the mounted CA (verify-full).
 */
export function createPostgresSessionRepository(
  database: SessionDatabaseConfig,
  options: PostgresSessionRepositoryOptions = {},
): SessionRepository {
  const pool =
    options.pool ??
    new pg.Pool({
      application_name: "hypershell-web-console",
      connectionTimeoutMillis: STORE_OPERATION_TIMEOUT_MS,
      database: database.database,
      host: database.host,
      idleTimeoutMillis: 30_000,
      max: 10,
      password: database.password,
      port: database.port,
      query_timeout: STORE_OPERATION_TIMEOUT_MS,
      ssl: {
        ca: database.sslRootCert,
        rejectUnauthorized: true,
        servername: database.host,
      },
      user: database.user,
    });
  // An idle client error (server restart, network drop) must not crash the
  // process; the next query reports the failure through the store.
  pool.on("error", () => undefined);

  return {
    close: () => pool.end(),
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
      const client = await storeCall(() => pool.connect());
      let broken = false;
      try {
        await storeCall(async () => {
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
        });
      } catch (error) {
        broken = true;
        await client.query("ROLLBACK").catch(() => undefined);
        throw error;
      } finally {
        client.release(broken);
      }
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
      const client = await storeCall(() => pool.connect());
      // A failed transaction destroys the connection instead of returning it to
      // the pool, which also releases a row lock the server may still hold.
      let broken = false;
      try {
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
          const result = await client.query<DbRow>({
            query_timeout: lockWaitMs + STORE_OPERATION_TIMEOUT_MS,
            text: `SELECT id_digest, data, created_at, expires_at
                     FROM console_sessions
                    WHERE id_digest = $1 AND expires_at > $2
                    FOR UPDATE`,
            values: [digest, new Date(nowMs)],
          } as pg.QueryConfig);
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
      } catch (error) {
        broken = true;
        await client.query("ROLLBACK").catch(() => undefined);
        throw error;
      } finally {
        client.release(broken);
      }
    },
  };
}
