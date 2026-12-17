import { readFile } from "node:fs/promises";
import { request } from "node:https";

import { addSeriesMatchers } from "./promql-scope.js";

const metricsResponseLimit = 4 * 1024 * 1024;

/** Prefix of the settings that configure an authenticated metrics source. */
export type MetricsCredentialPrefix =
  | "CLUSTER_PROMETHEUS"
  | "COST_PROMETHEUS"
  | "FLEET_PROMETHEUS";

export type MetricsSource =
  | string
  | {
      url: string;
      tokenFile?: string;
      caFile?: string;
      /** Names the settings in credential errors. Defaults to CLUSTER_PROMETHEUS. */
      credentialPrefix?: MetricsCredentialPrefix;
      /**
       * Equality matchers added to every series selector of every query sent to
       * this source, for example the fleet instance matcher (OBS-GMD-09.03).
       */
      seriesMatchers?: readonly string[];
    };

/** A failed metrics request, without the query, URL, or credentials. */
export interface MetricsRequestFailure {
  /** The settings prefix of the source, or PROMETHEUS for an unnamed source. */
  source: MetricsCredentialPrefix | "PROMETHEUS";
  endpoint: "/api/v1/query" | "/api/v1/query_range";
  message: string;
}

export type MetricsFailureReporter = (failure: MetricsRequestFailure) => void;

let failureReporter: MetricsFailureReporter | undefined;

/**
 * Receive every failed metrics request. Callers can omit an optional value when
 * its query fails; the reporter keeps that failure visible in the server log.
 */
export function setMetricsFailureReporter(
  reporter: MetricsFailureReporter | undefined,
): void {
  failureReporter = reporter;
}

function reportFailure(
  source: MetricsSource,
  endpoint: MetricsRequestFailure["endpoint"],
  error: unknown,
): void {
  if (!failureReporter) return;
  const settings = typeof source === "string" ? { url: source } : source;
  const named =
    settings.credentialPrefix ??
    (settings.tokenFile || settings.caFile ? "CLUSTER_PROMETHEUS" : undefined);
  try {
    failureReporter({
      source: named ?? "PROMETHEUS",
      endpoint,
      message: error instanceof Error ? error.message : String(error),
    });
  } catch {
    // A broken reporter must not change the query result.
  }
}

async function readCredential(
  file: string,
  variable: `${MetricsCredentialPrefix}_${"TOKEN_FILE" | "CA_FILE"}`,
): Promise<string> {
  let value: string;
  try {
    value = (await readFile(file, "utf8")).trim();
  } catch (error) {
    const missing =
      error instanceof Error && "code" in error && error.code === "ENOENT";
    // Fixed labels identify the mount and failure without logging paths, values,
    // or the original filesystem error. Route handlers log this server-side.
    throw new Error(
      `Could not read metrics credentials: ${variable} is ${missing ? "missing" : "unreadable"}`,
    );
  }
  if (!value) {
    throw new Error(`Could not read metrics credentials: ${variable} is empty`);
  }
  if (variable.endsWith("_TOKEN_FILE") && !/^[a-z0-9._~+/=-]+$/iu.test(value)) {
    throw new Error(
      `Could not read metrics credentials: ${variable} has an invalid token format`,
    );
  }
  return value;
}

async function readBoundedResponse(response: Response): Promise<Response> {
  if (!response.ok) {
    await response.body?.cancel();
    return response;
  }
  const reader = response.body?.getReader() as
    ReadableStreamDefaultReader<Uint8Array> | undefined;
  if (!reader) return response;
  const chunks: Buffer[] = [];
  let size = 0;
  try {
    for (
      let part = await reader.read();
      !part.done;
      part = await reader.read()
    ) {
      const value = part.value;
      size += value.byteLength;
      if (size > metricsResponseLimit) {
        throw new Error("Metrics response too large");
      }
      chunks.push(Buffer.from(value));
    }
  } finally {
    try {
      await reader.cancel();
    } finally {
      reader.releaseLock();
    }
  }
  return new Response(Buffer.concat(chunks).toString("utf8"), {
    status: response.status,
  });
}

async function fetchPrometheusEndpoint(
  source: MetricsSource,
  endpoint: MetricsRequestFailure["endpoint"],
  params: Record<string, string>,
  signal: AbortSignal,
): Promise<Response> {
  try {
    const response = await requestPrometheusEndpoint(
      source,
      endpoint,
      params,
      signal,
    );
    if (!response.ok) {
      reportFailure(
        source,
        endpoint,
        new Error(`Metrics endpoint returned HTTP ${String(response.status)}`),
      );
    }
    return response;
  } catch (error) {
    reportFailure(source, endpoint, error);
    throw error;
  }
}

