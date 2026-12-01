import { readFileSync } from "node:fs";
import path from "node:path";

import { z } from "zod";

/**
 * Reads a build-time stamp written into the image at build (OBS-SLI-09). The
 * web-console Dockerfile writes the image build time to a small file so a
 * production image never has to report "unknown" even though the Konflux
 * trusted-artifacts git-clone task exposes no commit-timestamp result. Returns
 * undefined when no path is configured or the file is missing/empty, so the
 * caller can fall back to "unknown".
 */
function readStampedBuildTime(
  filePath: string | undefined,
): string | undefined {
  if (filePath === undefined || filePath === "") {
    return undefined;
  }
  try {
    const value = readFileSync(filePath, "utf8").trim();
    return value === "" ? undefined : value;
  } catch {
    return undefined;
  }
}

/** Connection to the dedicated console session database (SEC-OIDC-13). */
export interface SessionDatabaseConfig {
  database: string;
  host: string;
  password: string;
  port: number;
  sslRootCert: string;
  user: string;
}

export const DEFAULT_SESSION_DATABASE_DIR = "/etc/hypershell/session-database";

/**
 * Reads the session database Secret mounted at `directory`. Every problem names
 * the file so a misconfigured mount fails startup with an actionable error.
 * File contents (notably the password) never appear in an error message.
 */
export function readSessionDatabaseConfig(
  directory: string,
): SessionDatabaseConfig {
  const read = (name: string, required: boolean): string | undefined => {
    const filePath = path.join(directory, name);
    let value: string;
    try {
      value = readFileSync(filePath, "utf8");
    } catch {
      if (required) {
        throw new Error(
          `session database file ${filePath} is missing or unreadable`,
        );
      }
      return undefined;
    }
    // A Secret file may end with a newline; certificates keep their content.
    const trimmed = name === "sslrootcert" ? value : value.trim();
    if (trimmed.trim() === "") {
      throw new Error(`session database file ${filePath} is empty`);
    }
    return trimmed;
  };
  const host = read("host", true) ?? "";
  const portText = read("port", true) ?? "";
  const database = read("dbname", true) ?? "";
  const user = read("user", true) ?? "";
  const password = read("password", true) ?? "";
  const sslRootCert = read("sslrootcert", true) ?? "";
  const sslMode = read("sslmode", false);
  if (sslMode !== undefined && sslMode !== "verify-full") {
    throw new Error(
      `session database file ${path.join(directory, "sslmode")} must be "verify-full"`,
    );
  }
  if (!sslRootCert.includes("-----BEGIN CERTIFICATE-----")) {
    throw new Error(
      `session database file ${path.join(directory, "sslrootcert")} must contain a PEM certificate`,
    );
  }
  const port = Number(portText);
  if (!/^[0-9]+$/u.test(portText) || port < 1 || port > 65_535) {
    throw new Error(
      `session database file ${path.join(directory, "port")} must be a TCP port number`,
    );
  }
  return { database, host, password, port, sslRootCert, user };
}

const httpUrl = z
  .url()
  .trim()
  .refine((value) => {
    const url = new URL(value);
    return (
      ["http:", "https:"].includes(url.protocol) &&
      !url.username &&
      !url.password
    );
  }, "must be an HTTP(S) URL without credentials");

const httpOrigin = z
  .url()
  .trim()
  .refine((value) => {
    const url = new URL(value);
    return (
      ["http:", "https:"].includes(url.protocol) &&
      !url.username &&
      !url.password &&
      url.pathname === "/" &&
      !url.search &&
      !url.hash
    );
  }, "must be an HTTP(S) origin without credentials, path, query, or fragment")
  .transform((value) => new URL(value).origin);

/**
 * Default cadence for the BFF's background API build-version refresh (5 min).
 * Shared between the config schema default and the app's fallback so there is a
 * single source of truth.
 */
export const DEFAULT_API_VERSION_REFRESH_INTERVAL_MS = 300_000;

