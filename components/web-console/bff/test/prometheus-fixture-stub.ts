import { readFileSync } from "node:fs";
import { createServer, type Server } from "node:http";

import {
  evaluatePromql,
  type EvaluatedSample,
  type FixtureSeries,
} from "./promql-eval.js";

/**
 * A Prometheus stub that evaluates each query against fixture series with the
 * test-only evaluator (OBS-GMD-10). Range queries return the instant result at
 * every step. A query form the evaluator cannot read answers HTTP 500 and is
 * recorded in `unsupported`, so tests can assert that none was sent.
 */
export interface FixturePrometheus {
  close: () => Promise<void>;
  origin: string;
  queries: string[];
  unsupported: string[];
}

interface SharedFixtureFile {
  metric: string;
  series: { labels: Record<string, string>; value: number }[];
}

/**
 * The shared active-sandbox fixture that the BFF and fleet-dashboard tests
 * evaluate (OBS-GMD-10.01).
 */
export function sharedActiveSandboxFixture(): FixtureSeries[] {
  const file = JSON.parse(
    readFileSync(
      new URL(
        "../../../../tests/fixtures/metrics/active-sandbox-replicas.json",
        import.meta.url,
      ),
      "utf8",
    ),
  ) as SharedFixtureFile;
  return file.series.map((entry) => ({
    labels: { __name__: file.metric, ...entry.labels },
    value: entry.value,
  }));
}

function rangeTimestamps(url: URL): number[] {
  const start = Number(url.searchParams.get("start"));
  const end = Number(url.searchParams.get("end"));
  const step = Number.parseInt(url.searchParams.get("step") ?? "", 10);
  if (
    !Number.isFinite(start) ||
    !Number.isFinite(end) ||
    !Number.isFinite(step) ||
    step <= 0
  ) {
    return [];
  }
  const timestamps: number[] = [];
  for (let timestamp = start; timestamp <= end; timestamp += step) {
    timestamps.push(timestamp);
  }
  return timestamps;
}

export async function startFixturePrometheus(
  series: readonly FixtureSeries[],
): Promise<FixturePrometheus> {
  const queries: string[] = [];
  const unsupported: string[] = [];
  const server: Server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    if (
      url.pathname !== "/api/v1/query" &&
      url.pathname !== "/api/v1/query_range"
    ) {
      response.statusCode = 404;
      response.end("not found");
      return;
    }
    const query = url.searchParams.get("query") ?? "";
    queries.push(query);
    response.setHeader("content-type", "application/json");
    let samples: EvaluatedSample[];
    try {
      samples = evaluatePromql(query, series);
    } catch {
      unsupported.push(query);
      response.statusCode = 500;
      response.end("unsupported query");
      return;
    }
    if (url.pathname === "/api/v1/query_range") {
      const timestamps = rangeTimestamps(url);
      response.end(
        JSON.stringify({
          status: "success",
          data: {
            resultType: "matrix",
            result: samples.map((sample) => ({
              metric: sample.labels,
              values: timestamps.map((timestamp) => [
                timestamp,
                String(sample.value),
              ]),
            })),
          },
        }),
      );
      return;
    }
    response.end(
      JSON.stringify({
        status: "success",
        data: {
          resultType: "vector",
          result: samples.map((sample) => ({
            metric: sample.labels,
            value: [1704067200, String(sample.value)],
          })),
        },
      }),
    );
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (address === null || typeof address === "string") {
    throw new Error("expected tcp listener address");
  }
  return {
    close: () =>
      new Promise<void>((resolve) => {
        server.closeAllConnections();
        server.close(() => {
          resolve();
        });
      }),
    origin: `http://127.0.0.1:${String(address.port)}`,
    queries,
    unsupported,
  };
}
