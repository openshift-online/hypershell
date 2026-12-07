/**
 * Integration tests of the PostgreSQL session repository against a real
 * PostgreSQL server (SEC-OIDC-13, SEC-OIDC-15, SEC-OIDC-16).
 *
 * SESSION_STORE_TEST_DATABASE_URL names a role that may create databases, for
 * example `postgres://postgres@127.0.0.1:5432/postgres`. Every test runs in a
 * fresh database that is dropped afterwards. Run with
 * `pnpm --filter @openshift-online/hypershell-web-console-bff test:integration`.
 */
import { randomBytes } from "node:crypto";
import { connect, createServer, type Server, type Socket } from "node:net";

import pg from "pg";

import {
  createPostgresSessionRepository,
  type PostgresSessionRepositoryOptions,
} from "../src/adapters/session/postgres-session-repository.js";
import type { SessionDatabaseConfig } from "../src/config.js";
import {
  createSessionStore,
  type SessionRepository,
  type SessionStore,
  SessionStoreUnavailableError,
  sessionDigest,
  type TokenExchange,
} from "../src/session-store.js";
import type { TokenSet } from "../src/tokens.js";
import { testSessionData, testSessionSecret } from "./session-fixture.js";

const adminUrl = process.env.SESSION_STORE_TEST_DATABASE_URL;
if (adminUrl === undefined || adminUrl === "") {
  throw new Error(
    "SESSION_STORE_TEST_DATABASE_URL is required: a PostgreSQL URL for a role that can create databases",
  );
}

// Connection settings come from `connection`; the Secret values are unused.
const unusedSecretConfig: SessionDatabaseConfig = {
  database: "unused",
  host: "unused.invalid",
  password: "unused",
  port: 5432,
  sslRootCert: "unused",
  user: "unused",
};

let databaseName = "";
let databaseUrl = "";
const opened: SessionRepository[] = [];
const adminClients: pg.Client[] = [];
const proxies: Server[] = [];

async function adminClient(url = adminUrl ?? ""): Promise<pg.Client> {
  const client = new pg.Client({ connectionString: url });
  await client.connect();
  adminClients.push(client);
  return client;
}

function repository(
  applicationName: string,
  options: PostgresSessionRepositoryOptions = {},
): SessionRepository {
  const created = createPostgresSessionRepository(unusedSecretConfig, {
    ...options,
    connection: {
      application_name: applicationName,
      connectionString: databaseUrl,
      ...options.connection,
    },
  });
  opened.push(created);
  return created;
}

function store(
  repo: SessionRepository,
  exchange: TokenExchange,
  options: { lockWaitMs?: number } = {},
): SessionStore {
  return createSessionStore({
    exchange,
    repository: repo,
    sessionSecret: Buffer.from(testSessionSecret, "hex"),
    sessionTtlSeconds: 600,
    ...options,
  });
}

/**
 * A promise with its resolver, for holding work open. Every gate opens after
 * each test, so a failed assertion never leaves a client checked out.
 */
const gates: (() => void)[] = [];
function gate(): { open: () => void; wait: Promise<void> } {
  let open: () => void = () => undefined;
  const wait = new Promise<void>((resolve) => {
    open = resolve;
  });
  gates.push(open);
  return { open, wait };
}

/** Waits until exactly one backend of the named replicas is blocked on a lock. */
async function waitForLockWaiter(...applicationNames: string[]): Promise<void> {
  const admin = await adminClient(databaseUrl);
  await vi.waitFor(
    async () => {
      const waiting = await admin.query(
        `SELECT 1 FROM pg_stat_activity
          WHERE datname = current_database()
            AND application_name = ANY($1)
            AND wait_event_type = 'Lock'`,
        [applicationNames],
      );
      expect(waiting.rowCount).toBe(1);
    },
    { interval: 50, timeout: 5_000 },
  );
}

const expired = () => Math.floor(Date.now() / 1000) - 60;

/**
 * A TCP proxy to the test server. `stop()` destroys every connection through
 * it, as the operating system does when the process of a replica stops.
 */
async function replicaNetwork(): Promise<{ stop: () => void; url: string }> {
  const target = new URL(databaseUrl);
  const sockets = new Set<Socket>();
  const proxy = createServer((client) => {
    const upstream = connect(Number(target.port || "5432"), target.hostname);
    for (const socket of [client, upstream]) {
      sockets.add(socket);
      socket.on("error", () => undefined);
      socket.on("close", () => {
        sockets.delete(socket);
        client.destroy();
        upstream.destroy();
      });
    }
    client.pipe(upstream);
    upstream.pipe(client);
  });
  await new Promise<void>((resolve) => {
    proxy.listen(0, "127.0.0.1", resolve);
  });
  proxies.push(proxy);
  const address = proxy.address();
  const url = new URL(databaseUrl);
  url.hostname = "127.0.0.1";
  url.port = String(typeof address === "object" && address ? address.port : 0);
  return {
    stop: () => {
      for (const socket of sockets) {
        socket.destroy();
      }
    },
    url: url.toString(),
  };
}