const configSchema = z.object({
  HOST: z.string().trim().min(1).default("0.0.0.0"),
  HYPERSHELL_API_ORIGIN: httpOrigin.default("http://127.0.0.1:8000"),
  HYPERSHELL_API_TIMEOUT_MS: z.coerce
    .number()
    .int()
    .min(100)
    .max(120_000)
    .default(30_000),
  // How often the BFF re-probes the API build version after startup and
  // re-renders the served index when it changes, so an api-server rollout is
  // reflected within minutes without restarting the BFF. Default 5 minutes.
  HYPERSHELL_API_VERSION_REFRESH_INTERVAL_MS: z.coerce
    .number()
    .int()
    .min(1_000)
    .max(3_600_000)
    .default(DEFAULT_API_VERSION_REFRESH_INTERVAL_MS),
  LOG_LEVEL: z
    .enum(["fatal", "error", "warn", "info", "debug", "trace", "silent"])
    .default("info"),
  NODE_ENV: z.enum(["development", "test", "production"]).default("production"),
  // Tracing is optional: when the collector endpoint is absent the BFF starts
  // normally with tracing disabled and readiness unaffected (WEB-TRC-06).
  OTEL_EXPORTER_OTLP_ENDPOINT: httpUrl.optional(),
  OTEL_SERVICE_NAME: z
    .string()
    .trim()
    .min(1)
    .default("hypershell-web-console-bff"),
  OTEL_TRACES_SAMPLE_RATIO: z.coerce.number().min(0).max(1).default(1),
  GITHUB_API_ORIGIN: httpOrigin.default("https://api.github.com"),
  GITHUB_ORG_GATE: z
    .string()
    .trim()
    .optional()
    .transform((value) =>
      value === undefined || value === "" ? undefined : value,
    ),
  GITHUB_USERNAME_ALLOWLIST: z.string().optional(),
  OIDC_CLIENT_ID: z.string().trim().min(1).optional(),
  OIDC_ISSUER: httpUrl.optional(),
  OIDC_POST_LOGOUT_REDIRECT_URI: httpUrl.optional(),
  OIDC_REDIRECT_URI: httpUrl.optional(),
  PORT: z.coerce.number().int().min(1).max(65_535).default(8080),
  PROMETHEUS_QUERY_TIMEOUT_MS: z.coerce
    .number()
    .int()
    .min(100)
    .max(120_000)
    .default(10_000),
  PROMETHEUS_URL: httpOrigin.default("http://127.0.0.1:9090"),
  PROMETHEUS_NAMESPACE: z
    .string()
    .trim()
    .min(1)
    .max(63)
    .regex(/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u)
    .optional(),
  CLUSTER_PROMETHEUS_URL: httpOrigin.optional(),
  CLUSTER_PROMETHEUS_TOKEN_FILE: z.string().trim().min(1).optional(),
  CLUSTER_PROMETHEUS_CA_FILE: z.string().trim().min(1).optional(),
  // Cost dashboard (WEB-COST-03). The rate card file enables the cost routes;
  // COST_PROMETHEUS_URL names the hub Prometheus that holds the fleet's
  // reserved-capacity recording rules (defaults to PROMETHEUS_URL), and
  // COST_CLUSTERS optionally limits cost to a comma-separated list of
  // `cluster` label values.
  COST_RATE_CARD_FILE: z.string().trim().min(1).optional(),
  COST_PROMETHEUS_URL: httpOrigin.optional(),
  COST_PROMETHEUS_TOKEN_FILE: z.string().trim().min(1).optional(),
  COST_PROMETHEUS_CA_FILE: z.string().trim().min(1).optional(),
  COST_CLUSTERS: z
    .string()
    .trim()
    .optional()
    .transform((value) =>
      value === undefined || value === ""
        ? undefined
        : value
            .split(",")
            .map((cluster) => cluster.trim())
            .filter(Boolean),
    )
    .refine(
      (clusters) =>
        clusters === undefined ||
        clusters.every((cluster) =>
          /^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$/u.test(cluster),
        ),
      "must be a comma-separated list of cluster label values",
    ),
  HYPERSHELL_WEB_VERSION: z
    .string()
    .trim()
    .optional()
    .transform((value) =>
      value === undefined || value === "" ? undefined : value,
    ),
  HYPERSHELL_WEB_BUILD_TIME: z
    .string()
    .trim()
    .optional()
    .transform((value) =>
      value === undefined || value === "" ? undefined : value,
    ),
  HYPERSHELL_WEB_BUILD_TIME_FILE: z.string().trim().min(1).optional(),
  SESSION_SECRET: z
    .string()
    .regex(/^[0-9a-f]{64}$/iu, "must be a 64-character hex string (32 bytes)")
    .optional(),
  SESSION_DATABASE_DIR: z
    .string()
    .trim()
    .min(1)
    .default(DEFAULT_SESSION_DATABASE_DIR),
  SESSION_TTL_SECONDS: z.coerce
    .number()
    .int()
    .min(60)
    .max(86_400)
    .default(28_800),
  STATIC_ROOT: z
    .string()
    .trim()
    .min(1)
    .default(path.resolve(process.cwd(), "../build/client")),
});

/** Resolved tracing configuration, present only when a collector is configured. */
export interface TracingConfig {
  collectorEndpoint: string;
  sampleRatio: number;
  serviceName: string;
  tracesEndpoint: string;
}

