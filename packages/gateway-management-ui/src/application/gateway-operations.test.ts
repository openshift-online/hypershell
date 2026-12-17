import { describe, expect, it, vi } from "vitest";

import type { GatewayProbe } from "./gateway-probes";
import { gatewayProbeCatalog } from "./gateway-probes";
import { createGatewayOperations } from "./gateway-operations";
import {
  GatewayOperationError,
  type GatewayControlPlane,
  type GatewayRecord,
} from "./gateway-types";

const gateway: GatewayRecord = {
  clusterId: "",
  id: "gateway-1",
  name: "Team gateway",
  namespace: "openshell",
};
const linkContext = {
  forgeDefaultBranch: "release/2.x",
  forgeFullName: "acme/secret-app",
  importPath: "deploy/hypershell",
  importSource: "legacy",
  provider: "github",
  url: "https://github.com/acme/secret-app",
  verifiedCommitSha: "0123456789abcdef0123456789abcdef01234567",
};
const listRequest = {
  page: 1,
  search: "",
  size: 20,
  sortDirection: "asc",
  sortField: "name",
} as const;

function setup() {
  const received: GatewayProbe[] = [];
  let correlation = 0;
  const listGateways = vi.fn().mockResolvedValue({
    items: [gateway],
    page: 1,
    size: 20,
    total: 1,
  });
  const renameGateway = vi.fn().mockResolvedValue(gateway);
  const grant = {
    grantedAt: "2026-08-06T18:00:00.000Z",
    role: "user" as const,
    roleBindingId: "rb-1",
    userId: "user-1",
    username: "dana",
  };
  const changeGatewayAccessRole = vi.fn().mockResolvedValue(grant);
  const findGrantablePlatformServiceAccounts = vi
    .fn()
    .mockResolvedValue({ items: [], total: 0 });
  const lookupGatewayAccessServiceAccount = vi.fn().mockResolvedValue({
    hasAccess: false,
    id: "psa-1",
    name: "fleet-bot",
    status: "ready",
  });
  const grantGatewayAccess = vi.fn().mockResolvedValue(grant);
  const getRepositoryLinkContext = vi.fn().mockResolvedValue(linkContext);
  const controlPlane: GatewayControlPlane = {
    changeGatewayAccessRole,
    grantGatewayAccess,
    createOpenShellGatewayServiceAccount: vi.fn(),
    deleteOpenShellGatewayServiceAccount: vi.fn(),
    findGatewayPlacements: vi.fn().mockResolvedValue({
      hasMore: false,
      items: [],
    }),
    getGateway: vi.fn().mockResolvedValue(gateway),
    getGatewayPlacement: vi.fn().mockResolvedValue({
      id: "cluster-east",
      name: "Cluster East",
      provider: "AWS",
    }),
    getGatewayPlacements: vi.fn().mockResolvedValue([
      {
        id: "cluster-east",
        name: "Cluster East",
        provider: "AWS",
      },
    ]),
    getOpenShellGatewayServiceAccount: vi.fn(),
    listGatewayAccess: vi.fn().mockResolvedValue({
      capabilities: { canManageAccess: true, canManageOwners: true },
      items: [],
      page: 1,
      size: 20,
      total: 0,
    }),
    listGateways,
    listOpenShellGatewayServiceAccounts: vi.fn(),
    provisionGateway: vi.fn().mockResolvedValue(gateway),
    removeGateway: vi.fn().mockResolvedValue(undefined),
    renameGateway,
    revokeGatewayAccess: vi.fn().mockResolvedValue(undefined),
    revokeOpenShellGatewayServiceAccount: vi.fn(),
    updateOpenShellGatewayServiceAccountRole: vi.fn(),
    searchGatewayDirectory: vi.fn().mockResolvedValue([]),
    findGrantablePlatformServiceAccounts,
    getPlatformServiceAccountSubject: vi.fn().mockResolvedValue("sub-1"),
    lookupGatewayAccessServiceAccount,
    createCiTrust: vi.fn().mockResolvedValue({ id: "cit-1" }),
    deleteCiTrust: vi.fn().mockResolvedValue(undefined),
    getCiTrustOptions: vi.fn().mockResolvedValue({ providers: [] }),
    listCiTrusts: vi.fn().mockResolvedValue({ items: [], total: 0 }),
    getRepositoryLinkContext,
  };
  const operations = createGatewayOperations({
    controlPlane,
    probes: {
      publish(value) {
        received.push(value);
      },
    },
    runtime: {
      createCorrelationId() {
        correlation += 1;
        return `correlation-${String(correlation)}`;
      },
      createTraceId() {
        return `trace-${String(correlation)}`;
      },
      now() {
        return "2026-08-06T18:00:00.000Z";
      },
    },
  });

  return {
    changeGatewayAccessRole,
    controlPlane,
    findGrantablePlatformServiceAccounts,
    getRepositoryLinkContext,
    grantGatewayAccess,
    listGateways,
    lookupGatewayAccessServiceAccount,
    operations,
    received,
    renameGateway,
  };
}

