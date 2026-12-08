import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { browserRuntimeConfig, loadConfig, shortSha } from "../src/config.js";

describe("loadConfig", () => {
  it("validates and normalizes trusted runtime configuration", () => {
    const config = loadConfig({
      HOST: "127.0.0.1",
      HYPERSHELL_API_ORIGIN: "https://api.example.test/",
      HYPERSHELL_API_TIMEOUT_MS: "5000",
      LOG_LEVEL: "warn",
      NODE_ENV: "production",
      PORT: "8081",
      STATIC_ROOT: "./public",
    });

    expect(config.apiOrigin).toBe("https://api.example.test");
    expect(config.apiTimeoutMs).toBe(5000);
    expect(config.host).toBe("127.0.0.1");
    expect(config.port).toBe(8081);
    expect(pathIsAbsolute(config.staticRoot)).toBe(true);
  });

  it("fails closed without echoing invalid values", () => {
    expect(() => loadConfig({ PORT: "secret-invalid-port" })).toThrow(
      /Invalid web-console BFF configuration/,
    );
    expect(() => loadConfig({ PORT: "secret-invalid-port" })).not.toThrow(
      /secret-invalid-port/,
    );
  });

  it("rejects an API URL that is not an origin", () => {
    expect(() =>
      loadConfig({ HYPERSHELL_API_ORIGIN: "https://api.example.test/v1" }),
    ).toThrow(/HYPERSHELL_API_ORIGIN/u);
  });

  it("rejects a Prometheus URL that is not an origin", () => {
    expect(() =>
      loadConfig({ PROMETHEUS_URL: "http://127.0.0.1:9090/metrics" }),
    ).toThrow(/PROMETHEUS_URL/u);
  });

  it("normalizes the Prometheus origin", () => {
    const config = loadConfig({
      PROMETHEUS_URL: "http://127.0.0.1:9090/",
      STATIC_ROOT: "./public",
    });

    expect(config.prometheusUrl).toBe("http://127.0.0.1:9090");
  });

  it("accepts a custom Prometheus query timeout", () => {
    const config = loadConfig({
      PROMETHEUS_QUERY_TIMEOUT_MS: "15000",
      STATIC_ROOT: "./public",
    });

    expect(config.prometheusQueryTimeoutMs).toBe(15_000);
  });

  it("defaults the Prometheus query timeout to ten seconds", () => {
    const config = loadConfig({ STATIC_ROOT: "./public" });

    expect(config.prometheusQueryTimeoutMs).toBe(10_000);
  });

  it("leaves tracing disabled when no collector endpoint is set", () => {
    const config = loadConfig({ STATIC_ROOT: "./public" });

    expect(config.tracing).toBeUndefined();
  });

  it("derives the OTLP traces endpoint and sampling from configuration", () => {
    const config = loadConfig({
      OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.example.test:4318/",
      OTEL_SERVICE_NAME: "web-console-bff",
      OTEL_TRACES_SAMPLE_RATIO: "0.25",
      STATIC_ROOT: "./public",
    });

    expect(config.tracing).toEqual({
      collectorEndpoint: "http://collector.example.test:4318/",
      sampleRatio: 0.25,
      serviceName: "web-console-bff",
      tracesEndpoint: "http://collector.example.test:4318/v1/traces",
    });
  });

  it("defaults the service name and sample ratio when only the endpoint is set", () => {
    const config = loadConfig({
      OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.example.test:4318",
      STATIC_ROOT: "./public",
    });

    expect(config.tracing?.serviceName).toBe("hypershell-web-console-bff");
    expect(config.tracing?.sampleRatio).toBe(1);
    expect(config.tracing?.tracesEndpoint).toBe(
      "http://collector.example.test:4318/v1/traces",
    );
  });

  it("rejects an out-of-range trace sample ratio", () => {
    expect(() =>
      loadConfig({
        OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.example.test:4318",
        OTEL_TRACES_SAMPLE_RATIO: "5",
        STATIC_ROOT: "./public",
      }),
    ).toThrow(/OTEL_TRACES_SAMPLE_RATIO/u);
  });

  it("defaults GitHub org-gate settings to unset", () => {
    const config = loadConfig({ STATIC_ROOT: "./public" });

    expect(config.githubOrgGate).toBeUndefined();
    expect(config.githubUsernameAllowlist).toBeUndefined();
    expect(config.githubApiOrigin).toBe("https://api.github.com");
  });

  it("loads the GitHub org gate and allowlist from the environment", () => {
    const config = loadConfig({
      GITHUB_ORG_GATE: "openshift-online",
      GITHUB_USERNAME_ALLOWLIST: "alice,bob",
      STATIC_ROOT: "./public",
    });

    expect(config.githubOrgGate).toBe("openshift-online");
    expect(config.githubUsernameAllowlist).toBe("alice,bob");
  });

  it("treats a blank GitHub org gate as unset", () => {
    const config = loadConfig({
      GITHUB_ORG_GATE: "  ",
      STATIC_ROOT: "./public",
    });

    expect(config.githubOrgGate).toBeUndefined();
  });
});

