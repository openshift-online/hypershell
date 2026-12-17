# API Server Database Connection Pool

**Status:** Active
**Applies to:** `components/api-server` PostgreSQL connection pool settings (rh-trex-ai `serve` flags), and the pool metrics on `/metrics`
**Jira:** HYPERSHELL-XXX

## Purpose

Keep the API server from opening a new PostgreSQL connection for most requests,
without raising the most connections it can hold on a shared database server.

Before rh-trex-ai #86, the framework's session factory set only the
open-connection limit (`--db-max-open-connections`, default 50). Go's
`database/sql` then kept two idle connections. Every other connection is closed as soon as its request
ended. Each HTTP request holds one transaction, so a burst of parallel requests
opens one connection per request beyond the second. Each new connection costs
a DNS lookup, a TCP and TLS handshake, authentication and a new server process.
In Kind, that DNS lookup sometimes stalled for 7-8 s and turned API calls into
gateway timeouts (HTTP 504). Production showed the same pattern at a smaller
scale: a floor of 3 connections and short peaks of 8-21.

rh-trex-ai #86 added the missing pool settings to the framework's
`DatabaseConfig`. This specification states the settings and defaults
HyperShell relies on, which the API server pins through its rh-trex-ai
version, and the pool statistics HyperShell exports so operators can see waits
and reconnects.

### Non-goals

- Changing the open-connection limit. It stays the framework's flag and default.
- An external connection pooler (PgBouncer, RDS Proxy). See Design Decisions.
- The listener connection for `LISTEN`/`NOTIFY`. The framework opens it
  outside the pool, and it stays a single long-lived connection.

## Requirements

### Requirement: API-DBP-01 -- Configurable Idle Connections, Idle Time and Lifetime

The `serve` command SHALL accept three flags, next to
`--db-max-open-connections`, and SHALL apply them to the `*sql.DB` of the
session factory, the pool that GORM, request transactions and advisory locks
share. The rh-trex-ai framework defines the flags and applies them in its
session factory; HyperShell SHALL NOT register flags of the same names, and a
framework bump that changes these defaults SHALL update this specification:

| Flag | Default | Effect |
|------|---------|--------|
| `--db-max-idle-connections` | `10` | Most unused connections the pool keeps open. `database/sql` lowers it to `--db-max-open-connections` when it is larger. `0` keeps none. |
| `--db-conn-max-idle-time` | `5m` | Closes a connection that has been unused this long. `0` disables. |
| `--db-conn-max-lifetime` | `30m` | Closes a connection this long after it was opened, once it is returned. `0` disables. |

The settings SHALL apply in every environment that opens a real database with
the production session factory (`production`, `development`,
`development_oidc`).

**Verification:** Contract tests against the pinned framework: a unit test
checks the framework defaults; another applies them with the framework's
`ConfigurePool` to a pool over a counting fake driver, checks out 15
connections, returns them, and confirms 10 stay idle and a second burst of 10
opens no new connection. A unit test parses the flags. A unit test sets a 1 ms
idle time and confirms idle connections close.

#### Scenario: API-DBP-01.01 -- Defaults keep connections across bursts

- GIVEN the API server runs `serve` with no pool flags
- WHEN 15 requests run at once and then finish
- THEN the pool SHALL keep 10 idle connections
- AND the next 10 parallel requests SHALL reuse them without opening a connection

#### Scenario: API-DBP-01.02 -- Flags override the defaults

- GIVEN `serve` runs with `--db-max-idle-connections=4 --db-conn-max-idle-time=90s --db-conn-max-lifetime=0`
- THEN the pool SHALL keep at most 4 idle connections
- AND SHALL close a connection idle for 90 s
- AND SHALL NOT close connections because of their age

#### Scenario: API-DBP-01.03 -- A quiet replica gives connections back

- GIVEN the pool holds idle connections
- WHEN no request uses them for `--db-conn-max-idle-time`
- THEN the pool SHALL close them

### Requirement: API-DBP-02 -- Invalid Pool Settings Stop Startup

A negative value for any of the three flags SHALL make `serve` fail at startup
with an error that names the flag. `database/sql` would otherwise read a
negative value as "keep none" or "never close", which is not what an operator
who typed it meant.

