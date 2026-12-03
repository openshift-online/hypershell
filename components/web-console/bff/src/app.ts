import { createHash, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import path from "node:path";

import compress from "@fastify/compress";
import helmet from "@fastify/helmet";
import fastifyStatic from "@fastify/static";
import Fastify, {
  type FastifyBaseLogger,
  type FastifyInstance,
  type FastifyReply,
  type FastifyRequest,
  LogController,
} from "fastify";

import {
  AUTH_DENIED_PAGE_HTML,
  endSession,
  registerAuth,
  respondSessionStoreUnavailable,
} from "./auth.js";
import { queryAuthorizedGatewayInventory } from "./authorized-gateway-metrics.js";
import { createRateCardSource, type RateCardSource } from "./cost-rate-card.js";
import { registerCostRoutes } from "./cost-routes.js";
import { hasDashboardAdminRole } from "./roles.js";
import {
  browserRuntimeConfig,
  type BrowserRuntimeConfig,
  DEFAULT_API_VERSION_REFRESH_INTERVAL_MS,
  type ServerConfig,
  shortSha,
} from "./config.js";
import { queryApiReliability } from "./metrics-api-reliability.js";
import { queryAdoptionMetrics } from "./metrics-adoption.js";
import { queryAuthorizedGatewayMetrics } from "./authorized-gateway-metrics.js";
import { queryControlPlaneReconciliation } from "./metrics-control-plane-reconciliation.js";
import { queryResourceReadiness } from "./metrics-resource-readiness.js";
import { queryCertificateHealth } from "./metrics-certificate-health.js";
import { queryOidcClientSync } from "./metrics-oidc-client-sync.js";
import { queryGatewayMetrics } from "./metrics-gateways.js";
import {
  queryHomepagePlatformOverview,
  queryHomepageSummary,
} from "./homepage.js";
import { queryClusterCpu } from "./metrics-cluster-cpu.js";
import { queryClusterMemory } from "./metrics-cluster-memory.js";
import { queryGatewayProvisionDuration } from "./metrics-gateway-provision-duration.js";
import { queryGatewayProvisionOutcomes } from "./metrics-gateway-provision-outcomes.js";
import { queryGatewaySandboxes } from "./metrics-gateway-sandboxes.js";
import { queryUsageGatewayMetrics } from "./metrics-usage-gateways.js";
import { queryUsageSandboxLifetime } from "./metrics-usage-sandbox-lifetime.js";
import { queryUsageSandboxMetrics } from "./metrics-usage-sandboxes.js";
import { queryPlatformInventory } from "./metrics-platform-inventory.js";
import { queryRegisteredUsers } from "./metrics-registered-users.js";
import { queryClusterPods } from "./metrics-cluster-pods.js";
import { queryClusterNodes } from "./metrics-cluster-nodes.js";
import {
  type SessionRepository,
  SessionStoreUnavailableError,
} from "./session-store.js";
import { tokenExpired } from "./tokens.js";
import {
  disabledTracing,
  type BffTracing,
  type ProxyOutcome,
} from "./tracing.js";
import { docsRouteNames, routePaths, routes } from "../../shared/routes.js";

const correlationHeader = "x-hypershell-correlation-id";
const validCorrelationId =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/iu;
const forwardedRequestHeaders = [
  "accept",
  "content-type",
  "if-match",
  "if-none-match",
] as const;
const forwardedResponseHeaders = [
  "cache-control",
  "content-type",
  "etag",
  "location",
  "pragma",
  "retry-after",
] as const;

function dashboardRange(request: FastifyRequest): 7 | 30 {
  const query = request.query as { range?: unknown };
  return query.range === "30" ? 30 : 7;
}

declare module "fastify" {
  interface FastifyRequest {
    correlationId: string;
  }
}

const applicationRoutePatterns = Object.values(routes).map((pattern) => {
  // Every route parameter (":gatewayId", ":policyId", ...) matches one segment.
  const source = `${pattern.startsWith("/") ? "^" : "^/"}${pattern.replace(
    /:[A-Za-z][A-Za-z0-9]*/gu,
    "[^/]+",
  )}/?$`;
  return new RegExp(source, "u");
});

function isApplicationRoute(pathname: string): boolean {
  return (
    pathname === "/" ||
    applicationRoutePatterns.some((pattern) => pattern.test(pathname))
  );
}

// The public docs routes (WEB-UDOC-01/02), matched on the normalized request
// path: the WHATWG URL parser resolves "." and ".." segments, including their
// percent-encoded forms, before this check, so "/docs/../gateways" and
// "/docs/%2e%2e/gateways" are checked as the gateway list route. A trailing slash is
// accepted as for every application route, so "/docs/" is the docs home.
const publicDocsPaths = new Set(
  docsRouteNames.flatMap((name) => [routePaths[name], `${routePaths[name]}/`]),
);

export function isPublicDocsRoute(pathname: string): boolean {
  return publicDocsPaths.has(pathname);
}

/** Public web app manifest path (WEB-TERM-11). */
export const webAppManifestPath = "/manifest.webmanifest";

// The hsctl terminal worker script (WEB-TERM-10). Vite emits the dedicated
// worker as a self-contained, content-hashed asset with this name.
const hsctlWorkerAssetPattern = /^\/assets\/hsctl-worker-[A-Za-z0-9_-]+\.js$/u;

/**
 * CSP for the hsctl terminal worker script response. A dedicated worker takes
 * its policy from its own script response, so only the worker may compile
 * WebAssembly; the SPA document policy never allows it (WEB-SEC-01). No policy
 * allows 'unsafe-eval'.
 */
export const hsctlWorkerContentSecurityPolicy =
  "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";

/**
 * Login URL that returns the browser to `requestUrl` after sign-in. The root
 * path needs no return_to; over-long paths are dropped by /auth/login.
 */
function loginUrlFor(requestUrl: string): string {
  return requestUrl === "/"
    ? "/auth/login"
    : `/auth/login?return_to=${encodeURIComponent(requestUrl)}`;
}

const DASHBOARD_HOST_PREFIX = "dashboard.";

function isDashboardHost(hostHeader: string | undefined): boolean {
  if (typeof hostHeader !== "string") {
    return false;
  }

  const host = hostHeader.split(":")[0] ?? "";
  return host.startsWith(DASHBOARD_HOST_PREFIX);
}

function consoleRedirectForDashboardHost(request: FastifyRequest): string {
  const hostHeader = request.headers.host ?? "";
  const [, port] = hostHeader.split(":");
  const host = hostHeader.split(":")[0] ?? "";
  const portSuffix = port ? `:${port}` : "";

  if (host.startsWith(DASHBOARD_HOST_PREFIX)) {
    const rest = host.slice(DASHBOARD_HOST_PREFIX.length);
    return `${request.protocol}://console.${rest}${portSuffix}/`;
  }

  return "/";
}

function requiresDashboardAdminAccess(pathname: string): boolean {
  return (
    pathname === routePaths.dashboardProvisioning ||
    pathname === routePaths.dashboardInventory ||
    pathname === routePaths.dashboardReliability ||
    pathname === routePaths.dashboardAdoption ||
    pathname === routePaths.metrics
  );
}

function proxyBody(
  method: string,
  body: unknown,
): string | Uint8Array | undefined {
  if (["GET", "HEAD"].includes(method) || body === undefined) {
    return undefined;
  }
  if (typeof body === "string" || body instanceof Uint8Array) {
    return body;
  }
  return JSON.stringify(body);
}

const runtimeConfigMetaName = "hypershell-runtime-config";
// Caps the version probe independently of apiTimeoutMs (30s by default) so an
// API that accepts the socket but stalls cannot hold the BFF back from
// listening (startup) or tie up the refresh timer.
const API_VERSION_PROBE_TIMEOUT_MS = 2_000;

function escapeHtmlAttribute(value: string): string {
  return value
    .replace(/&/gu, "&amp;")
    .replace(/</gu, "&lt;")
    .replace(/>/gu, "&gt;")
    .replace(/"/gu, "&quot;");
}

/**
 * Injects the allowlisted browser runtime config as a <meta> tag in the head, so
 * the SPA reads operator settings (such as the trace sample ratio) without an
 * inline script that would need a CSP hash. Only the browserRuntimeConfig
 * projection is serialized; server-only config never reaches the client. The tag
 * lands after the opening head, or after the opening html when a document has no
 * head, so it is always present in the document the browser parses.
 */
function injectRuntimeConfig(
  document: string,
  config: BrowserRuntimeConfig,
): string {
  const meta = `<meta name="${runtimeConfigMetaName}" content="${escapeHtmlAttribute(
    JSON.stringify(config),
  )}">`;
  if (/<head\b[^>]*>/iu.test(document)) {
    return document.replace(/<head\b[^>]*>/iu, (head) => `${head}${meta}`);
  }
  if (/<html\b[^>]*>/iu.test(document)) {
    return document.replace(/<html\b[^>]*>/iu, (html) => `${html}${meta}`);
  }
  return `${meta}${document}`;
}

interface ApiMetadata {
  version?: unknown;
}

/**
 * Fetches the API server's build version from its public metadata endpoint
 * (GET /api/hypershell) so it can be relayed to the browser through the runtime
 * config. Called once at startup and then periodically to pick up api-server
 * rollouts without a BFF restart. Version display must never gate BFF readiness,
 * so this never throws; an indeterminate result (unreachable, non-OK, or no
 * version field) resolves to `null` (WEB-TRC-06 best-effort precedent) and the
 * caller decides how to represent it -- "unknown" at startup, or keeping the
 * last known value on a refresh so a transient blip cannot clobber a good
 * display. The probe gets its own short timeout rather than the proxy timeout.
 */
async function fetchApiVersion(
  config: ServerConfig,
  log: FastifyBaseLogger,
): Promise<string | null> {
  try {
    const response = await fetch(`${config.apiOrigin}/api/hypershell`, {
      signal: AbortSignal.timeout(
        Math.min(config.apiTimeoutMs, API_VERSION_PROBE_TIMEOUT_MS),
      ),
    });
    if (!response.ok) {
      log.warn(
        { apiOrigin: config.apiOrigin, statusCode: response.status },
        "API metadata endpoint returned a non-OK status; could not determine API version",
      );
      return null;
    }
    const metadata = (await response.json()) as ApiMetadata;
    if (typeof metadata.version !== "string" || metadata.version.length === 0) {
      log.warn(
        "API metadata response has no version field; could not determine API version",
      );
      return null;
    }
    return shortSha(metadata.version);
  } catch (error) {
    log.warn(
      { apiOrigin: config.apiOrigin, err: error },
      "API metadata endpoint unreachable; could not determine API version",
    );
    return null;
  }
}

function inlineScriptHashes(document: string): string[] {
  return cspHashes(
    document,
    /<script\b(?![^>]*\bsrc=)[^>]*>([\s\S]*?)<\/script>/giu,
  );
}

function inlineStyleHashes(document: string): string[] {
  return cspHashes(document, /<style\b[^>]*>([\s\S]*?)<\/style>/giu);
}

function cspHashes(document: string, pattern: RegExp): string[] {
  const hashes = new Set<string>();
  for (const match of document.matchAll(pattern)) {
    const body = match[1];
    if (body) {
      hashes.add(
        `'sha256-${createHash("sha256").update(body).digest("base64")}'`,
      );
    }
  }
  return [...hashes];
}

function singleHeaderValue(
  value: string | string[] | undefined,
): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function outcomeForStatus(statusCode: number): ProxyOutcome {
  if (statusCode >= 500) {
    return "server_error";
  }
  if (statusCode >= 400) {
    return "client_error";
  }
  return "success";
}

export const SERVER_REQUEST_TIMEOUT_MS = 30_000;
export const SERVER_CONNECTION_TIMEOUT_MS = 31_000;

export async function buildApp(
  config: ServerConfig,
  tracing: BffTracing = disabledTracing,
  rateCards: RateCardSource = createRateCardSource(config.costRateCardFile),
  sessionRepository?: SessionRepository,
): Promise<FastifyInstance> {
  const indexPath = path.join(config.staticRoot, "index.html");

  const app = Fastify({
    bodyLimit: 1_048_576,
    connectionTimeout: SERVER_CONNECTION_TIMEOUT_MS,
    keepAliveTimeout: 72_000,
    logController: new LogController({ disableRequestLogging: true }),
    logger: {
      level: config.logLevel,
      redact: {
        paths: [
          "req.headers.authorization",
          "req.headers.cookie",
          "res.headers.set-cookie",
        ],
        censor: "[REDACTED]",
      },
    },
    requestTimeout: SERVER_REQUEST_TIMEOUT_MS,
    trustProxy: config.nodeEnv !== "development" || !!config.oidcIssuer,
  });

  // The index template is read once; only the injected runtime-config meta tag
  // (which carries the API build version) changes over the pod's lifetime.
  const indexTemplate = await readFile(indexPath, "utf8");
  const renderIndex = (version: string): string =>
    injectRuntimeConfig(indexTemplate, browserRuntimeConfig(config, version));

  // Probed once at startup; `null` (indeterminate) degrades to "unknown" here.
  // A background timer re-probes every apiVersionRefreshIntervalMs and
  // re-renders the served document in place when the build changes, so an
  // api-server rollout is reflected within minutes without restarting the BFF.
  let currentApiVersion = (await fetchApiVersion(config, app.log)) ?? "unknown";
  let indexDocument = renderIndex(currentApiVersion);

  // The runtime config rides in a <meta> tag, not an inline <script>, so the
  // version value never affects the CSP script hashes -- compute them once from
  // the initial render; later re-renders only swap the meta content.
  const scriptHashes = inlineScriptHashes(indexDocument);
  const styleHashes = inlineStyleHashes(AUTH_DENIED_PAGE_HTML);

  const refreshApiVersion = async (): Promise<void> => {
    const next = await fetchApiVersion(config, app.log);
    // `null` means the probe could not determine a version this cycle; keep the
    // last known value rather than regressing a good display to "unknown".
    if (next === null || next === currentApiVersion) {
      return;
    }
    app.log.info(
      { previousVersion: currentApiVersion, currentVersion: next },
      "API build version changed; refreshing runtime config",
    );
    currentApiVersion = next;
    indexDocument = renderIndex(currentApiVersion);
  };

  const versionRefreshTimer = setInterval(() => {
    void refreshApiVersion();
  }, config.apiVersionRefreshIntervalMs ?? DEFAULT_API_VERSION_REFRESH_INTERVAL_MS);
  // Do not let the refresh timer keep the event loop (or a test process) alive.
  versionRefreshTimer.unref();
  app.addHook("onClose", (_instance, done) => {
    clearInterval(versionRefreshTimer);
    rateCards.close();
    done();
  });

  app.decorateRequest("correlationId", "");

  app.addHook("onRequest", async (request, reply) => {
    const supplied = request.headers[correlationHeader];
    request.correlationId =
      typeof supplied === "string" && validCorrelationId.test(supplied)
        ? supplied
        : randomUUID();
    reply.header(correlationHeader, request.correlationId);
  });

  await app.register(helmet, {
    contentSecurityPolicy: {
      directives: {
        defaultSrc: ["'none'"],
        baseUri: ["'none'"],
        connectSrc: ["'self'"],
        fontSrc: ["'self'"],
        formAction: ["'self'"],
        frameAncestors: ["'none'"],
        imgSrc: ["'self'", "data:"],
        objectSrc: ["'none'"],
        scriptSrc: ["'self'", ...scriptHashes],
        styleSrc: ["'self'", ...styleHashes],
        styleSrcAttr: ["'none'"],
        // The hsctl terminal runs in a same-origin dedicated worker, and the
        // installable app window reads the same-origin web app manifest
        // (WEB-TERM-10, WEB-TERM-11). The document never allows WebAssembly
        // compilation; only the worker script response does.
        workerSrc: ["'self'"],
        manifestSrc: ["'self'"],
        // The BFF serves plain HTTP behind the deployment TLS terminator.
        // HTTPS already blocks mixed active content, while this directive
        // breaks direct local HTTP use in WebKit by upgrading relative assets.
        upgradeInsecureRequests: null,
      },
    },
    crossOriginEmbedderPolicy: false,
    referrerPolicy: { policy: "no-referrer" },
  });

  app.addHook("onSend", async (request, reply) => {
    reply.header(
      "Permissions-Policy",
      "camera=(), geolocation=(), microphone=(), payment=(), usb=()",
    );
    if (
      (request.method === "GET" || request.method === "HEAD") &&
      hsctlWorkerAssetPattern.test(
        new URL(request.url, "http://bff.invalid").pathname,
      )
    ) {
      reply.header("Content-Security-Policy", hsctlWorkerContentSecurityPolicy);
    }
  });

  app.addHook("onResponse", async (request, reply) => {
    request.log.info(
      {
        method: request.method,
        correlationId: request.correlationId,
        requestId: request.id,
        route: request.routeOptions.url,
        statusCode: reply.statusCode,
      },
      "request complete",
    );
  });

  await app.register(compress, {
    global: true,
    threshold: 1024,
  });

  if (config.oidcIssuer) {
    await registerAuth(
      app,
      config,
      sessionRepository === undefined ? {} : { sessionRepository },
    );

    // CSRF protection for mutating requests. The browser-set Fetch Metadata
    // header Sec-Fetch-Site is authoritative and cannot be forged by page
    // script, so it is checked first: same-origin and user-initiated (none)
    // requests are allowed, anything cross-site is rejected. This holds even
    // when the Origin header is absent or the literal string "null" -- Firefox
    // sends Origin: null on same-origin beacons under the no-referrer policy
    // this app sets, which the Origin/Host comparison alone would reject and so
    // silently drop legitimate same-origin browser telemetry (WEB-TRC-02).
    // For non-browser clients that omit Fetch Metadata (such as curl), fall
    // back to comparing the Origin host to the Host header; a missing Origin is
    // allowed through.
    app.addHook("onRequest", async (request, reply) => {
      if (!["POST", "PATCH", "PUT", "DELETE"].includes(request.method)) {
        return;
      }

      const rejectForbidden = () => {
        reply.code(403);
        reply.send({ error: "Forbidden", statusCode: 403 });
      };

      const secFetchSite = request.headers["sec-fetch-site"];
      if (typeof secFetchSite === "string") {
        if (secFetchSite !== "same-origin" && secFetchSite !== "none") {
          rejectForbidden();
        }
        return;
      }

      const origin = request.headers.origin;
      if (typeof origin === "string") {
        try {
          const originHost = new URL(origin).host;
          const requestHost = request.headers.host;
          if (!requestHost || originHost !== requestHost) {
            rejectForbidden();
          }
        } catch {
          rejectForbidden();
        }
      }
    });

    // Auth enforcement: redirect unauthenticated browser navigations to the
    // login page. Health, auth, and asset endpoints remain public. The SPA
    // document for a declared docs route and the web app manifest are public
    // too (WEB-UDOC-02, WEB-TERM-11): the document is identical for every
    // reader and discloses no protected data, and every /api/* request keeps
    // its session, CSRF, and authorization checks.
    app.addHook("onRequest", async (request, reply) => {
      const pathname = new URL(request.url, "http://bff.invalid").pathname;
      if (
        pathname.startsWith("/auth/") ||
        pathname.startsWith("/health/") ||
        pathname.startsWith("/assets/") ||
        pathname === webAppManifestPath
      ) {
        return;
      }
      if (
        (request.method === "GET" || request.method === "HEAD") &&
        isPublicDocsRoute(pathname)
      ) {
        return;
      }
      if (request.method === "GET" && isApplicationRoute(pathname)) {
        const accessToken = request.session.get("accessToken");
        if (!accessToken) {
          reply.redirect(loginUrlFor(request.url));
          return;
        }
        if (
          requiresDashboardAdminAccess(pathname) &&
          !hasDashboardAdminRole(request.session.get("roles") ?? [])
        ) {
          reply.redirect(
            pathname === "/" && isDashboardHost(request.headers.host)
              ? consoleRedirectForDashboardHost(request)
              : "/",
          );
          return;
        }
      }
    });
  }

  await app.register(fastifyStatic, {
    root: path.join(config.staticRoot, "assets"),
    prefix: "/assets/",
    decorateReply: false,
    immutable: true,
    maxAge: "1y",
    index: false,
    // Serve a build-time .br or .gz sibling when one exists, so the large
    // hsctl.wasm runtime is not compressed on every request (CLI-WASM-05).
    preCompressed: true,
    redirect: false,
  });

  // The web app manifest is emitted at the client build root by the console
  // build. Browsers fetch a manifest without credentials, so it is served
  // without a session (WEB-TERM-11). It is not content-hashed, so it is
  // revalidated rather than cached as immutable.
  const webAppManifest = await readFile(
    path.join(config.staticRoot, "manifest.webmanifest"),
    "utf8",
  ).catch((error: unknown) => {
    app.log.warn(
      { err: error },
      "web app manifest is missing from the static root; /manifest.webmanifest returns 404",
    );
    return undefined;
  });

  app.get(webAppManifestPath, async (_request, reply) => {
    if (webAppManifest === undefined) {
      reply.code(404);
      return { error: "Not Found", statusCode: 404 };
    }
    reply.header("Cache-Control", "no-cache");
    return reply
      .type("application/manifest+json; charset=utf-8")
      .send(webAppManifest);
  });

  app.get("/health/live", async (_request, reply) => {
    reply.header("Cache-Control", "no-store");
    return { status: "ok" };
  });

  app.get("/health/ready", async (_request, reply) => {
    reply.header("Cache-Control", "no-store");
    // Readiness stays "ready" regardless of telemetry delivery -- tracing is
    // best-effort and must never gate serving (WEB-TRC-06) -- but the bounded
    // delivery-health snapshot rides along so span-export and relay losses are
    // observable rather than silently swallowed.
    // An invalid cost rate card fails readiness (WEB-COST-03) so a bad
    // ConfigMap is caught at rollout instead of serving wrong estimates.
    if (rateCards.current().status === "invalid") {
      reply.code(503);
      return { status: "not-ready", reason: "cost-rate-card-invalid" };
    }
    // The session store gates readiness while it is unreachable or its schema
    // is not migrated (SEC-OIDC-16.04). /health/live never depends on it.
    if (app.sessionStoreReady && !(await app.sessionStoreReady())) {
      reply.code(503);
      return { status: "not-ready", reason: "session-store-unavailable" };
    }
    return { status: "ready", tracing: tracing.deliveryHealth() };
  });

  const sendApplication = (
    request: FastifyRequest,
    reply: {
      header(name: string, value: string): unknown;
      redirect(location: string): unknown;
      type(value: string): { send(payload: string): unknown };
    },
  ) => {
    const pathname = new URL(request.url, "http://bff.invalid").pathname;
    // Dashboard admin enforcement applies only when OIDC is configured. In
    // no-auth dev mode (OIDC_ISSUER unset) the operational dashboard is open.
    if (
      config.oidcIssuer &&
      requiresDashboardAdminAccess(pathname) &&
      !hasDashboardAdminRole(request.session.get("roles") ?? [])
    ) {
      return reply.redirect(
        pathname === "/" && isDashboardHost(request.headers.host)
          ? consoleRedirectForDashboardHost(request)
          : "/",
      );
    }

    reply.header("Cache-Control", "no-store");
    // A HEAD request (public docs routes only) gets the headers, no body.
    return reply
      .type("text/html; charset=utf-8")
      .send(request.method === "HEAD" ? "" : indexDocument);
  };

  // Signals the browser to re-authenticate at the IdP. The SPA's API transport
  // turns this into a full-page redirect to /auth/login rather than surfacing a
  // generic error for an expired or revoked session.
  const respondReauth = (reply: {
    code(statusCode: number): unknown;
    header(name: string, value: string): unknown;
  }) => {
    reply.header("WWW-Authenticate", 'Bearer error="invalid_token"');
    reply.header("Cache-Control", "no-store");
    reply.code(401);
    return {
      error: "reauth_required",
      login_url: "/auth/login",
      statusCode: 401,
    };
  };

  const requireDashboardMetricsAccess = async (
    request: FastifyRequest,
    reply: FastifyReply,
  ) => {
    reply.header("Cache-Control", "no-store");
    if (!config.oidcIssuer) {
      return;
    }
    if (!request.session.get("accessToken")) {
      return reply.send(respondReauth(reply));
    }
    if (!hasDashboardAdminRole(request.session.get("roles") ?? [])) {
      return reply.code(403).send({ error: "Forbidden", statusCode: 403 });
    }
  };

  const requireOperationalMetricsAccess = async (
    request: FastifyRequest,
    reply: FastifyReply,
  ) => {
    reply.header("Cache-Control", "no-store");
    if (!config.oidcIssuer) {
      return;
    }
    if (!request.session.get("accessToken")) {
      return reply.send(respondReauth(reply));
    }
  };

  // Same-origin browser telemetry ingest. The browser exporter posts OTLP/HTTP
  // JSON here; the BFF validates it and relays it to the configured collector,
  // keeping the collector origin out of the browser and reusing the session and
  // CSRF controls the other state-changing routes rely on (WEB-TRC-02). The
  // global 1 MiB body limit bounds the payload.
  app.post("/telemetry/v1/traces", async (request, reply) => {
    reply.header("Cache-Control", "no-store");
    if (config.oidcIssuer && !request.session.get("accessToken")) {
      reply.code(401);
      return { error: "Unauthorized", statusCode: 401 };
    }
    const result = await tracing.ingestTraces(request.body);
    if (result === "rejected") {
      reply.code(400);
      return { error: "Bad Request", statusCode: 400 };
    }
    // "accepted" and "unavailable" are both success from the browser's view:
    // telemetry is best-effort and must never surface a collector outage.
    reply.code(202);
    return { status: "accepted" };
  });

  app.get(
    "/api/homepage/summary",
    { preHandler: requireOperationalMetricsAccess },
    async (request) => {
      return queryHomepageSummary(
        config.apiOrigin,
        config.oidcIssuer ? request.session.get("accessToken") : undefined,
        config.apiTimeoutMs,
      );
    },
  );

  app.get(
    "/api/homepage/platform-overview",
    { preHandler: requireDashboardMetricsAccess },
    async (request) => {
      return queryHomepagePlatformOverview(
        config.apiOrigin,
        config.oidcIssuer ? request.session.get("accessToken") : undefined,
        config.apiTimeoutMs,
        config.prometheusUrl,
        config.prometheusQueryTimeoutMs,
        config.prometheusNamespace,
      );
    },
  );

  app.get(
    "/api/metrics/gateways",
    { preHandler: requireOperationalMetricsAccess },
    async (request, reply) => {
      try {
        if (
          config.oidcIssuer &&
          !hasDashboardAdminRole(request.session.get("roles") ?? [])
        ) {
          return await queryAuthorizedGatewayMetrics(
            config.apiOrigin,
            request.session.get("accessToken"),
            config.apiTimeoutMs,
          );
        }
        return await queryGatewayMetrics(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn({ err: error }, "gateway metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  const usageScope = async (
    request: FastifyRequest,
    accessToken: string | undefined,
  ): Promise<{
    activeSandboxes: number;
    namespaces: readonly string[];
    totalGateways: number;
  }> => {
    const inventory = await queryAuthorizedGatewayInventory(
      config.apiOrigin,
      accessToken,
      config.apiTimeoutMs,
    );
    return {
      activeSandboxes: inventory.activeSandboxes,
      namespaces: inventory.namespaces,
      totalGateways: inventory.total,
    };
  };

  // Returns a usable access token, refreshing it through the shared session
  // store when it is within the skew window. Undefined means the session is
  // gone and the caller signals re-authentication. A store failure throws
  // SessionStoreUnavailableError; callers answer it with a 503.
  const freshAccessToken = async (
    request: FastifyRequest,
    reply: FastifyReply,
  ): Promise<string | undefined> => {
    if (!config.oidcIssuer) {
      return undefined;
    }

    const accessToken = request.session.get("accessToken");
    if (accessToken === undefined) {
      return undefined;
    }
    if (!tokenExpired(request.session.get("expiresAt"))) {
      return accessToken;
    }
    if (app.refreshSession === undefined) {
      await endSession(app, request, reply);
      return undefined;
    }
    const outcome = await app.refreshSession(request, accessToken, false);
    if (outcome.kind === "reauth") {
      await endSession(app, request, reply);
      return undefined;
    }
    return outcome.accessToken;
  };

  // Maps a session store failure inside a metrics route to the 503 response;
  // returns undefined for every other error so the route keeps its own mapping.
  const storeFailure = (error: unknown, reply: FastifyReply) =>
    error instanceof SessionStoreUnavailableError
      ? respondSessionStoreUnavailable(reply)
      : undefined;

  registerCostRoutes(app, {
    config,
    freshAccessToken,
    rateCards,
    requireAdmin: requireDashboardMetricsAccess,
    requireSignedIn: requireOperationalMetricsAccess,
    respondReauth,
    storeFailure,
  });

  app.get(
    "/api/metrics/usage/gateways",
    { preHandler: requireOperationalMetricsAccess },
    async (request, reply) => {
      try {
        const range = dashboardRange(request);
        const accessToken = await freshAccessToken(request, reply);
        if (config.oidcIssuer && accessToken === undefined) {
          return respondReauth(reply);
        }
        const isAdmin =
          !config.oidcIssuer ||
          hasDashboardAdminRole(request.session.get("roles") ?? []);
        const scope = await usageScope(request, accessToken);
        return await queryUsageGatewayMetrics(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          range,
          {
            currentGatewayCount: scope.totalGateways,
            currentGatewayNamespaces: scope.namespaces,
            namespaces: isAdmin ? undefined : scope.namespaces,
          },
        );
      } catch (error) {
        const storeUnavailable = storeFailure(error, reply);
        if (storeUnavailable !== undefined) {
          return storeUnavailable;
        }
        request.log.warn({ err: error }, "usage gateway metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/usage/sandboxes",
    { preHandler: requireOperationalMetricsAccess },
    async (request, reply) => {
      try {
        const range = dashboardRange(request);
        const accessToken = await freshAccessToken(request, reply);
        if (config.oidcIssuer && accessToken === undefined) {
          return respondReauth(reply);
        }
        const isAdmin =
          !config.oidcIssuer ||
          hasDashboardAdminRole(request.session.get("roles") ?? []);
        const scope = await usageScope(request, accessToken);
        return await queryUsageSandboxMetrics(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          range,
          {
            activeSandboxes: scope.activeSandboxes,
            namespaces: isAdmin ? undefined : scope.namespaces,
          },
        );
      } catch (error) {
        const storeUnavailable = storeFailure(error, reply);
        if (storeUnavailable !== undefined) {
          return storeUnavailable;
        }
        request.log.warn({ err: error }, "usage sandbox metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/usage/sandbox-lifetime",
    { preHandler: requireOperationalMetricsAccess },
    async (request, reply) => {
      try {
        const range = dashboardRange(request);
        const accessToken = await freshAccessToken(request, reply);
        if (config.oidcIssuer && accessToken === undefined) {
          return respondReauth(reply);
        }
        if (
          config.oidcIssuer &&
          !hasDashboardAdminRole(request.session.get("roles") ?? [])
        ) {
          const scope = await usageScope(request, accessToken);
          return await queryUsageSandboxLifetime(
            config.prometheusUrl,
            config.prometheusQueryTimeoutMs,
            range,
            scope.namespaces,
          );
        }
        return await queryUsageSandboxLifetime(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          range,
        );
      } catch (error) {
        const storeUnavailable = storeFailure(error, reply);
        if (storeUnavailable !== undefined) {
          return storeUnavailable;
        }
        request.log.warn(
          { err: error },
          "usage sandbox lifetime metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/cluster-memory",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryClusterMemory(
          {
            url: config.clusterPrometheusUrl ?? config.prometheusUrl,
            tokenFile: config.clusterPrometheusTokenFile,
            caFile: config.clusterPrometheusCaFile,
          },
          config.prometheusQueryTimeoutMs,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn({ err: error }, "cluster memory metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/cluster-cpu",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryClusterCpu(
          {
            url: config.clusterPrometheusUrl ?? config.prometheusUrl,
            tokenFile: config.clusterPrometheusTokenFile,
            caFile: config.clusterPrometheusCaFile,
          },
          config.prometheusQueryTimeoutMs,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn({ err: error }, "cluster CPU metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/cluster-pods",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryClusterPods(
          {
            url: config.clusterPrometheusUrl ?? config.prometheusUrl,
            tokenFile: config.clusterPrometheusTokenFile,
            caFile: config.clusterPrometheusCaFile,
          },
          config.prometheusQueryTimeoutMs,
        );
      } catch (error) {
        request.log.warn({ err: error }, "cluster pods metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/cluster-nodes",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryClusterNodes(
          {
            url: config.clusterPrometheusUrl ?? config.prometheusUrl,
            tokenFile: config.clusterPrometheusTokenFile,
            caFile: config.clusterPrometheusCaFile,
          },
          config.prometheusQueryTimeoutMs,
        );
      } catch (error) {
        request.log.warn({ err: error }, "cluster nodes metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/gateway-provision-duration",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryGatewayProvisionDuration(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "gateway provision duration metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/gateway-provision-outcomes",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryGatewayProvisionOutcomes(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "gateway provision outcomes metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/gateway-sandboxes",
    { preHandler: requireOperationalMetricsAccess },
    async (request, reply) => {
      try {
        if (
          config.oidcIssuer &&
          !hasDashboardAdminRole(request.session.get("roles") ?? [])
        ) {
          const authorizedMetrics = await queryAuthorizedGatewayMetrics(
            config.apiOrigin,
            request.session.get("accessToken"),
            config.apiTimeoutMs,
          );
          return { active_sandboxes: authorizedMetrics.activeSandboxes };
        }
        return await queryGatewaySandboxes(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
          dashboardRange(request),
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "gateway sandbox metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/platform-inventory",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryPlatformInventory(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "platform inventory metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/registered-users",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryRegisteredUsers(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "registered user metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/adoption",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryAdoptionMetrics(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
          config.prometheusNamespace,
        );
      } catch (error) {
        request.log.warn({ err: error }, "adoption metrics query failed");
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/api-reliability",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryApiReliability(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "API reliability metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/control-plane-reconciliation",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryControlPlaneReconciliation(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "control-plane reconciliation metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/resource-readiness",
    { preHandler: requireDashboardMetricsAccess },
    async () =>
      queryResourceReadiness(
        {
          url: config.clusterPrometheusUrl ?? config.prometheusUrl,
          tokenFile: config.clusterPrometheusTokenFile,
          caFile: config.clusterPrometheusCaFile,
        },
        config.prometheusQueryTimeoutMs,
        config.prometheusUrl,
      ),
  );

  app.get(
    "/api/metrics/certificate-health",
    { preHandler: requireDashboardMetricsAccess },
    async (request, reply) => {
      try {
        return await queryCertificateHealth(
          config.prometheusUrl,
          config.prometheusQueryTimeoutMs,
        );
      } catch (error) {
        request.log.warn(
          { err: error },
          "certificate health metrics query failed",
        );
        reply.code(502);
        return { error: "Metrics unavailable", statusCode: 502 };
      }
    },
  );

  app.get(
    "/api/metrics/oidc-client-sync",
    { preHandler: requireDashboardMetricsAccess },
    async () =>
      queryOidcClientSync(
        config.prometheusUrl,
        config.prometheusQueryTimeoutMs,
      ),
  );

  app.all("/api/*", async (request, reply) => {
    // Start one BFF server span per proxied request. It continues a valid
    // inbound W3C context and yields the validated upstream context to set on
    // the API request, so browser, BFF, and API join one trace (WEB-TRC-04,
    // WEB-TRC-05). A malformed inbound value is never forwarded: only the
    // span-derived context reaches upstream.
    const span = tracing.startProxySpan({
      correlationId: request.correlationId,
      method: request.method,
      // Pass the path without its query string; the tracing adapter renders a
      // bounded route template from it, so no query value or raw id is recorded.
      path: request.url.split("?")[0] ?? request.url,
      traceparent: singleHeaderValue(request.headers.traceparent),
      tracestate: singleHeaderValue(request.headers.tracestate),
    });
    // The span ends in the finally block with the outcome recorded here, so a
    // tracing failure never changes the proxy result (WEB-TRC-09).
    let spanOutcome: ProxyOutcome = "server_error";
    let spanStatusCode = 500;
    const recordOutcome = (statusCode: number) => {
      spanOutcome = outcomeForStatus(statusCode);
      spanStatusCode = statusCode;
    };

    try {
      const incoming = new URL(request.url, "http://bff.invalid");
      const target = new URL(
        `${incoming.pathname}${incoming.search}`,
        config.apiOrigin,
      );
      const headers = new Headers();
      for (const header of forwardedRequestHeaders) {
        const value = request.headers[header];
        if (typeof value === "string") {
          headers.set(header, value);
        }
      }
      headers.set(correlationHeader, request.correlationId);
      // Audit client IP (SEC-AUD-05): the BFF calls the API server with the
      // user's token, so the actor is correct, but without X-Forwarded-For the
      // API server records the BFF pod as the client. Forward the originating
      // client address (request.ip, resolved by Fastify trustProxy) so the API
      // server, trusting the BFF pod range (--audit-trusted-proxies), records
      // the real client in source.ip. The inbound X-Forwarded-For is not copied
      // (it is not in forwardedRequestHeaders), so this is the only, trusted hop.
      if (request.ip) {
        headers.set("x-forwarded-for", request.ip);
      }
      const upstreamTrace = span.upstream();
      if (upstreamTrace) {
        headers.set("traceparent", upstreamTrace.traceparent);
        if (upstreamTrace.tracestate) {
          headers.set("tracestate", upstreamTrace.tracestate);
        }
      }

      let refreshed = false;
      let forwardedAccessToken: string | undefined;

      // Ensure a valid access token before forwarding (proactive refresh).
      // Refresh goes through the shared session store so concurrent requests
      // on every replica share one token exchange (SEC-OIDC-15).
      if (config.oidcIssuer) {
        let accessToken = request.session.get("accessToken");
        const expiresAt = request.session.get("expiresAt");
        if (!accessToken) {
          await endSession(app, request, reply);
          recordOutcome(401);
          return respondReauth(reply);
        }
        if (tokenExpired(expiresAt)) {
          if (!app.refreshSession) {
            await endSession(app, request, reply);
            recordOutcome(401);
            return respondReauth(reply);
          }
          let outcome: Awaited<ReturnType<typeof app.refreshSession>>;
          try {
            outcome = await app.refreshSession(request, accessToken, false);
          } catch (error) {
            if (error instanceof SessionStoreUnavailableError) {
              request.log.warn("session store unavailable during refresh");
              recordOutcome(503);
              return respondSessionStoreUnavailable(reply);
            }
            throw error;
          }
          if (outcome.kind === "reauth") {
            await endSession(app, request, reply);
            recordOutcome(401);
            return respondReauth(reply);
          }
          refreshed = outcome.accessToken !== accessToken;
          accessToken = outcome.accessToken;
        }
        forwardedAccessToken = accessToken;
        headers.set("authorization", `Bearer ${accessToken}`);
      }

      // Perform the upstream request with its own timeout and downstream-abort
      // wiring, so it can be retried once after a reactive refresh.
      const runUpstream = async (): Promise<Response> => {
        const controller = new AbortController();
        const timeoutReason = new Error("Upstream API request timed out");
        const timeout = setTimeout(() => {
          controller.abort(timeoutReason);
        }, config.apiTimeoutMs);
        const abortDownstream = () => {
          controller.abort();
        };
        request.raw.once("aborted", abortDownstream);
        try {
          return await fetch(target, {
            body: proxyBody(request.method, request.body),
            headers,
            method: request.method,
            redirect: "manual",
            signal: controller.signal,
          });
        } catch (error) {
          if (error === timeoutReason) {
            const timeout504 = new Error("Upstream API request timed out");
            timeout504.name = "UpstreamTimeout";
            throw timeout504;
          }
          throw error;
        } finally {
          clearTimeout(timeout);
          request.raw.off("aborted", abortDownstream);
        }
      };

      try {
        let upstream = await runUpstream();

        // Reactive refresh: a token we believed valid was rejected upstream
        // (clock skew, revocation, or key rotation). When another request or
        // replica already refreshed the session, the stored token is used
        // without an exchange; otherwise refresh once and retry.
        if (
          config.oidcIssuer &&
          upstream.status === 401 &&
          !refreshed &&
          forwardedAccessToken !== undefined &&
          app.refreshSession
        ) {
          let outcome: Awaited<ReturnType<typeof app.refreshSession>>;
          try {
            outcome = await app.refreshSession(
              request,
              forwardedAccessToken,
              true,
            );
          } catch (error) {
            if (error instanceof SessionStoreUnavailableError) {
              request.log.warn("session store unavailable during refresh");
              recordOutcome(503);
              return respondSessionStoreUnavailable(reply);
            }
            throw error;
          }
          if (outcome.kind === "fresh") {
            headers.set("authorization", `Bearer ${outcome.accessToken}`);
            upstream = await runUpstream();
          }
        }

        if (config.oidcIssuer && upstream.status === 401) {
          await endSession(app, request, reply);
          recordOutcome(401);
          return respondReauth(reply);
        }

        for (const header of forwardedResponseHeaders) {
          const value = upstream.headers.get(header);
          if (value !== null) {
            reply.header(header, value);
          }
        }
        reply.code(upstream.status);
        recordOutcome(upstream.status);
        if (request.method === "HEAD" || upstream.status === 204) {
          return await reply.send();
        }
        return await reply.send(Buffer.from(await upstream.arrayBuffer()));
      } catch (error) {
        if (error instanceof Error && error.name === "UpstreamTimeout") {
          reply.code(504);
          spanOutcome = "timeout";
          spanStatusCode = 504;
          return {
            error: "Gateway Timeout",
            statusCode: 504,
          };
        }
        throw error;
      }
    } finally {
      span.end(spanOutcome, spanStatusCode);
    }
  });

  app.setNotFoundHandler(async (request, reply) => {
    const pathname = new URL(request.url, "http://localhost").pathname;
    // HEAD is answered like GET only for the public docs routes, so link
    // checkers that send HEAD see a refusal link as present (WEB-UDOC-02).
    if (
      (request.method === "GET" && isApplicationRoute(pathname)) ||
      (request.method === "HEAD" && isPublicDocsRoute(pathname))
    ) {
      return sendApplication(request, reply);
    }
    reply.code(404);
    return { error: "Not Found", statusCode: 404 };
  });

  app.setErrorHandler(async (error, request, reply) => {
    request.log.error({ err: error }, "request failed");
    const errorStatus =
      typeof error === "object" &&
      error !== null &&
      "statusCode" in error &&
      typeof error.statusCode === "number"
        ? error.statusCode
        : 500;
    reply.code(errorStatus >= 400 && errorStatus < 500 ? errorStatus : 500);
    return {
      error:
        reply.statusCode < 500 ? "Request failed" : "Internal Server Error",
      statusCode: reply.statusCode,
    };
  });

  return app;
}