describe("gateway application operations", () => {
  it.each([
    [
      "create-service-account",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.createOpenShellGatewayServiceAccount("gateway-1", {
          expiresAt: "2026-11-19T12:00:00Z",
          name: "deploy-bot",
          role: "openshell-user",
        }),
    ],
    [
      "delete-service-account",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.deleteOpenShellGatewayServiceAccount(
          "gateway-1",
          "account-1",
        ),
    ],
    [
      "find-placements",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.findGatewayPlacements(" east "),
    ],
    [
      "get",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getGateway("gateway-1"),
    ],
    [
      "get-placement",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getGatewayPlacement("cluster-east"),
    ],
    [
      "get-service-account",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getOpenShellGatewayServiceAccount("gateway-1", "account-1"),
    ],
    [
      "get-placements",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getGatewayPlacements(["cluster-east"]),
    ],
    [
      "list",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.listGateways(listRequest),
    ],
    [
      "list-service-accounts",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.listOpenShellGatewayServiceAccounts("gateway-1", {
          order: "desc",
          page: 1,
          search: "",
          size: 20,
          sort: "created_at",
        }),
    ],
    [
      "provision",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.provisionGateway({
          clusterId: "",
          name: "Team gateway",
        }),
    ],
    [
      "remove",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.removeGateway("gateway-1"),
    ],
    [
      "rename",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.renameGateway("gateway-1", "Renamed gateway"),
    ],
    [
      "revoke-service-account",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.revokeOpenShellGatewayServiceAccount(
          "gateway-1",
          "account-1",
        ),
    ],
    [
      "update-service-account-role",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.updateOpenShellGatewayServiceAccountRole(
          "gateway-1",
          "account-1",
          { role: "openshell-admin" },
        ),
    ],
    [
      "list-access",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.listGatewayAccess("gateway-1", {
          order: "desc",
          page: 1,
          search: "",
          size: 20,
          sort: "granted_at",
        }),
    ],
    [
      "grant-access",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.grantGatewayAccess("gateway-1", {
          role: "user",
          username: "dana",
        }),
    ],
    [
      "change-access-role",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.changeGatewayAccessRole("gateway-1", "user-1", "admin"),
    ],
    [
      "revoke-access",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.revokeGatewayAccess("gateway-1", "user-1"),
    ],
    [
      "search-directory",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.searchGatewayDirectory("gateway-1", "da"),
    ],
    [
      "find-platform-service-accounts",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.findGrantablePlatformServiceAccounts(" fleet "),
    ],
    [
      "get-platform-service-account-subject",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getPlatformServiceAccountSubject("psa-1"),
    ],
    [
      "lookup-access-service-account",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.lookupGatewayAccessServiceAccount("gateway-1", " hs-psa-1 "),
    ],
    [
      "list-ci-trusts",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.listCiTrusts?.("gateway-1", { page: 1, size: 20 }),
    ],
    [
      "get-ci-trust-options",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getCiTrustOptions?.("gateway-1"),
    ],
    [
      "create-ci-trust",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.createCiTrust?.({
          ciProviderId: "prov-1",
          gatewayId: "gateway-1",
          role: "openshell-user",
          subject: { events: ["push"], repository: "acme/app" },
        }),
    ],
    [
      "delete-ci-trust",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.deleteCiTrust?.("cit-1"),
    ],
    [
      "get-repository-link-context",
      (operations: ReturnType<typeof setup>["operations"]) =>
        operations.getRepositoryLinkContext?.("repo-1"),
    ],
  ] as const)(
    "publishes one successful %s workflow and dependency outcome",
    async (action, invoke) => {
      const { operations, received } = setup();

      await invoke(operations);

      expect(received.map(({ name }) => name)).toEqual([
        "gateway.workflow.started",
        "gateway.dependency.attempted",
        "gateway.dependency.completed",
        "gateway.workflow.completed",
      ]);
      expect(received.map(({ fields }) => fields)).toEqual([
        { action, failureKind: null, outcome: "started" },
        { action, failureKind: null, outcome: "started" },
        { action, failureKind: null, outcome: "succeeded" },
        { action, failureKind: null, outcome: "succeeded" },
      ]);
      expect(received.every(Object.isFrozen)).toBe(true);
    },
  );

  // Verifies: WEB-ACC-09.01
  it("trims the finder text and client ID before the driven port", async () => {
    const {
      findGrantablePlatformServiceAccounts,
      lookupGatewayAccessServiceAccount,
      operations,
    } = setup();

    await operations.findGrantablePlatformServiceAccounts(" fleet ");
    await operations.lookupGatewayAccessServiceAccount(
      "gateway-1",
      " hs-psa-1 ",
    );

    expect(findGrantablePlatformServiceAccounts).toHaveBeenCalledWith(
      "fleet",
      expect.anything(),
    );
    expect(lookupGatewayAccessServiceAccount).toHaveBeenCalledWith(
      "gateway-1",
      "hs-psa-1",
      expect.anything(),
    );
  });

  it("fails the platform service account operations when the host lacks them", async () => {
    const { controlPlane, operations, received } = setup();
    delete controlPlane.findGrantablePlatformServiceAccounts;
    delete controlPlane.lookupGatewayAccessServiceAccount;
    delete controlPlane.getPlatformServiceAccountSubject;

    await expect(
      operations.findGrantablePlatformServiceAccounts(""),
    ).rejects.toBeInstanceOf(GatewayOperationError);
    await expect(
      operations.lookupGatewayAccessServiceAccount("gateway-1", "hs-psa-1"),
    ).rejects.toBeInstanceOf(GatewayOperationError);
    await expect(
      operations.getPlatformServiceAccountSubject("psa-1"),
    ).rejects.toBeInstanceOf(GatewayOperationError);
    expect(
      received
        .filter(({ name }) => name === "gateway.workflow.completed")
        .map(({ fields }) => fields.outcome),
    ).toEqual(["failed", "failed", "failed"]);
  });

  it("passes one correlation identifier through the driven port", async () => {
    const { listGateways, operations, received } = setup();
    const abortController = new AbortController();

    await operations.listGateways(listRequest, abortController.signal);

    expect(listGateways).toHaveBeenCalledWith(listRequest, {
      correlationId: "correlation-1",
      signal: abortController.signal,
    });
    expect(
      received.every(
        ({ context }) => context.correlationId === "correlation-1",
      ),
    ).toBe(true);
    expect(received.every(({ context }) => context.traceId === "trace-1")).toBe(
      true,
    );
  });

  it("publishes a conflicted terminal outcome and preserves the typed failure", async () => {
    const { operations, received, renameGateway } = setup();
    const failure = new GatewayOperationError("conflict", {
      operationId: "operation-1",
    });
    renameGateway.mockRejectedValue(failure);

    await expect(
      operations.renameGateway("gateway-1", "Existing gateway"),
    ).rejects.toBe(failure);

    expect(received.slice(-2).map(({ fields }) => fields)).toEqual([
      { action: "rename", failureKind: "conflict", outcome: "conflicted" },
      { action: "rename", failureKind: "conflict", outcome: "conflicted" },
    ]);
    expect(
      received.slice(-2).map(({ context }) => context.operationId),
    ).toEqual(["operation-1", "operation-1"]);
  });

  it("publishes a conflicted outcome when a last-owner change is rejected", async () => {
    const { changeGatewayAccessRole, operations, received } = setup();
    const failure = new GatewayOperationError("conflict", {
      operationId: "operation-9",
    });
    changeGatewayAccessRole.mockRejectedValue(failure);

    await expect(
      operations.changeGatewayAccessRole("gateway-1", "user-1", "user"),
    ).rejects.toBe(failure);

    expect(received.slice(-2).map(({ fields }) => fields)).toEqual([
      {
        action: "change-access-role",
        failureKind: "conflict",
        outcome: "conflicted",
      },
      {
        action: "change-access-role",
        failureKind: "conflict",
        outcome: "conflicted",
      },
    ]);
  });

  it("publishes a denied outcome when a grant is forbidden", async () => {
    const { grantGatewayAccess, operations, received } = setup();
    const failure = new GatewayOperationError("denied");
    grantGatewayAccess.mockRejectedValue(failure);

    await expect(
      operations.grantGatewayAccess("gateway-1", {
        role: "owner",
        username: "erin",
      }),
    ).rejects.toBe(failure);

    expect(received.slice(-1).map(({ fields }) => fields)).toEqual([
      { action: "grant-access", failureKind: "denied", outcome: "denied" },
    ]);
  });

  it("publishes cancellation without turning it into an application error", async () => {
    const { listGateways, operations, received } = setup();
    const cancellation = Object.assign(new Error("cancelled"), {
      name: "AbortError",
    });
    listGateways.mockRejectedValue(cancellation);

    await expect(operations.listGateways(listRequest)).rejects.toBe(
      cancellation,
    );

    expect(received.slice(-2).map(({ fields }) => fields)).toEqual([
      { action: "list", failureKind: "cancelled", outcome: "cancelled" },
      { action: "list", failureKind: "cancelled", outcome: "cancelled" },
    ]);
  });

  it("keeps the probe catalog synchronized with the closed schema names", () => {
    expect(gatewayProbeCatalog.map(({ name }) => name)).toEqual([
      "gateway.workflow.started",
      "gateway.workflow.completed",
      "gateway.dependency.attempted",
      "gateway.dependency.completed",
    ]);
  });

  it("declares trace as an allowed consumer for every gateway probe", () => {
    expect(
      gatewayProbeCatalog.every(({ allowedConsumers }) =>
        allowedConsumers.includes("trace"),
      ),
    ).toBe(true);
  });
});

