import { describe, expect, it, vi } from "vitest";
import { ZodError } from "zod";

import {
  defaultServiceListRequest,
  serviceListMaxPageSize,
  type ServiceListRequest,
} from "../../application/sandbox-services/sandbox-service-types";
import {
  createPolicyTransport,
  PolicyTransportError,
  type PolicyTransportFactory,
} from "./policy-transport";
import { classifySandboxServiceFailure } from "./sandbox-service-failures";
import {
  createSandboxServiceControlPlaneAdapter,
  MismatchedSandboxServiceError,
} from "./sandbox-services";

const gatewayPath = "/api/hypershell/v1/gateways/gw%2F1";
const gatewayId = "gw/1";
const context = { correlationId: "correlation-1" };

const apiService = {
  id: "abcdefghijklmnop",
  gateway_id: gatewayId,
  gateway: "blue",
  host: "abcdefghijklmnop.apps.example.com",
  sandbox: "demo",
  workspace: "default",
  name: "web",
  access: "authenticated",
  version: "3",
  applied: true,
};

const inventory = {
  state: "enabled",
  exposure_enabled: true,
  page: 1,
  size: 20,
  total: 1,
  items: [apiService],
};

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json" },
    status,
  });
}

function apiError(status: number, code: string): Response {
  return json(status, {
    code,
    kind: "Error",
    operation_id: "op-1",
    reason: `Reason for ${code}`,
  });
}

function setup(...responses: (Error | Response)[]) {
  const fetchImplementation = vi.fn<typeof globalThis.fetch>(() => {
    const next = responses.shift();
    if (next === undefined) {
      return Promise.reject(new Error("unexpected request"));
    }
    return next instanceof Response
      ? Promise.resolve(next)
      : Promise.reject(next);
  });
  const transportFor = vi.fn<PolicyTransportFactory>(() =>
    createPolicyTransport(fetchImplementation),
  );
  const adapter = createSandboxServiceControlPlaneAdapter(transportFor);
  const request = (index = 0) => {
    const [input, init] = fetchImplementation.mock.calls[index] ?? [];
    const body: unknown =
      typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    return {
      body,
      method: init?.method,
      signal: init?.signal,
      url: typeof input === "string" ? input : "",
    };
  };
  return { adapter, request, transportFor };
}

function query(url: string): URLSearchParams {
  return new URL(url, "https://console.example.com").searchParams;
}

function path(url: string): string {
  return new URL(url, "https://console.example.com").pathname;
}

function list(overrides: Partial<ServiceListRequest> = {}) {
  return { ...defaultServiceListRequest, ...overrides };
}

function rejection(promise: Promise<unknown>): Promise<unknown> {
  return promise.then(
    () => undefined,
    (reason: unknown) => reason,
  );
}