describe("shortSha", () => {
  it("truncates a full commit sha to the short form", () => {
    expect(shortSha("c05eb79c0123456789abcdef0123456789abcdef")).toBe(
      "c05eb79",
    );
  });

  it("keeps non-sha version strings as-is", () => {
    expect(shortSha("c05eb79")).toBe("c05eb79");
    expect(shortSha("v1.2.3")).toBe("v1.2.3");
    expect(shortSha("unknown")).toBe("unknown");
  });
});

describe("browserRuntimeConfig", () => {
  it("mirrors the configured sample ratio to the browser allowlist", () => {
    const config = loadConfig({
      OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.example.test:4318",
      OTEL_TRACES_SAMPLE_RATIO: "0.25",
      STATIC_ROOT: "./public",
    });

    expect(browserRuntimeConfig(config)).toEqual({
      apiVersion: "unknown",
      tracing: { sampleRatio: 0.25 },
      webVersion: "unknown",
      webBuildTime: "unknown",
    });
  });

  it("samples nothing in the browser when tracing is disabled", () => {
    const config = loadConfig({ STATIC_ROOT: "./public" });

    expect(browserRuntimeConfig(config)).toEqual({
      apiVersion: "unknown",
      tracing: { sampleRatio: 0 },
      webVersion: "unknown",
      webBuildTime: "unknown",
    });
  });

  it("relays the API version and the stamped console version and build time", () => {
    const config = loadConfig({
      HYPERSHELL_WEB_VERSION: "def5678",
      HYPERSHELL_WEB_BUILD_TIME: "2026-11-19 20:00:00 UTC",
      STATIC_ROOT: "./public",
    });

    expect(browserRuntimeConfig(config, "abc1234")).toEqual({
      apiVersion: "abc1234",
      tracing: { sampleRatio: 0 },
      webVersion: "def5678",
      webBuildTime: "2026-11-19 20:00:00 UTC",
    });
  });

  it("defaults the console version to unknown when unset or blank", () => {
    expect(loadConfig({ STATIC_ROOT: "./public" }).webVersion).toBe("unknown");
    expect(
      loadConfig({ HYPERSHELL_WEB_VERSION: "  ", STATIC_ROOT: "./public" })
        .webVersion,
    ).toBe("unknown");
  });

  it("defaults the console build time to unknown when unset or blank", () => {
    expect(loadConfig({ STATIC_ROOT: "./public" }).webBuildTime).toBe(
      "unknown",
    );
    expect(
      loadConfig({ HYPERSHELL_WEB_BUILD_TIME: "  ", STATIC_ROOT: "./public" })
        .webBuildTime,
    ).toBe("unknown");
  });

  it("reads the console build time from the image-stamped file", () => {
    const dir = mkdtempSync(join(tmpdir(), "hypershell-build-time-"));
    const file = join(dir, ".build-time");
    try {
      writeFileSync(file, "2026-11-19T20:00:00Z\n");
      expect(
        loadConfig({
          HYPERSHELL_WEB_BUILD_TIME_FILE: file,
          STATIC_ROOT: "./public",
        }).webBuildTime,
      ).toBe("2026-11-19T20:00:00Z");

      // An explicit env value wins over the stamped file.
      expect(
        loadConfig({
          HYPERSHELL_WEB_BUILD_TIME: "override-value",
          HYPERSHELL_WEB_BUILD_TIME_FILE: file,
          STATIC_ROOT: "./public",
        }).webBuildTime,
      ).toBe("override-value");
    } finally {
      rmSync(dir, { force: true, recursive: true });
    }
  });

  it("falls back to unknown when the build-time file is missing", () => {
    expect(
      loadConfig({
        HYPERSHELL_WEB_BUILD_TIME_FILE: join(
          tmpdir(),
          "hypershell-build-time-does-not-exist",
        ),
        STATIC_ROOT: "./public",
      }).webBuildTime,
    ).toBe("unknown");
  });

  it("exposes no server-only configuration to the browser", () => {
    const config = loadConfig({
      GITHUB_ORG_GATE: "openshift-online",
      OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.example.test:4318",
      SESSION_SECRET: "a".repeat(64),
      STATIC_ROOT: "./public",
    });

    const serialized = JSON.stringify(browserRuntimeConfig(config));
    expect(serialized).not.toContain("collector.example.test");
    expect(serialized).not.toContain("a".repeat(64));
    expect(serialized).not.toContain("openshift-online");
    expect(Object.keys(browserRuntimeConfig(config)).sort()).toEqual([
      "apiVersion",
      "tracing",
      "webBuildTime",
      "webVersion",
    ]);
  });
});