async function requestPrometheusEndpoint(
  source: MetricsSource,
  endpoint: MetricsRequestFailure["endpoint"],
  params: Record<string, string>,
  signal: AbortSignal,
): Promise<Response> {
  const settings = typeof source === "string" ? { url: source } : source;
  const url = new URL(endpoint, settings.url);
  for (const [key, value] of Object.entries(params)) {
    url.searchParams.set(
      key,
      key === "query" && settings.seriesMatchers
        ? addSeriesMatchers(value, settings.seriesMatchers)
        : value,
    );
  }
  if (!settings.tokenFile && !settings.caFile) {
    return readBoundedResponse(await fetch(url, { signal, redirect: "error" }));
  }
  if (url.protocol !== "https:" || url.username || url.password) {
    throw new Error(
      "Authenticated metrics require HTTPS without URL credentials",
    );
  }

  // Projected files can rotate. Read them for every request, not only at startup.
  const prefix = settings.credentialPrefix ?? "CLUSTER_PROMETHEUS";
  const token = settings.tokenFile
    ? await readCredential(settings.tokenFile, `${prefix}_TOKEN_FILE`)
    : undefined;
  const ca = settings.caFile
    ? await readCredential(settings.caFile, `${prefix}_CA_FILE`)
    : undefined;
  return new Promise<Response>((resolve, reject) => {
    const req = request(
      url,
      {
        agent: false,
        ca,
        rejectUnauthorized: true,
        signal,
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      },
      (res) => {
        if (res.statusCode !== 200) {
          res.destroy();
          reject(
            new Error(
              `Metrics endpoint returned HTTP ${String(res.statusCode)}`,
            ),
          );
          return;
        }
        const chunks: Buffer[] = [];
        let size = 0;
        res.on("data", (chunk: Buffer) => {
          size += chunk.length;
          if (size > metricsResponseLimit) {
            req.destroy();
            reject(new Error("Metrics response too large"));
            return;
          }
          chunks.push(chunk);
        });
        res.on("error", () => {
          reject(new Error("Metrics response failed"));
        });
        res.on("end", () => {
          resolve(new Response(Buffer.concat(chunks).toString("utf8")));
        });
      },
    );
    // Do not attach the original request or credential values to logged errors.
    req.on("error", () => {
      reject(
        new Error(
          signal.aborted
            ? "Prometheus query timed out"
            : "Metrics HTTPS request failed",
        ),
      );
    });
    req.end();
  });
}

/** Fetch an instant query without forwarding credentials to redirects or other sources. */
export async function fetchMetrics(
  source: MetricsSource,
  query: string,
  signal: AbortSignal,
): Promise<Response> {
  return fetchPrometheusEndpoint(source, "/api/v1/query", { query }, signal);
}

/** Fetch a range query without forwarding credentials to redirects or other sources. */
export async function fetchMetricsRange(
  source: MetricsSource,
  query: string,
  start: number,
  end: number,
  step: string,
  signal: AbortSignal,
): Promise<Response> {
  return fetchPrometheusEndpoint(
    source,
    "/api/v1/query_range",
    {
      end: String(end),
      query,
      start: String(start),
      step,
    },
    signal,
  );
}

export function namespaceSelector(
  namespace?: string,
  label = "namespace",
): string {
  if (!namespace) return "";
  if (
    !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u.test(namespace) ||
    namespace.length > 63
  ) {
    throw new Error("Invalid metrics namespace");
  }
  return `{${label}=${JSON.stringify(namespace)}}`;
}

export function namespaceSetSelector(
  namespaces?: readonly string[],
  label = "namespace",
): string {
  if (namespaces === undefined) {
    return "";
  }

  for (const namespace of namespaces) {
    if (
      !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u.test(namespace) ||
      namespace.length > 63
    ) {
      throw new Error("Invalid metrics namespace");
    }
  }

  if (namespaces.length === 0) {
    return `{${label}=""}`;
  }

  return `{${label}=~${JSON.stringify(namespaces.join("|"))}}`;
}

export function namespaceSetMatcher(
  namespaces?: readonly string[],
  label = "namespace",
): string {
  const selector = namespaceSetSelector(namespaces, label);
  return selector ? selector.slice(1, -1) : "";
}

/** Settings that choose the metrics source for control-plane and gateway series. */
export interface ControlPlaneMetricsSettings {
  prometheusUrl: string;
  prometheusNamespace?: string;
  fleetPrometheus?: {
    url: string;
    tokenFile?: string;
    caFile?: string;
    instanceLabel: string;
    instance: string;
  };
}

function fleetSource(
  fleet: NonNullable<ControlPlaneMetricsSettings["fleetPrometheus"]>,
): MetricsSource {
  return {
    url: fleet.url,
    tokenFile: fleet.tokenFile,
    caFile: fleet.caFile,
    credentialPrefix: "FLEET_PROMETHEUS",
    // The instance matcher replaces PROMETHEUS_NAMESPACE scoping and is added
    // to every selector of every query (OBS-GMD-09.03).
    seriesMatchers: [
      `${fleet.instanceLabel}=${JSON.stringify(fleet.instance)}`,
    ],
  };
}

/**
 * The metrics source for control-plane series (OBS-GMD-09): the fleet source
 * scoped to this instance when FLEET_PROMETHEUS_URL is set, and otherwise
 * PROMETHEUS_URL scoped by `k8s_namespace_name` (the control-plane OTLP
 * resource label) when PROMETHEUS_NAMESPACE is set. A failed fleet query is
 * never retried against PROMETHEUS_URL.
 */
export function controlPlaneMetricsSource(
  settings: ControlPlaneMetricsSettings,
): MetricsSource {
  if (settings.fleetPrometheus) return fleetSource(settings.fleetPrometheus);
  if (!settings.prometheusNamespace) return settings.prometheusUrl;
  return {
    url: settings.prometheusUrl,
    seriesMatchers: [
      `k8s_namespace_name=${JSON.stringify(
        validNamespace(settings.prometheusNamespace),
      )}`,
    ],
  };
}

/**
 * The metrics source for gateway-native series (OBS-GMD-09): the fleet source
 * scoped to this instance when FLEET_PROMETHEUS_URL is set, and otherwise
 * PROMETHEUS_URL. Gateway series carry the gateway namespace, not the instance
 * namespace, so only caller scoping applies on PROMETHEUS_URL.
 */
export function gatewayMetricsSource(
  settings: ControlPlaneMetricsSettings,
): MetricsSource {
  if (settings.fleetPrometheus) return fleetSource(settings.fleetPrometheus);
  return settings.prometheusUrl;
}

function validNamespace(namespace: string): string {
  if (
    !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u.test(namespace) ||
    namespace.length > 63
  ) {
    throw new Error("Invalid metrics namespace");
  }
  return namespace;
}
