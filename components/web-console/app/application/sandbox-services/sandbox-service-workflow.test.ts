import { describe, expect, it } from "vitest";

import {
  sandboxServiceProbeCatalog,
  type SandboxServiceProbe,
} from "./sandbox-service-probes";
import {
  createSandboxServiceWorkflow,
  type SandboxServiceFailure,
} from "./sandbox-service-workflow";

class Refused extends Error {
  readonly failure: SandboxServiceFailure;

  constructor(failure: SandboxServiceFailure) {
    super("refused");
    this.failure = failure;
  }
}

function setup() {
  const published: SandboxServiceProbe[] = [];
  let next = 0;
  const workflow = createSandboxServiceWorkflow({
    classifyFailure: (error) =>
      error instanceof Refused ? error.failure : { kind: "unknown" },
    probes: {
      publish: (probe) => {
        published.push(probe);
      },
    },
    runtime: {
      createCorrelationId: () => "corr-" + String(++next),
      createTraceId: () => "trace-" + String(next),
      now: () => "2026-12-15T00:00:00.000Z",
    },
  });
  return { published, workflow };
}

describe("sandbox service workflow", () => {
  // Verifies: UIS-OBS-01, UIS-OBS-08
  it("publishes one started and one terminal fact and passes the correlation ID", async () => {
    const { published, workflow } = setup();
    let seen = "";
    const result = await workflow.run("cutover", (context) => {
      seen = context.correlationId;
      return Promise.resolve({ accepted: true });
    });
    expect(result).toEqual({ accepted: true });
    expect(seen).toBe("corr-1");
    expect(published.map((p) => [p.name, p.fields.outcome])).toEqual([
      ["sandbox-service.workflow.started", "started"],
      ["sandbox-service.dependency.attempted", "started"],
      ["sandbox-service.dependency.completed", "succeeded"],
      ["sandbox-service.workflow.completed", "succeeded"],
    ]);
    for (const probe of published) {
      expect(probe.fields.action).toBe("cutover");
      expect(probe.context.correlationId).toBe("corr-1");
      expect(Object.isFrozen(probe)).toBe(true);
    }
    expect(published[1]?.context.parentInvocationId).toBe("corr-1");
    expect(published[0]?.context.parentInvocationId).toBeUndefined();
  });

  // Verifies: UIS-OBS-01, UIS-OBS-07, UIS-OBS-08
  it("ends a refused request with its outcome and operation ID and rethrows the error", async () => {
    const { published, workflow } = setup();
    const error = new Refused({ kind: "denied", operationId: "op-1" });
    await expect(
      workflow.run("change-access", () => Promise.reject(error)),
    ).rejects.toBe(error);
    const terminal = published.filter(
      (p) => p.name === "sandbox-service.workflow.completed",
    );
    expect(terminal).toHaveLength(1);
    expect(terminal[0]?.fields).toEqual({
      action: "change-access",
      failureKind: "denied",
      outcome: "denied",
    });
    expect(terminal[0]?.context.operationId).toBe("op-1");
  });

  it.each([
    [{ kind: "conflicted" } as const, "conflicted"],
    [{ kind: "unavailable" } as const, "failed"],
    [{ kind: "invalid" } as const, "failed"],
  ])("maps the failure %o to the outcome %s", async (failure, outcome) => {
    const { published, workflow } = setup();
    await expect(
      workflow.run("restart", () => Promise.reject(new Refused(failure))),
    ).rejects.toBeInstanceOf(Refused);
    expect(published.at(-1)?.fields.outcome).toBe(outcome);
  });

  it("ends an aborted request as cancelled", async () => {
    const { published, workflow } = setup();
    const abort = new DOMException("aborted", "AbortError");
    await expect(
      workflow.run("list", () => Promise.reject(abort)),
    ).rejects.toBe(abort);
    expect(published.at(-1)?.fields).toEqual({
      action: "list",
      failureKind: "cancelled",
      outcome: "cancelled",
    });
  });

  // Verifies: UIS-OBS-10
  it("catalogs every published probe name", async () => {
    const { published, workflow } = setup();
    await workflow.run("set-enabled", () => Promise.resolve(undefined));
    const names = new Set(sandboxServiceProbeCatalog.map((c) => c.name));
    for (const probe of published) {
      expect(names.has(probe.name)).toBe(true);
    }
    expect(names.size).toBe(4);
  });
});