describe("HSCTL_DOWNLOAD_BASE_URL", () => {
  const releaseUrl =
    "https://github.com/openshift-online/hypershell/releases/download/release-bundle-20261124T203545000000Z-aa9866485a32d393";

  // Verifies: WEB-UDOC-08, WEB-UDOC-08.02
  it("relays a valid release download URL through the runtime allowlist", () => {
    const config = loadConfig({
      HSCTL_DOWNLOAD_BASE_URL: `${releaseUrl}/`,
      STATIC_ROOT: "./public",
    });

    expect(config.hsctlDownloadBaseUrl).toBe(releaseUrl);
    expect(browserRuntimeConfig(config)).toEqual({
      apiVersion: "unknown",
      hsctl_download_base_url: releaseUrl,
      tracing: { sampleRatio: 0 },
      webBuildTime: "unknown",
      webVersion: "unknown",
    });
  });

  // Verifies: WEB-UDOC-08.03
  it("omits the setting from the runtime allowlist when unset or blank", () => {
    for (const value of [undefined, "", "   "]) {
      const config = loadConfig({
        ...(value === undefined ? {} : { HSCTL_DOWNLOAD_BASE_URL: value }),
        STATIC_ROOT: "./public",
      });
      expect(config.hsctlDownloadBaseUrl).toBeUndefined();
      expect(browserRuntimeConfig(config)).not.toHaveProperty(
        "hsctl_download_base_url",
      );
    }
  });

  // Verifies: WEB-UDOC-08
  it.each([
    ["an HTTP URL", "http://github.com/openshift-online/hypershell/releases"],
    ["a relative path", "/releases/download/v1"],
    ["a query", `${releaseUrl}?tag=latest`],
    ["a fragment", `${releaseUrl}#assets`],
    ["credentials", "https://user:secret@example.com/releases/download/v1"],
    ["a non-URL", "not a url"],
    ["an embedded line feed", "https://example.com/rel\nease/v1"],
    ["an embedded tab", "https://example.com/rel\tease/v1"],
    ["an embedded space", "https://example.com/rel ease/v1"],
    ["a control character", "https://example.com/rel\u0007ease/v1"],
    ["a bidirectional override", "https://example.com/rel\u202Eease/v1"],
    ["a zero-width space", "https://example.com/rel\u200Bease/v1"],
    ["a missing authority slash pair", "https:example.com/rel/v1"],
    ["a single authority slash", "https:/example.com/rel/v1"],
    ["three authority slashes", "https:///example.com/rel/v1"],
    ["backslash separators", "https:\\\\example.com\\rel\\v1"],
    ["a backslash in the path", "https://example.com/rel\\v1"],
    ["an empty userinfo", "https://@example.com/rel/v1"],
    ["an empty user and password", "https://:@example.com/rel/v1"],
  ])("fails startup for %s", (_label, value) => {
    expect(() =>
      loadConfig({ HSCTL_DOWNLOAD_BASE_URL: value, STATIC_ROOT: "./public" }),
    ).toThrow(/HSCTL_DOWNLOAD_BASE_URL/u);
  });
});