export interface ServerConfig {
  apiOrigin: string;
  apiTimeoutMs: number;
  /**
   * Interval between background API build-version refreshes, in milliseconds.
   * Always populated by loadConfig; optional so test fixtures may omit it and
   * take DEFAULT_API_VERSION_REFRESH_INTERVAL_MS.
   */
  apiVersionRefreshIntervalMs?: number;
  githubApiOrigin?: string;
  githubOrgGate?: string;
  githubUsernameAllowlist?: string;
  host: string;
  logLevel: z.infer<typeof configSchema>["LOG_LEVEL"];
  nodeEnv: z.infer<typeof configSchema>["NODE_ENV"];
  oidcClientId?: string;
  oidcIssuer?: string;
  oidcPostLogoutRedirectUri?: string;
  oidcRedirectUri?: string;
  port: number;
  prometheusQueryTimeoutMs: number;
  prometheusUrl: string;
  prometheusNamespace?: string;
  clusterPrometheusUrl?: string;
  clusterPrometheusTokenFile?: string;
  clusterPrometheusCaFile?: string;
  costClusters?: string[];
  costPrometheusCaFile?: string;
  costPrometheusTokenFile?: string;
  costPrometheusUrl?: string;
  costRateCardFile?: string;
  /** Present only when OIDC is enabled; no-auth mode never reads it. */
  sessionDatabase?: SessionDatabaseConfig;
  sessionSecret?: Buffer;
  sessionTtlSeconds: number;
  staticRoot: string;
  tracing?: TracingConfig;
  /** Console build version stamped into the image at build time. */
  webVersion: string;
  /** Console build time stamped into the image at build time. */
  webBuildTime: string;
}

/**
 * Configuration handed to the untrusted browser. This is an allowlist: only
 * values safe to reveal to a client appear here. The collector endpoint,
 * origins, session secret, and OIDC settings never cross this boundary. Build
 * versions are non-sensitive build identification, so they are allowed.
 */
export interface BrowserRuntimeConfig {
  /** API server build version, relayed from its metadata endpoint. */
  apiVersion: string;
  tracing: {
    /**
     * Fraction of browser-rooted traces to record, 0..1. It mirrors the BFF
     * sample ratio so the browser trace root and the BFF agree on each trace,
     * and is 0 when tracing is disabled so the browser records nothing the BFF
     * cannot relay.
     */
    sampleRatio: number;
  };
  /** Web console build version stamped into the image at build time. */
  webVersion: string;
  /** Web console build time stamped into the image at build time. */
  webBuildTime: string;
}

/** Projects the server config down to the allowlist the browser may read. */
export function browserRuntimeConfig(
  config: ServerConfig,
  apiVersion = "unknown",
): BrowserRuntimeConfig {
  return {
    apiVersion,
    tracing: { sampleRatio: config.tracing?.sampleRatio ?? 0 },
    webVersion: config.webVersion,
    webBuildTime: config.webBuildTime,
  };
}

/** Derives the OTLP/HTTP traces URL from a collector base endpoint. */
function tracesEndpointFor(collectorEndpoint: string): string {
  return `${collectorEndpoint.replace(/\/+$/u, "")}/v1/traces`;
}

/**
 * Images built by Konflux receive the full 40-character commit sha, while the
 * identity menu shows the short form operators type into git commands.
 * Anything that is not a full sha (local short shas, dev strings) is kept
 * as-is.
 */
export function shortSha(version: string): string {
  return /^[0-9a-f]{40}$/iu.test(version) ? version.slice(0, 7) : version;
}