beforeEach(async () => {
  databaseName = `console_sessions_it_${randomBytes(6).toString("hex")}`;
  const admin = await adminClient();
  await admin.query(`CREATE DATABASE ${databaseName}`);
  const url = new URL(adminUrl);
  url.pathname = `/${databaseName}`;
  databaseUrl = url.toString();
});

afterEach(async () => {
  for (const open of gates.splice(0)) {
    open();
  }
  await Promise.allSettled(opened.splice(0).map((repo) => repo.close()));
  await Promise.allSettled(adminClients.splice(0).map((c) => c.end()));
  for (const proxy of proxies.splice(0)) {
    proxy.close();
  }
  const admin = new pg.Client({ connectionString: adminUrl });
  await admin.connect();
  try {
    await admin.query(`DROP DATABASE IF EXISTS ${databaseName} WITH (FORCE)`);
  } finally {
    await admin.end();
  }
});

describe("PostgreSQL session repository", () => {
  // Verifies: SEC-OIDC-13.01
  it("migrates idempotently and concurrently from several replicas", async () => {
    const replicas = [
      repository("replica-a"),
      repository("replica-b"),
      repository("replica-c"),
    ];
    await Promise.all(replicas.map((repo) => repo.migrate()));
    await replicas[0]?.migrate();

    const admin = await adminClient(databaseUrl);
    const versions = await admin.query<{ version: number }>(
      "SELECT version FROM console_session_schema ORDER BY version",
    );
    expect(versions.rows.map((row) => row.version)).toEqual([1]);
    const table = await admin.query(
      "SELECT 1 FROM information_schema.tables WHERE table_name = 'console_sessions'",
    );
    expect(table.rowCount).toBe(1);
  });

  // Verifies: SEC-OIDC-13.01, SEC-OIDC-14.01
  it("stores, reads, and deletes sealed records keyed by the ID digest", async () => {
    const repo = repository("replica-a");
    await repo.migrate();
    const sessions = store(repo, () => Promise.reject(new Error("unused")));
    const data = testSessionData({ refreshToken: "plain-refresh-value" });
    const { id } = await sessions.create(data);

    const found = await sessions.get(id);
    expect(found?.data).toEqual(data);

    const admin = await adminClient(databaseUrl);
    const raw = await admin.query<{ data: Buffer; id_digest: Buffer }>(
      "SELECT id_digest, data FROM console_sessions",
    );
    expect(raw.rowCount).toBe(1);
    expect(raw.rows[0]?.id_digest.equals(sessionDigest(id))).toBe(true);
    const stored = raw.rows[0]?.data.toString("latin1") ?? "";
    for (const plaintext of [
      id,
      data.accessToken,
      "plain-refresh-value",
      data.email ?? "",
    ]) {
      expect(stored).not.toContain(plaintext);
    }

    await sessions.delete(id);
    expect(await sessions.get(id)).toBeUndefined();
  });

  // Verifies: SEC-OIDC-13.02, SEC-OIDC-13.03
  it("hides expired records and removes them safely from several replicas", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await repoA.migrate();
    const now = Date.now();
    for (let index = 0; index < 5; index += 1) {
      await repoA.insert({
        createdAtMs: now - 120_000,
        data: Buffer.from([1]),
        digest: randomBytes(32),
        expiresAtMs: now - 60_000,
      });
    }
    const live = randomBytes(32);
    await repoA.insert({
      createdAtMs: now,
      data: Buffer.from([1]),
      digest: live,
      expiresAtMs: now + 600_000,
    });

    const [removedA, removedB] = await Promise.all([
      repoA.deleteExpired(now),
      repoB.deleteExpired(now),
    ]);
    expect(removedA + removedB).toBe(5);
    expect(await repoB.find(live, now)).toBeDefined();
    expect(await repoB.find(live, now + 600_000)).toBeUndefined();
  });

  // Verifies: SEC-OIDC-15.01, SEC-OIDC-07.03
  it("performs one exchange for a concurrent refresh on two replicas and stores the rotation atomically", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await Promise.all([repoA.migrate(), repoB.migrate()]);
    const exchanged: string[] = [];
    const idpAnswers = gate();
    const exchange: TokenExchange = async (refreshToken) => {
      exchanged.push(refreshToken);
      await idpAnswers.wait;
      return {
        accessToken: "rotated-access",
        expiresAt: Math.floor(Date.now() / 1000) + 300,
        refreshToken: "rotated-refresh",
      } satisfies TokenSet;
    };
    const replicaA = store(repoA, exchange);
    const replicaB = store(repoB, exchange);
    const { id } = await replicaA.create(
      testSessionData({
        accessToken: "stale-access",
        expiresAt: expired(),
        refreshToken: "original-refresh",
      }),
    );

    const pending = Promise.all([
      replicaA.refresh(id, "stale-access", false),
      replicaB.refresh(id, "stale-access", false),
    ]);
    // One replica is exchanging while the other waits on the row lock.
    await vi.waitFor(
      () => {
        expect(exchanged).toHaveLength(1);
      },
      { timeout: 5_000 },
    );
    await waitForLockWaiter("replica-a", "replica-b");
    idpAnswers.open();
    const outcomes = await pending;

    expect(exchanged).toEqual(["original-refresh"]);
    expect(outcomes).toEqual([
      { accessToken: "rotated-access", kind: "fresh" },
      { accessToken: "rotated-access", kind: "fresh" },
    ]);
    const stored = await replicaB.get(id);
    expect(stored?.data.accessToken).toBe("rotated-access");
    expect(stored?.data.refreshToken).toBe("rotated-refresh");
  });

  // Verifies: SEC-OIDC-15.02
  it("uses the stored token after another replica refreshed, without an exchange", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await repoA.migrate();
    let exchanges = 0;
    const exchange: TokenExchange = () => {
      exchanges += 1;
      return Promise.resolve({
        accessToken: `access-${String(exchanges)}`,
        expiresAt: Math.floor(Date.now() / 1000) + 300,
        refreshToken: `refresh-${String(exchanges)}`,
      });
    };
    const replicaA = store(repoA, exchange);
    const replicaB = store(repoB, exchange);
    const { id } = await replicaA.create(
      testSessionData({ accessToken: "previous", refreshToken: "r0" }),
    );

    expect(await replicaA.refresh(id, "previous", true)).toEqual({
      accessToken: "access-1",
      kind: "fresh",
    });
    expect(await replicaB.refresh(id, "previous", true)).toEqual({
      accessToken: "access-1",
      kind: "fresh",
    });
    expect(exchanges).toBe(1);
  });

  it("rolls back and releases the lock when the holder's work fails", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await repoA.migrate();
    const digest = randomBytes(32);
    const now = Date.now();
    await repoA.insert({
      createdAtMs: now,
      data: Buffer.from("original"),
      digest,
      expiresAtMs: now + 600_000,
    });

    const failure = new Error("work failed");
    await expect(
      repoA.withLock(digest, now, 5_000, async (locked) => {
        await locked.update(Buffer.from("uncommitted"));
        throw failure;
      }),
    ).rejects.toBe(failure);

    const started = Date.now();
    const seen = await repoB.withLock(digest, now, 1_000, (locked) =>
      Promise.resolve(locked.row?.data.toString()),
    );
    expect(seen).toBe("original");
    expect(Date.now() - started).toBeLessThan(1_000);
  });

  // Verifies: SEC-OIDC-15.03
  it("lets another replica take the lock when the holder stops", async () => {
    const network = await replicaNetwork();
    const repoA = repository("replica-a", {
      connection: { connectionString: network.url },
    });
    const repoB = repository("replica-b");
    await repoA.migrate();
    const digest = randomBytes(32);
    const now = Date.now();
    await repoA.insert({
      createdAtMs: now,
      data: Buffer.from("original"),
      digest,
      expiresAtMs: now + 600_000,
    });

    const held = gate();
    const resume = gate();
    const holder = repoA.withLock(digest, now, 5_000, async (locked) => {
      held.open();
      await resume.wait;
      await locked.update(Buffer.from("from-stopped-replica"));
    });
    const holderSettled = holder.then(
      () => "resolved",
      (error: unknown) => error,
    );
    await held.wait;

    const started = Date.now();
    const waiter = repoB.withLock(digest, now, 10_000, async (locked) => {
      await locked.update(Buffer.from("from-replica-b"));
      return locked.row?.data.toString();
    });
    await waitForLockWaiter("replica-b");

    // Replica A stops in the middle of its refresh: its connections close
    // without a commit, and the process must not crash on the dead client.
    network.stop();

    expect(await waiter).toBe("original");
    expect(Date.now() - started).toBeLessThan(5_000);
    resume.open();
    expect(await holderSettled).toBeInstanceOf(SessionStoreUnavailableError);
    const row = await repoB.find(digest, now);
    expect(row?.data.toString()).toBe("from-replica-b");
  });

  // Verifies: SEC-OIDC-15.01
  it("reports a store failure when the lock wait exceeds its limit", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await repoA.migrate();
    const digest = randomBytes(32);
    const now = Date.now();
    await repoA.insert({
      createdAtMs: now,
      data: Buffer.from("original"),
      digest,
      expiresAtMs: now + 600_000,
    });
    const held = gate();
    const resume = gate();
    const holder = repoA.withLock(digest, now, 5_000, async () => {
      held.open();
      await resume.wait;
    });
    await held.wait;

    const started = Date.now();
    await expect(
      repoB.withLock(digest, now, 500, () => Promise.resolve()),
    ).rejects.toBeInstanceOf(SessionStoreUnavailableError);
    expect(Date.now() - started).toBeLessThan(2_000);

    resume.open();
    await holder;
  });

  it("waits for a lock longer than the default query timeout when the lock wait allows it", async () => {
    const repoA = repository("replica-a");
    const repoB = repository("replica-b");
    await repoA.migrate();
    const digest = randomBytes(32);
    const now = Date.now();
    await repoA.insert({
      createdAtMs: now,
      data: Buffer.from("original"),
      digest,
      expiresAtMs: now + 600_000,
    });
    const held = gate();
    const holder = repoA.withLock(digest, now, 5_000, async (locked) => {
      held.open();
      await new Promise((resolve) => setTimeout(resolve, 2_500));
      await locked.update(Buffer.from("after-wait"));
    });
    await held.wait;

    const seen = await repoB.withLock(digest, now, 6_000, (locked) =>
      Promise.resolve(locked.row?.data.toString()),
    );
    await holder;
    expect(seen).toBe("after-wait");
  });

  // Verifies: SEC-OIDC-16.01, SEC-OIDC-16.04
  it("keeps lookups and readiness available while refreshes hold every refresh connection", async () => {
    const repo = repository("replica-a", { maxRefreshConnections: 2 });
    await repo.migrate();
    const release = gate();
    let exchanges = 0;
    const exchange: TokenExchange = async () => {
      exchanges += 1;
      await release.wait;
      return {
        accessToken: `access-${String(exchanges)}`,
        expiresAt: Math.floor(Date.now() / 1000) + 300,
      };
    };
    const sessions = store(repo, exchange);
    const stale = {
      accessToken: "stale",
      expiresAt: expired(),
      refreshToken: "refresh",
    };
    const first = await sessions.create(testSessionData(stale));
    const second = await sessions.create(testSessionData(stale));
    const third = await sessions.create(testSessionData(stale));
    const bystander = await sessions.create(testSessionData());

    const slowRefreshes = [
      sessions.refresh(first.id, "stale", false),
      sessions.refresh(second.id, "stale", false),
    ];
    await vi.waitFor(
      () => {
        expect(exchanges).toBe(2);
      },
      { timeout: 5_000 },
    );

    const started = Date.now();
    expect((await sessions.get(bystander.id))?.data.accessToken).toBe(
      "test-access-token",
    );
    await sessions.ping();
    expect(Date.now() - started).toBeLessThan(1_000);

    // A refresh beyond the refresh pool is a store failure; the session stays.
    await expect(
      sessions.refresh(third.id, "stale", false),
    ).rejects.toBeInstanceOf(SessionStoreUnavailableError);
    expect(await sessions.get(third.id)).toBeDefined();

    release.open();
    const outcomes = await Promise.all(slowRefreshes);
    expect(outcomes.map((outcome) => outcome.kind)).toEqual(["fresh", "fresh"]);
  });

  // Verifies: SEC-OIDC-16.01
  it("reports every operation as a store failure when the server is unreachable", async () => {
    const closed: Server = createServer();
    await new Promise<void>((resolve) => {
      closed.listen(0, "127.0.0.1", resolve);
    });
    const address = closed.address();
    const port = typeof address === "object" && address ? address.port : 0;
    await new Promise<void>((resolve) =>
      closed.close(() => {
        resolve();
      }),
    );

    const repo = repository("replica-a", {
      connection: {
        connectionString: `postgres://nobody@127.0.0.1:${String(port)}/none`,
      },
    });
    const digest = randomBytes(32);
    const now = Date.now();
    const operations: (() => Promise<unknown>)[] = [
      () => repo.migrate(),
      () => repo.ping(),
      () => repo.find(digest, now),
      () => repo.delete(digest),
      () => repo.deleteExpired(now),
      () => repo.withLock(digest, now, 1_000, () => Promise.resolve()),
    ];
    for (const operation of operations) {
      await expect(operation()).rejects.toBeInstanceOf(
        SessionStoreUnavailableError,
      );
    }
  });
});
