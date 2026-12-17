import { describe, expect, it, vi } from "vitest";

import { createSandboxServiceOperations } from "./sandbox-service-operations";
import type { SandboxServiceProbe } from "./sandbox-service-probes";
import {
  defaultServiceListRequest,
  type SandboxServiceControlPlane,
  type SandboxServiceRecord,
} from "./sandbox-service-types";

type Port = SandboxServiceControlPlane;

const record: SandboxServiceRecord = {
  id: "abcdefghijklmnop",
  gateway_id: "gw-1",
  gateway: "blue",
  host: "abcdefghijklmnop.apps.example.com",
  sandbox: "demo",
  workspace: "default",
  name: "web",
  access: "authenticated",
  version: "3",
  applied: true,
};

function setup() {
  const published: SandboxServiceProbe[] = [];
  const controlPlane = {
    listServices: vi.fn<Port["listServices"]>(() =>
      Promise.resolve({ state: "enabled", total: 1, items: [record] }),
    ),
    restartSandbox: vi.fn<Port["restartSandbox"]>(() =>
      Promise.resolve(undefined),
    ),
    cutover: vi.fn<Port["cutover"]>(() =>
      Promise.resolve({ accepted: true, phase: "requested" }),
    ),
    setExposureEnabled: vi.fn<Port["setExposureEnabled"]>(() =>
      Promise.resolve(undefined),
    ),
    changeAccess: vi.fn<Port["changeAccess"]>(() =>
      Promise.resolve({ access: "public", applied: false }),
    ),
  };
  const operations = createSandboxServiceOperations({
    classifyFailure: () => ({ kind: "unknown" }),
    controlPlane,
    probes: {
      publish: (probe) => {
        published.push(probe);
      },
    },
    runtime: {
      createCorrelationId: () => "corr-1",
      createTraceId: () => "trace-1",
      now: () => "2026-12-15T00:00:00.000Z",
    },
  });
  const actions = () =>
    published
      .filter((p) => p.name === "sandbox-service.workflow.completed")
      .map((p) => p.fields.action);
  return { actions, controlPlane, operations };
}

describe("sandbox service operations", () => {
  // Verifies: WEB-GLIS-33, UIS-OBS-08
  it("lists the gateway's services with their HTTPS addresses", async () => {
    const { actions, controlPlane, operations } = setup();
    const controller = new AbortController();
    const result = await operations("gw-1").list(undefined, controller.signal);
    expect(controlPlane.listServices).toHaveBeenCalledWith(
      "gw-1",
      defaultServiceListRequest,
      { correlationId: "corr-1", signal: controller.signal },
    );
    expect(result.items).toEqual([
      { ...record, url: "https://abcdefghijklmnop.apps.example.com/" },
    ]);
    expect(actions()).toEqual(["list"]);
  });

  // Verifies: WEB-GLIS-33.01
  it("requests the other access policy for the reviewed version", async () => {
    const { actions, controlPlane, operations } = setup();
    const api = operations("gw-1");
    await api.change({ host: record.host, version: "3", access: "public" });
    await api.change({
      host: record.host,
      version: "4",
      access: "authenticated",
    });
    expect(controlPlane.changeAccess.mock.calls.map((c) => c[1])).toEqual([
      { host: record.host, version: "3", access: "authenticated" },
      { host: record.host, version: "4", access: "public" },
    ]);
    expect(actions()).toEqual(["change-access", "change-access"]);
  });

  // Verifies: WEB-GLIS-33.04, WEB-GLIS-33.06, OSG-SVXT-05.01
  it("runs restart, cutover and the exposure toggle for the gateway", async () => {
    const { actions, controlPlane, operations } = setup();
    const api = operations("gw-1");
    const target = { sandbox: "demo", version: "7" };
    await api.restart(target);
    expect(await api.cutover("v9")).toEqual({
      accepted: true,
      phase: "requested",
    });
    await api.setEnabled(false);
    const context = { correlationId: "corr-1" };
    expect(controlPlane.restartSandbox).toHaveBeenCalledWith(
      "gw-1",
      target,
      context,
    );
    expect(controlPlane.cutover).toHaveBeenCalledWith("gw-1", "v9", context);
    expect(controlPlane.setExposureEnabled).toHaveBeenCalledWith(
      "gw-1",
      false,
      context,
    );
    expect(actions()).toEqual(["restart", "cutover", "set-enabled"]);
  });
});