describe("CI trust application operations", () => {
  // Verifies: WEB-CIT-12
  it("never puts a subject value, an event name, or the workflow hint in a probe", async () => {
    const { operations, received } = setup();

    await operations.createCiTrust?.({
      ciProviderId: "prov-1",
      gatewayId: "gateway-1",
      name: "acme-app-ci",
      role: "openshell-user",
      subject: {
        environment: "production",
        events: ["push", "release"],
        repository: "acme/app",
      },
    });

    const serialized = JSON.stringify(received);
    for (const value of [
      "acme/app",
      "production",
      "release",
      "acme-app-ci",
      "prov-1",
    ]) {
      expect(serialized).not.toContain(value);
    }
  });

  // Verifies: WEB-CIT-12
  it("fails the CI trust operations when the host lacks them", async () => {
    const { controlPlane, operations, received } = setup();
    delete controlPlane.listCiTrusts;
    delete controlPlane.getCiTrustOptions;
    delete controlPlane.createCiTrust;
    delete controlPlane.deleteCiTrust;

    await expect(
      operations.listCiTrusts?.("gateway-1", { page: 1, size: 20 }),
    ).rejects.toMatchObject({ kind: "unknown" });
    await expect(operations.getCiTrustOptions?.("gateway-1")).rejects.toThrow(
      GatewayOperationError,
    );
    await expect(operations.deleteCiTrust?.("cit-1")).rejects.toThrow(
      GatewayOperationError,
    );
    await expect(
      operations.createCiTrust?.({
        ciProviderId: "prov-1",
        gatewayId: "gateway-1",
        role: "openshell-user",
        subject: {},
      }),
    ).rejects.toThrow(GatewayOperationError);
    expect(received.at(-1)?.fields).toMatchObject({
      action: "create-ci-trust",
      outcome: "failed",
    });
  });
});