export function loadConfig(
  environment: NodeJS.ProcessEnv = process.env,
): ServerConfig {
  const result = configSchema.safeParse(environment);
  if (!result.success) {
    const problems = result.error.issues.map(
      (issue) => `${issue.path.join(".") || "configuration"}: ${issue.message}`,
    );
    throw new Error(
      `Invalid web-console BFF configuration: ${problems.join("; ")}`,
    );
  }

  if (
    (result.data.CLUSTER_PROMETHEUS_TOKEN_FILE ||
      result.data.CLUSTER_PROMETHEUS_CA_FILE) &&
    !result.data.CLUSTER_PROMETHEUS_URL?.startsWith("https://")
  ) {
    throw new Error(
      "CLUSTER_PROMETHEUS_URL must be HTTPS when metrics credential files are configured",
    );
  }

  if (
    (result.data.COST_PROMETHEUS_TOKEN_FILE ||
      result.data.COST_PROMETHEUS_CA_FILE) &&
    !result.data.COST_PROMETHEUS_URL?.startsWith("https://")
  ) {
    throw new Error(
      "COST_PROMETHEUS_URL must be HTTPS when metrics credential files are configured",
    );
  }

  if (result.data.OIDC_ISSUER) {
    const oidcProblems: string[] = [];
    if (!result.data.OIDC_CLIENT_ID) {
      oidcProblems.push("OIDC_CLIENT_ID is required when OIDC_ISSUER is set");
    }
    if (!result.data.SESSION_SECRET) {
      oidcProblems.push("SESSION_SECRET is required when OIDC_ISSUER is set");
    }
    if (oidcProblems.length > 0) {
      throw new Error(
        `Invalid web-console BFF configuration: ${oidcProblems.join("; ")}`,
      );
    }
  }

  let sessionDatabase: SessionDatabaseConfig | undefined;
  if (result.data.OIDC_ISSUER) {
    try {
      sessionDatabase = readSessionDatabaseConfig(
        result.data.SESSION_DATABASE_DIR,
      );
    } catch (error) {
      throw new Error(
        `Invalid web-console BFF configuration: SESSION_DATABASE_DIR: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
    }
  }

  return {
    apiOrigin: result.data.HYPERSHELL_API_ORIGIN,
    apiTimeoutMs: result.data.HYPERSHELL_API_TIMEOUT_MS,
    apiVersionRefreshIntervalMs:
      result.data.HYPERSHELL_API_VERSION_REFRESH_INTERVAL_MS,
    githubApiOrigin: result.data.GITHUB_API_ORIGIN,
    githubOrgGate: result.data.GITHUB_ORG_GATE,
    githubUsernameAllowlist: result.data.GITHUB_USERNAME_ALLOWLIST,
    host: result.data.HOST,
    logLevel: result.data.LOG_LEVEL,
    nodeEnv: result.data.NODE_ENV,
    oidcClientId: result.data.OIDC_CLIENT_ID,
    oidcIssuer: result.data.OIDC_ISSUER,
    oidcPostLogoutRedirectUri: result.data.OIDC_POST_LOGOUT_REDIRECT_URI,
    oidcRedirectUri: result.data.OIDC_REDIRECT_URI,
    port: result.data.PORT,
    prometheusQueryTimeoutMs: result.data.PROMETHEUS_QUERY_TIMEOUT_MS,
    prometheusUrl: result.data.PROMETHEUS_URL,
    prometheusNamespace: result.data.PROMETHEUS_NAMESPACE,
    clusterPrometheusUrl: result.data.CLUSTER_PROMETHEUS_URL,
    clusterPrometheusTokenFile: result.data.CLUSTER_PROMETHEUS_TOKEN_FILE,
    clusterPrometheusCaFile: result.data.CLUSTER_PROMETHEUS_CA_FILE,
    costClusters: result.data.COST_CLUSTERS,
    costPrometheusCaFile: result.data.COST_PROMETHEUS_CA_FILE,
    costPrometheusTokenFile: result.data.COST_PROMETHEUS_TOKEN_FILE,
    costPrometheusUrl: result.data.COST_PROMETHEUS_URL,
    costRateCardFile: result.data.COST_RATE_CARD_FILE,
    sessionDatabase,
    sessionSecret: result.data.SESSION_SECRET
      ? Buffer.from(result.data.SESSION_SECRET, "hex")
      : undefined,
    sessionTtlSeconds: result.data.SESSION_TTL_SECONDS,
    staticRoot: path.resolve(result.data.STATIC_ROOT),
    tracing: result.data.OTEL_EXPORTER_OTLP_ENDPOINT
      ? {
          collectorEndpoint: result.data.OTEL_EXPORTER_OTLP_ENDPOINT,
          sampleRatio: result.data.OTEL_TRACES_SAMPLE_RATIO,
          serviceName: result.data.OTEL_SERVICE_NAME,
          tracesEndpoint: tracesEndpointFor(
            result.data.OTEL_EXPORTER_OTLP_ENDPOINT,
          ),
        }
      : undefined,
    webVersion: shortSha(result.data.HYPERSHELL_WEB_VERSION ?? "unknown"),
    // Build time is a human-readable timestamp, not a commit sha, so it is
    // relayed as-is rather than passed through shortSha(). An explicit env value
    // wins; otherwise the image-stamped build-time file is read (OBS-SLI-09),
    // falling back to "unknown" only when neither is present.
    webBuildTime:
      result.data.HYPERSHELL_WEB_BUILD_TIME ??
      readStampedBuildTime(result.data.HYPERSHELL_WEB_BUILD_TIME_FILE) ??
      "unknown",
  };
}