describe("sandbox service API adapter", () => {
  // Verifies: OSG-SVCX-16.01, WEB-GLIS-33
  it("lists one page with the order, the encoded gateway ID and the correlation ID", async () => {
    const { adapter, request, transportFor } = setup(json(200, inventory));
    const controller = new AbortController();
    const result = await adapter.listServices(
      gatewayId,
      list({ page: 3, size: 50, orderBy: "host", direction: "desc" }),
      { ...context, signal: controller.signal },
    );
    expect(result.items).toEqual([apiService]);
    expect(transportFor).toHaveBeenCalledWith("correlation-1");
    const sent = request();
    expect(sent.method).toBe("GET");
    expect(path(sent.url)).toBe(gatewayPath + "/services");
    expect(Object.fromEntries(query(sent.url))).toEqual({
      page: "3",
      size: "50",
      orderBy: "host desc",
    });
    expect(sent.signal).toBe(controller.signal);
  });

  // Verifies: OSG-SVCX-16.01
  it("clamps the page size to between 1 and 100", async () => {
    const { adapter, request } = setup(
      json(200, inventory),
      json(200, inventory),
      json(200, inventory),
    );
    await adapter.listServices(gatewayId, list({ size: 500 }), context);
    await adapter.listServices(gatewayId, list({ size: 100 }), context);
    await adapter.listServices(gatewayId, list({ size: 0 }), context);
    expect(serviceListMaxPageSize).toBe(100);
    expect(query(request(0).url).get("size")).toBe("100");
    expect(query(request(1).url).get("size")).toBe("100");
    expect(query(request(2).url).get("size")).toBe("1");
  });

  // Verifies: OSG-SVCX-16.04
  it("sends a search only for non-blank text, in the search language", async () => {
    const { adapter, request } = setup(
      json(200, inventory),
      json(200, inventory),
    );
    await adapter.listServices(gatewayId, list({ search: "o'k" }), context);
    await adapter.listServices(gatewayId, list({ search: "   " }), context);
    expect(query(request(0).url).get("search")).toBe(
      "name ilike '%o''k%' or sandbox ilike '%o''k%' or workspace ilike '%o''k%' or host ilike '%o''k%'",
    );
    expect(query(request(1).url).has("search")).toBe(false);
  });

  // Verifies: WEB-GLIS-33.02
  it("rejects a malformed inventory", async () => {
    const malformed = [
      { ...inventory, state: "on" },
      { ...inventory, items: [{ ...apiService, id: "NOT-AN-ID" }] },
      {
        ...inventory,
        items: [{ ...apiService, legacy_url: "https://user:pw@old.example" }],
      },
      { ...inventory, items: [{ ...apiService, legacy_url: "javascript:x" }] },
    ];
    for (const body of malformed) {
      const { adapter } = setup(json(200, body));
      expect(
        await rejection(adapter.listServices(gatewayId, list(), context)),
      ).toBeInstanceOf(ZodError);
    }
  });

  // Verifies: WEB-GLIS-33.03
  it("rejects a service of another gateway or with a host of another ID", async () => {
    const foreign = [
      { ...apiService, gateway_id: "gw-2" },
      { ...apiService, host: "bbbbbbbbbbbbbbbb.apps.example.com" },
    ];
    for (const item of foreign) {
      const { adapter } = setup(json(200, { ...inventory, items: [item] }));
      expect(
        await rejection(adapter.listServices(gatewayId, list(), context)),
      ).toBeInstanceOf(MismatchedSandboxServiceError);
    }
  });

  // Verifies: WEB-GLIS-33.06, OSG-SVCX-17
  it("restarts the reviewed sandbox version with the confirmation", async () => {
    const { adapter, request } = setup(json(202, { accepted: true }));
    await adapter.restartSandbox(
      gatewayId,
      {
        sandbox: "demo",
        version: "7",
        restart_allowed: true,
        reason: "listener_missing",
      },
      context,
    );
    const sent = request();
    expect(sent.method).toBe("POST");
    expect(sent.url).toBe(gatewayPath + "/services/restart");
    expect(sent.body).toEqual({ sandbox: "demo", version: "7", confirm: true });
  });

  // Verifies: OSG-SVXT-02.01, OSG-SVXT-05.01
  it("confirms the reviewed cutover version and validates the result", async () => {
    const { adapter, request } = setup(
      json(202, { accepted: true, phase: "requested" }),
      json(202, { accepted: true, phase: "unknown" }),
    );
    expect(await adapter.cutover(gatewayId, "v9", context)).toEqual({
      accepted: true,
      phase: "requested",
    });
    const sent = request();
    expect(sent.method).toBe("POST");
    expect(sent.url).toBe(gatewayPath + "/services/cutover");
    expect(sent.body).toEqual({ version: "v9", confirm: true });
    expect(
      await rejection(adapter.cutover(gatewayId, "v9", context)),
    ).toBeInstanceOf(ZodError);
  });

  // Verifies: WEB-GLIS-33.04, WEB-GLIS-33.05
  it("turns service exposure on and off on the gateway", async () => {
    const { adapter, request } = setup(json(200, {}), json(200, {}));
    await adapter.setExposureEnabled(gatewayId, true, context);
    await adapter.setExposureEnabled(gatewayId, false, context);
    expect(request(0).method).toBe("PATCH");
    expect(request(0).url).toBe(gatewayPath);
    expect(request(0).body).toEqual({ service_discovery_enabled: true });
    expect(request(1).body).toEqual({ service_discovery_enabled: false });
  });

  // Verifies: WEB-GLIS-33.01, OSG-SVCX-14
  it("confirms only a change to public access", async () => {
    const { adapter, request } = setup(
      json(202, { access: "public", applied: false }),
      json(200, { access: "authenticated", applied: true }),
    );
    expect(
      await adapter.changeAccess(
        gatewayId,
        { host: apiService.host, version: "3", access: "public" },
        context,
      ),
    ).toEqual({ access: "public", applied: false });
    await adapter.changeAccess(
      gatewayId,
      { host: apiService.host, version: "4", access: "authenticated" },
      context,
    );
    expect(request(0).method).toBe("PATCH");
    expect(request(0).url).toBe(gatewayPath + "/services/abcdefghijklmnop");
    expect(request(0).body).toEqual({
      access: "public",
      version: "3",
      confirm: true,
    });
    expect(request(1).body).toEqual({
      access: "authenticated",
      version: "4",
      confirm: false,
    });
  });

  // Verifies: WEB-GLIS-33.01
  it("rejects a malformed access change result", async () => {
    const { adapter } = setup(json(202, { access: "everyone", applied: true }));
    expect(
      await rejection(
        adapter.changeAccess(
          gatewayId,
          { host: apiService.host, version: "3", access: "public" },
          context,
        ),
      ),
    ).toBeInstanceOf(ZodError);
  });

  // Verifies: SEC-RBAC-40.01, OSG-SVCX-16.02, OSG-SVXT-02.03
  it.each([
    [403, "forbidden", "denied"],
    [404, "not_found", "not-found"],
    [409, "stale_version", "conflicted"],
  ] as const)(
    "propagates a %i refusal with its status and code",
    async (status, code, kind) => {
      const { adapter } = setup(apiError(status, code));
      const error = await rejection(
        adapter.changeAccess(
          gatewayId,
          { host: apiService.host, version: "3", access: "public" },
          context,
        ),
      );
      expect(error).toBeInstanceOf(PolicyTransportError);
      const refusal = error as PolicyTransportError;
      expect(refusal.statusCode).toBe(status);
      expect(refusal.code).toBe(code);
      expect(refusal.body.code).toBe(code);
      expect(classifySandboxServiceFailure(error)).toEqual({
        kind,
        operationId: "op-1",
      });
    },
  );

  // Verifies: UIS-OBS-07
  it("classifies a failure before any response and a rejected response", () => {
    expect(classifySandboxServiceFailure(new TypeError("offline"))).toEqual({
      kind: "unavailable",
    });
    expect(
      classifySandboxServiceFailure(new MismatchedSandboxServiceError()),
    ).toEqual({ kind: "unknown" });
  });
});