describe("repository link context operation", () => {
  // Verifies: WEB-UIEX-10
  it("reads the repository through the driven port with one correlation", async () => {
    const { getRepositoryLinkContext, operations } = setup();

    await expect(
      operations.getRepositoryLinkContext?.("repo-1"),
    ).resolves.toEqual(linkContext);
    expect(getRepositoryLinkContext).toHaveBeenCalledWith("repo-1", {
      correlationId: "correlation-1",
    });
  });

  // Verifies: WEB-UIEX-10
  it("never puts a repository field other than its ID in a probe", async () => {
    const { operations, received } = setup();

    await operations.getRepositoryLinkContext?.("repo-1");

    const serialized = JSON.stringify(received);
    for (const value of [
      linkContext.forgeDefaultBranch,
      linkContext.forgeFullName,
      linkContext.importPath,
      linkContext.url,
      linkContext.verifiedCommitSha,
    ]) {
      expect(serialized).not.toContain(value);
    }
  });

  // Verifies: WEB-UIEX-10
  it("publishes a denied outcome and keeps the typed failure", async () => {
    const { getRepositoryLinkContext, operations, received } = setup();
    getRepositoryLinkContext.mockRejectedValueOnce(
      new GatewayOperationError("denied"),
    );

    await expect(
      operations.getRepositoryLinkContext?.("repo-1"),
    ).rejects.toMatchObject({ kind: "denied" });
    expect(received.at(-1)?.fields).toEqual({
      action: "get-repository-link-context",
      failureKind: "denied",
      outcome: "denied",
    });
  });

  // Verifies: WEB-UIEX-10
  it("fails when the host lacks the operation", async () => {
    const { controlPlane, operations } = setup();
    delete controlPlane.getRepositoryLinkContext;

    await expect(
      operations.getRepositoryLinkContext?.("repo-1"),
    ).rejects.toMatchObject({ kind: "unknown" });
  });
});
