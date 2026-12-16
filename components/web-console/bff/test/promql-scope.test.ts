import { describe, expect, it } from "vitest";

import { addSeriesMatchers } from "../src/promql-scope.js";

const instance = 'hypershell_instance="inst-b"';

// Verifies: OBS-GMD-09.03
describe("addSeriesMatchers", () => {
  it("adds the matcher to bare and labeled selectors inside aggregations", () => {
    expect(
      addSeriesMatchers(
        "sum(max by (hypershell_cluster_id) (gateway_sandbox_idle))",
        [instance],
      ),
    ).toBe(
      `sum(max by (hypershell_cluster_id) (gateway_sandbox_idle{${instance}}))`,
    );
    expect(
      addSeriesMatchers(
        'sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total{gateway_namespace=~"openshell-a|openshell-b"}))',
        [instance],
      ),
    ).toBe(
      `sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total{gateway_namespace=~"openshell-a|openshell-b",${instance}}))`,
    );
  });

  it("scopes each operand of or and of binary expressions", () => {
    expect(
      addSeriesMatchers(
        'count by (namespace) (increase(openshell_server_grpc_requests_total{method!~"Peer.*"}[7d]) > 0) or count by (namespace) (increase(openshell_server_http_requests_total[7d]) > 0)',
        [instance],
      ),
    ).toBe(
      `count by (namespace) (increase(openshell_server_grpc_requests_total{method!~"Peer.*",${instance}}[7d]) > 0) or count by (namespace) (increase(openshell_server_http_requests_total{${instance}}[7d]) > 0)`,
    );
    expect(
      addSeriesMatchers(
        "sum(increase(gateway_sandbox_lifetime_seconds_sum[1d])) / sum(increase(gateway_sandbox_lifetime_seconds_count[1d]))",
        [instance],
      ),
    ).toBe(
      `sum(increase(gateway_sandbox_lifetime_seconds_sum{${instance}}[1d])) / sum(increase(gateway_sandbox_lifetime_seconds_count{${instance}}[1d]))`,
    );
  });

  it("leaves functions, label lists, numbers, strings, and ranges alone", () => {
    expect(
      addSeriesMatchers(
        "histogram_quantile(0.95, sum by (le) (increase(gateway_sandbox_lifetime_seconds_bucket[7d])))",
        [instance],
      ),
    ).toBe(
      `histogram_quantile(0.95, sum by (le) (increase(gateway_sandbox_lifetime_seconds_bucket{${instance}}[7d])))`,
    );
    expect(
      addSeriesMatchers(
        "histogram_quantile(0.50, sum(rate(hypershell_reconciliation_lag_seconds_bucket[5m])) by (le))",
        [instance],
      ),
    ).toBe(
      `histogram_quantile(0.50, sum(rate(hypershell_reconciliation_lag_seconds_bucket{${instance}}[5m])) by (le))`,
    );
    expect(
      addSeriesMatchers(
        'sum(reconcile_outcomes_total{outcome="failed",reason="a or b {x}"}) / ignoring(outcome) group_left sum(up offset 5m) > bool 1e-3',
        [instance],
      ),
    ).toBe(
      `sum(reconcile_outcomes_total{outcome="failed",reason="a or b {x}",${instance}}) / ignoring(outcome) group_left sum(up{${instance}} offset 5m) > bool 1e-3`,
    );
    expect(
      addSeriesMatchers("avg_over_time(sum(up)[24h:1h])", [instance]),
    ).toBe(`avg_over_time(sum(up{${instance}})[24h:1h])`);
  });

  it("scopes selectors without a metric name", () => {
    expect(addSeriesMatchers('{__name__="up"}', [instance])).toBe(
      `{__name__="up",${instance}}`,
    );
    expect(addSeriesMatchers("up{}", [instance])).toBe(`up{${instance}}`);
  });

  it("returns the query unchanged without matchers", () => {
    expect(addSeriesMatchers("sum(up)", [])).toBe("sum(up)");
  });

  it("rejects matchers that could widen or break the query", () => {
    for (const matcher of [
      'hypershell_instance=~".*"',
      'hypershell_instance!="inst-b"',
      "hypershell_instance=inst-b",
      'bad-label="inst-b"',
      '="inst-b"',
      'hypershell_instance="inst-b"} or up{x="y"',
    ]) {
      expect(() => addSeriesMatchers("up", [matcher])).toThrow(
        "Invalid PromQL scope matcher",
      );
    }
  });

  it("rejects malformed queries", () => {
    expect(() => addSeriesMatchers('up{job="x}', [instance])).toThrow(
      "Unterminated string",
    );
    expect(() => addSeriesMatchers("sum(up[5m)", [instance])).toThrow(
      "Unbalanced brackets",
    );
  });
});