describe("COST_CENTER_LOOKUP_URL", () => {
  const lookupUrl = "https://finance.example.com/cost-centers?team=a#top";

  // Verifies: WEB-PSA-10, WEB-PSA-10.01
  it("relays a valid lookup URL as written", () => {
    const config = loadConfig({
      COST_CENTER_LOOKUP_URL: lookupUrl,
      STATIC_ROOT: "./public",
    });

    expect(config.costCenterLookupUrl).toBe(lookupUrl);
    expect(browserRuntimeConfig(config)).toEqual({
      apiVersion: "unknown",
      cost_center_lookup_url: lookupUrl,
      tracing: { sampleRatio: 0 },
      webBuildTime: "unknown",
      webVersion: "unknown",
    });
  });

  // Verifies: WEB-PSA-10
  it("keeps a trailing slash and a query directly after the host", () => {
    for (const value of [
      "https://finance.example.com/cost-centers/",
      "https://finance.example.com?team=a",
    ]) {
      const config = loadConfig({
        COST_CENTER_LOOKUP_URL: value,
        STATIC_ROOT: "./public",
      });
      expect(config.costCenterLookupUrl).toBe(value);
    }
  });

  // Verifies: WEB-PSA-10.02
  it("omits the setting from the runtime allowlist when unset or blank", () => {
    for (const value of [undefined, "", "   "]) {
      const config = loadConfig({
        ...(value === undefined ? {} : { COST_CENTER_LOOKUP_URL: value }),
        STATIC_ROOT: "./public",
      });
      expect(config.costCenterLookupUrl).toBeUndefined();
      expect(browserRuntimeConfig(config)).not.toHaveProperty(
        "cost_center_lookup_url",
      );
    }
  });

  // Verifies: WEB-PSA-10, WEB-PSA-10.03
  it.each([
    ["an HTTP URL", "http://finance.example.com/cost-centers"],
    ["a missing authority slash pair", "https:finance.example.com"],
    ["a single authority slash", "https:/finance.example.com"],
    ["three authority slashes", "https:///finance.example.com"],
    ["credentials", "https://user:pw@finance.example.com"],
    ["an empty userinfo", "https://@finance.example.com"],
    ["an embedded space", "https://finance.example.com/cost centers"],
    ["an embedded tab", "https://finance.example.com/cost\tcenters"],
    ["an embedded line feed", "https://finance.example.com/cost\ncenters"],
    ["a control character", "https://finance.example.com/cost\u0007"],
    ["a bidirectional override", "https://finance.example.com/\u202Ecost"],
    ["a zero-width space", "https://finance.example.com/\u200Bcost"],
    ["a backslash in the path", "https://finance.example.com/cost\\centers"],
    ["backslash separators", "https:\\\\finance.example.com\\cost"],
    ["a relative path", "/cost-centers"],
    ["a non-URL", "not a url"],
  ])("fails startup for %s", (_label, value) => {
    expect(() =>
      loadConfig({ COST_CENTER_LOOKUP_URL: value, STATIC_ROOT: "./public" }),
    ).toThrow(/COST_CENTER_LOOKUP_URL/u);
  });
});

function pathIsAbsolute(value: string): boolean {
  return value.startsWith("/");
}