**Verification:** A unit test sets each value negative and confirms the
framework's `DatabaseConfig.Validate` returns an error that names the flag. The
framework runs that validation before the environment opens the database.

#### Scenario: API-DBP-02.01 -- Negative value rejected

- GIVEN `serve` runs with `--db-max-idle-connections=-1`
- WHEN the environment opens the database
- THEN startup SHALL fail
- AND the error SHALL name `--db-max-idle-connections`

### Requirement: API-DBP-03 -- Pool Metrics

The `serve` command SHALL register the standard `database/sql` statistics
collector of `prometheus/client_golang` for the session factory's pool, with
`db_name="hypershell"`, in the default registry that `/metrics` serves. It
exports `go_sql_max_open_connections`, `go_sql_open_connections`,
`go_sql_in_use_connections`, `go_sql_idle_connections`,
`go_sql_wait_count_total`, `go_sql_wait_duration_seconds_total`,
`go_sql_max_idle_closed_total`, `go_sql_max_idle_time_closed_total` and
`go_sql_max_lifetime_closed_total`. Registering it a second time SHALL NOT
fail.

`go_sql_wait_count_total` rising means requests wait for a free connection
because the open limit is reached. `go_sql_max_idle_closed_total` rising fast
means the idle limit is too low for the load.

**Verification:** A unit test registers the collector twice and gathers the
metric families.

#### Scenario: API-DBP-03.01 -- Pool statistics on /metrics

- GIVEN the API server runs `serve`
- WHEN Prometheus scrapes `/metrics`
- THEN the response SHALL include the `go_sql_*` series with `db_name="hypershell"`

## Design Decisions

| Decision | Rationale |
| --- | --- |
| Open limit unchanged at 50 | The worst-case connections per replica stay the same, so no server budget changes. Live hubs run one replica: 50, or 100 during a rolling update, against `max_connections` 300 on the hub's own ICD server. Measured 7-day peaks 2026-12-09: 8-21, with at most 2 active |
| 10 idle connections | Covers the usual peak (hyp0 12-13, hyp1 8, hyp2 mostly below 12) so a burst reuses connections. The idle floor rises from 2 to at most 10 per replica, and only until the idle time expires |
| 5 minute idle time | Gives burst connections back to the shared server when the replica is quiet. Same value as the Go documentation example |
| 30 minute lifetime | Moves connections to a new server address after a managed-database failover or DNS change (the pgx docs advise a lifetime for rebalancing). Long enough that reconnects stay rare; pgxpool's default is 1 hour |
| Settings owned by rh-trex-ai, metrics by HyperShell | The pool settings are generic framework configuration, so they live in rh-trex-ai `DatabaseConfig` (#86) and every framework consumer gets them. HyperShell keeps contract tests on the defaults and registers the metrics through its `OverrideDatabase` hook, because the framework does not export pool statistics |
| No PgBouncer or RDS Proxy | Connection counts are far below the server limits. In transaction mode PgBouncer breaks `LISTEN` (the framework's listener) and session settings; transaction-scoped `pg_advisory_xact_lock` would still work. Revisit if replicas times the open limit approaches `max_connections` |
| Standard `go_sql_*` collector | Uses the metric names other Go services already export, so existing dashboards and alerts apply |

## Primary Basis

- `platform/api-server-observability.spec.md` (`/metrics` registry)
- [rh-trex-ai #86: configurable idle pool and cancellable transaction begin](https://github.com/openshift-online/rh-trex-ai/pull/86)
- [Go: Managing connections](https://go.dev/doc/database/manage-connections)
- [Go `database/sql` package](https://pkg.go.dev/database/sql)
- [Go 1.15 release notes: `SetConnMaxIdleTime`](https://go.dev/doc/go1.15)
- [pgx stdlib: connection lifetime for rebalancing](https://pkg.go.dev/github.com/jackc/pgx/v5/stdlib)
- [prometheus/client_golang `collectors.NewDBStatsCollector`](https://pkg.go.dev/github.com/prometheus/client_golang/prometheus/collectors)
- [IBM Cloud Databases for PostgreSQL: managing connections](https://cloud.ibm.com/docs/databases-for-postgresql?topic=databases-for-postgresql-managing-connections)
- [PgBouncer features by pool mode](https://www.pgbouncer.org/features.html)
