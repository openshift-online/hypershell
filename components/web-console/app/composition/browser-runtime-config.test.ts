import { describe, expect, it } from "vitest";

import { readBrowserRuntimeConfig } from "./browser-runtime-config";

function documentWithMeta(content: string | undefined): Document {
  const doc = new DOMParser().parseFromString(
    "<!doctype html><html><head></head><body></body></html>",
    "text/html",
  );
  if (content !== undefined) {
    const meta = doc.createElement("meta");
    meta.setAttribute("name", "hypershell-runtime-config");
    meta.setAttribute("content", content);
    doc.head.append(meta);
  }
  return doc;
}

describe("readBrowserRuntimeConfig", () => {
  it("reads the sample ratio and build metadata from the meta tag", () => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        '{"apiVersion":"abc1234","tracing":{"sampleRatio":0.25},"webVersion":"def5678","webBuildTime":"2026-11-19 20:00:00 UTC"}',
      ),
    );

    expect(config).toEqual({
      apiVersion: "abc1234",
      tracing: { sampleRatio: 0.25 },
      webVersion: "def5678",
      webBuildTime: "2026-11-19 20:00:00 UTC",
    });
  });

  it("defaults build metadata to unknown without disabling tracing", () => {
    for (const content of [
      '{"tracing":{"sampleRatio":0.25}}',
      '{"apiVersion":5,"tracing":{"sampleRatio":0.25},"webVersion":"","webBuildTime":""}',
    ]) {
      expect(readBrowserRuntimeConfig(documentWithMeta(content))).toEqual({
        apiVersion: "unknown",
        tracing: { sampleRatio: 0.25 },
        webVersion: "unknown",
        webBuildTime: "unknown",
      });
    }
  });

  it("samples nothing when the meta tag is absent", () => {
    expect(readBrowserRuntimeConfig(documentWithMeta(undefined))).toEqual({
      apiVersion: "unknown",
      tracing: { sampleRatio: 0 },
      webVersion: "unknown",
      webBuildTime: "unknown",
    });
  });

  it("fails closed to no tracing when the content is not valid JSON", () => {
    expect(readBrowserRuntimeConfig(documentWithMeta("not-json"))).toEqual({
      apiVersion: "unknown",
      tracing: { sampleRatio: 0 },
      webVersion: "unknown",
      webBuildTime: "unknown",
    });
  });

  it("fails closed when the sample ratio is out of range or missing", () => {
    for (const content of [
      '{"tracing":{"sampleRatio":5}}',
      '{"tracing":{"sampleRatio":-1}}',
      '{"tracing":{"sampleRatio":"1"}}',
      '{"tracing":{}}',
      "{}",
    ]) {
      expect(readBrowserRuntimeConfig(documentWithMeta(content))).toEqual({
        apiVersion: "unknown",
        tracing: { sampleRatio: 0 },
        webVersion: "unknown",
        webBuildTime: "unknown",
      });
    }
  });
  // Verifies: WEB-UDOC-08, WEB-UDOC-08.02
  it("reads a valid hsctl release download location", () => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        JSON.stringify({
          apiVersion: "abc1234",
          hsctl_download_base_url:
            "https://github.com/openshift-online/hypershell/releases/download/release-1/",
          tracing: { sampleRatio: 0 },
          webBuildTime: "unknown",
          webVersion: "unknown",
        }),
      ),
    );

    expect(config.hsctlDownloadBaseUrl).toBe(
      "https://github.com/openshift-online/hypershell/releases/download/release-1",
    );
  });

  // Verifies: WEB-UDOC-08.03
  it.each([
    ["absent", undefined],
    ["not HTTPS", "http://example.com/releases/download/v1"],
    ["carrying a query", "https://example.com/releases?tag=latest"],
    ["carrying a fragment", "https://example.com/releases#v1"],
    ["not a URL", "release-1"],
    ["carrying a line feed", "https://example.com/rel\nease/v1"],
    ["carrying a space", "https://example.com/rel ease/v1"],
    [
      "carrying a bidirectional override",
      "https://example.com/rel\u202Eease/v1",
    ],
    ["not a string", 42],
    ["missing the authority slash pair", "https:example.com/rel/v1"],
    ["written with one authority slash", "https:/example.com/rel/v1"],
    ["written with three authority slashes", "https:///example.com/rel/v1"],
    ["written with backslash separators", "https:\\\\example.com\\rel\\v1"],
    ["written with an empty userinfo", "https://@example.com/rel/v1"],
    ["written with an empty user and password", "https://:@example.com/rel/v1"],
  ])("ignores a download location that is %s", (_label, value) => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        JSON.stringify({
          hsctl_download_base_url: value,
          tracing: { sampleRatio: 0 },
        }),
      ),
    );

    expect(config.hsctlDownloadBaseUrl).toBeUndefined();
  });

  // Verifies: WEB-PSA-10, WEB-PSA-10.01
  it.each([
    "https://finance.example.com/cost-centers?team=a#top",
    "https://finance.example.com/cost-centers/",
    "https://finance.example.com?team=a",
  ])("reads the cost center lookup URL %s as written", (value) => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        JSON.stringify({
          apiVersion: "abc1234",
          cost_center_lookup_url: value,
          tracing: { sampleRatio: 0 },
          webBuildTime: "unknown",
          webVersion: "unknown",
        }),
      ),
    );

    expect(config.costCenterLookupUrl).toBe(value);
  });

  // Verifies: WEB-PSA-10
  it("keeps the lookup URL when the sample ratio is invalid", () => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        JSON.stringify({
          cost_center_lookup_url: "https://finance.example.com/cost-centers",
          tracing: {},
        }),
      ),
    );

    expect(config).toEqual({
      apiVersion: "unknown",
      costCenterLookupUrl: "https://finance.example.com/cost-centers",
      tracing: { sampleRatio: 0 },
      webVersion: "unknown",
      webBuildTime: "unknown",
    });
  });

  // Verifies: WEB-PSA-10.02
  it.each([
    ["absent", undefined],
    ["empty", ""],
    ["not HTTPS", "http://finance.example.com/cost-centers"],
    ["missing the authority slash pair", "https:finance.example.com"],
    ["written with one authority slash", "https:/finance.example.com"],
    ["written with three authority slashes", "https:///finance.example.com"],
    ["carrying credentials", "https://user:pw@finance.example.com"],
    ["written with an empty userinfo", "https://@finance.example.com"],
    ["carrying a space", "https://finance.example.com/cost centers"],
    ["carrying a line feed", "https://finance.example.com/cost\ncenters"],
    [
      "carrying a bidirectional override",
      "https://finance.example.com/\u202Ecost",
    ],
    ["carrying a backslash", "https://finance.example.com/cost\\centers"],
    ["not a URL", "cost-centers"],
    ["not a string", 42],
  ])("ignores a cost center lookup URL that is %s", (_label, value) => {
    const config = readBrowserRuntimeConfig(
      documentWithMeta(
        JSON.stringify({
          cost_center_lookup_url: value,
          tracing: { sampleRatio: 0 },
        }),
      ),
    );

    expect(config.costCenterLookupUrl).toBeUndefined();
  });
});
