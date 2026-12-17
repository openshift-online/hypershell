import { describe, expect, it, vi } from "vitest";

import { createPlatformServiceAccountOperations } from "./platform-service-account-operations";
import {
  platformServiceAccountActions,
  platformServiceAccountProbeCatalog,
  type PlatformServiceAccountProbe,
} from "./platform-service-account-probes";
import {
  PlatformServiceAccountOperationError,
  type PlatformServiceAccount,
  type PlatformServiceAccountControlPlane,
  type PlatformServiceAccountFailureKind,
  type PlatformServiceAccountOperations,
  type PlatformServiceAccountSecretResult,
} from "./platform-service-account-types";

const secret = "s3cr3t-value";

const account: PlatformServiceAccount = {
  clientId: "psa-fleet-bot",
  createdAt: "2026-11-01T00:00:00Z",
  createdByUserId: "user-1",
  federatedCredentials: [],
  id: "psa-1",
  name: "fleet-bot",
  owners: [],
  status: "ready",
  subject: "service-account-psa-fleet-bot",
  updatedAt: "2026-11-01T00:00:00Z",
};

const secretResult: PlatformServiceAccountSecretResult = {
  account,
  credential: {
    accessTokenLifetimeSeconds: 300,
    clientId: "psa-fleet-bot",
    clientSecret: secret,
    issuer: "https://sso.example.com/realms/hypershell",
  },
};

const owner = {
  createdAt: "2026-11-01T00:00:00Z",
  name: "Ada Lovelace",
  userId: "user-2",
  username: "ada",
};

const linkContext = {
  forgeDefaultBranch: "main",
  forgeFullName: "acme/platform",
  importPath: "",
  importSource: "verified_commit",
  provider: "github",
  url: "https://github.com/acme/platform",
  verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
};

function controlPlane(
  overrides: Partial<PlatformServiceAccountControlPlane> = {},
): PlatformServiceAccountControlPlane {
  return {
    addOwner: vi.fn(() =>
      Promise.resolve({ outcome: "added" as const, owner }),
    ),
    createAccount: vi.fn(() => Promise.resolve(secretResult)),
    deleteAccount: vi.fn(() => Promise.resolve("deleted" as const)),
    disableAccount: vi.fn(() =>
      Promise.resolve({ account, outcome: "applied" as const }),
    ),
    enableAccount: vi.fn(() =>
      Promise.resolve({ account, outcome: "accepted" as const }),
    ),
    getAccount: vi.fn(() => Promise.resolve({ ...account, connection: {} })),
    getRepositoryLinkContext: vi.fn(() => Promise.resolve(linkContext)),
    listAccounts: vi.fn(() =>
      Promise.resolve({
        items: [account, account],
        page: 1,
        size: 20,
        total: 2,
      }),
    ),
    listGateways: vi.fn(() =>
      Promise.resolve({
        hiddenCount: 2,
        items: [
          {
            id: "gw-1",
            name: "gw-ci",
            role: "owner" as const,
            soleOwner: true,
          },
        ],
        page: 1,
        size: 20,
        total: 1,
      }),
    ),
    listOwners: vi.fn(() => Promise.resolve([owner])),
    regenerateSecret: vi.fn(() => Promise.resolve(secretResult)),
    removeOwner: vi.fn(() => Promise.resolve()),
    searchOwnerDirectory: vi.fn(() =>
      Promise.resolve([{ username: "ada" }, { username: "grace" }]),
    ),
    updateAccount: vi.fn(() => Promise.resolve(account)),
    ...overrides,
  };
}

function setup(overrides: Partial<PlatformServiceAccountControlPlane> = {}) {
  const published: PlatformServiceAccountProbe[] = [];
  const plane = controlPlane(overrides);
  const operations = createPlatformServiceAccountOperations({
    controlPlane: plane,
    probes: { publish: (probe) => published.push(probe) },
    runtime: {
      createCorrelationId: () => "correlation-1",
      createTraceId: () => "0123456789abcdef0123456789abcdef",
      now: () => "2026-12-08T00:00:00.000Z",
    },
  });
  const spies = plane as unknown as Readonly<
    Record<keyof PlatformServiceAccountControlPlane, ReturnType<typeof vi.fn>>
  >;
  return { operations, plane: spies, published };
}

const listRequest = {
  costCenter: "",
  order: "desc" as const,
  page: 1,
  search: "",
  size: 20 as const,
  sort: "created_at" as const,
};

/** Every operation of the driving port, invoked once with valid input. */
const invocations: readonly {
  action: string;
  run: (operations: PlatformServiceAccountOperations) => Promise<unknown>;
}[] = [
  {
    action: "list",
    run: (operations) => operations.listPlatformServiceAccounts(listRequest),
  },
  {
    action: "get",
    run: (operations) => operations.getPlatformServiceAccount("psa-1"),
  },
  {
    action: "create",
    run: (operations) =>
      operations.createPlatformServiceAccount({ name: "fleet-bot" }),
  },
  {
    action: "update",
    run: (operations) =>
      operations.updatePlatformServiceAccount("psa-1", { description: "" }),
  },
  {
    action: "regenerate-secret",
    run: (operations) =>
      operations.regeneratePlatformServiceAccountSecret("psa-1"),
  },
  {
    action: "disable",
    run: (operations) => operations.disablePlatformServiceAccount("psa-1"),
  },
  {
    action: "enable",
    run: (operations) => operations.enablePlatformServiceAccount("psa-1"),
  },
  {
    action: "delete",
    run: (operations) => operations.deletePlatformServiceAccount("psa-1"),
  },
  {
    action: "list-gateways",
    run: (operations) =>
      operations.listPlatformServiceAccountGateways("psa-1", {
        page: 1,
        size: 20,
        soleOwner: true,
      }),
  },
  {
    action: "list-owners",
    run: (operations) => operations.listPlatformServiceAccountOwners("psa-1"),
  },
  {
    action: "search-owner-directory",
    run: (operations) =>
      operations.searchPlatformServiceAccountOwnerDirectory("psa-1", "ad"),
  },
  {
    action: "add-owner",
    run: (operations) =>
      operations.addPlatformServiceAccountOwner("psa-1", "ada"),
  },
  {
    action: "remove-owner",
    run: (operations) =>
      operations.removePlatformServiceAccountOwner("psa-1", "user-2"),
  },
  {
    action: "get-repository-link-context",
    run: (operations) =>
      operations.getPlatformServiceAccountRepositoryLinkContext("repo-1"),
  },
];

const failedCases: readonly {
  failure: Error;
  failureKind: PlatformServiceAccountFailureKind;
}[] = [
  {
    failure: new PlatformServiceAccountOperationError("unavailable"),
    failureKind: "unavailable",
  },
  {
    failure: new PlatformServiceAccountOperationError("not-found"),
    failureKind: "not-found",
  },
  {
    failure: new PlatformServiceAccountOperationError("invalid"),
    failureKind: "invalid",
  },
  { failure: new Error("unexpected"), failureKind: "unknown" },
];

function workflowNames(published: readonly PlatformServiceAccountProbe[]) {
  return published
    .map(({ name }) => name)
    .filter((name) => name !== "platform-service-account.loaded");
}

function count(
  published: readonly PlatformServiceAccountProbe[],
  name: PlatformServiceAccountProbe["name"],
) {
  return published.filter((probe) => probe.name === name).length;
}

describe("createPlatformServiceAccountOperations", () => {
  // Verifies: WEB-PSA-22
  it.each(invocations)(
    "publishes one started and one succeeded fact for $action",
    async ({ action, run }) => {
      const { operations, published } = setup();

      await run(operations);

      expect(workflowNames(published)).toEqual([
        "platform-service-account.workflow.started",
        "platform-service-account.dependency.attempted",
        "platform-service-account.dependency.completed",
        "platform-service-account.workflow.completed",
      ]);
      expect(published.at(-1)?.fields).toEqual({
        action,
        failureKind: null,
        outcome: "succeeded",
      });
      for (const probe of published) {
        expect(probe.fields.action).toBe(action);
        expect(Object.isFrozen(probe)).toBe(true);
      }
    },
  );

  // Verifies: WEB-PSA-22
  it("keeps the action catalog in agreement with every operation", async () => {
    const actions = new Set<string>();
    for (const { run } of invocations) {
      const { operations, published } = setup();
      await run(operations);
      for (const probe of published) {
        actions.add(probe.fields.action);
      }
    }

    for (const action of actions) {
      expect(platformServiceAccountActions).toContain(action);
    }
    expect(actions).toEqual(new Set(platformServiceAccountActions));
    expect(invocations).toHaveLength(platformServiceAccountActions.length);
  });

  // Verifies: WEB-PSA-22
  it("lists every published probe name in the probe catalog", async () => {
    const names = new Set<string>(
      platformServiceAccountProbeCatalog.map(({ name }) => name),
    );
    const failing = setup({
      deleteAccount: vi.fn(() =>
        Promise.reject(new PlatformServiceAccountOperationError("conflicted")),
      ),
    });
    await failing.operations
      .deletePlatformServiceAccount("psa-1")
      .catch(() => undefined);
    const { operations, published } = setup();
    await operations.listPlatformServiceAccounts(listRequest);

    for (const probe of [...published, ...failing.published]) {
      expect(names.has(probe.name)).toBe(true);
    }
    for (const entry of platformServiceAccountProbeCatalog) {
      expect(entry.owner).toBe("platform-service-account");
      expect(Object.keys(entry.fields)).not.toContain("name");
    }
  });

  it("passes the invocation context to the control plane", async () => {
    const controller = new AbortController();
    const { operations, plane } = setup();

    await operations.listPlatformServiceAccountGateways(
      "psa-1",
      { page: 2, size: 20 },
      controller.signal,
    );
    await operations.addPlatformServiceAccountOwner("psa-1", "ada");

    expect(plane.listGateways).toHaveBeenCalledWith(
      "psa-1",
      { page: 2, size: 20 },
      { correlationId: "correlation-1", signal: controller.signal },
    );
    expect(plane.addOwner).toHaveBeenCalledWith("psa-1", "ada", {
      correlationId: "correlation-1",
    });
  });

  // Verifies: WEB-PSA-25
  it("reads the repository link context with the signal and no source data in facts", async () => {
    const controller = new AbortController();
    const { operations, plane, published } = setup();

    await expect(
      operations.getPlatformServiceAccountRepositoryLinkContext(
        "repo-1",
        controller.signal,
      ),
    ).resolves.toEqual(linkContext);

    expect(plane.getRepositoryLinkContext).toHaveBeenCalledWith("repo-1", {
      correlationId: "correlation-1",
      signal: controller.signal,
    });
    const serialized = JSON.stringify(published);
    expect(serialized).not.toContain("repo-1");
    expect(serialized).not.toContain("acme/platform");
    expect(serialized).not.toContain(linkContext.verifiedCommitSha);
  });

  it("publishes the loaded fact with the item count of list reads", async () => {
    const { operations, published } = setup();

    await operations.listPlatformServiceAccounts(listRequest);
    await operations.getPlatformServiceAccount("psa-1");
    await operations.listPlatformServiceAccountGateways("psa-1", {
      page: 1,
      size: 20,
    });
    await operations.listPlatformServiceAccountOwners("psa-1");
    await operations.searchPlatformServiceAccountOwnerDirectory("psa-1", "a");
    await operations.createPlatformServiceAccount({ name: "fleet-bot" });

    expect(
      published
        .filter(({ name }) => name === "platform-service-account.loaded")
        .map(({ fields }) => fields),
    ).toEqual([
      { action: "list", itemCount: 2 },
      { action: "get", itemCount: 1 },
      { action: "list-gateways", itemCount: 1 },
      { action: "list-owners", itemCount: 1 },
      { action: "search-owner-directory", itemCount: 2 },
    ]);
    const loaded = published.find(
      ({ name }) => name === "platform-service-account.loaded",
    );
    expect(loaded?.context).toEqual({
      correlationId: "correlation-1",
      traceId: "0123456789abcdef0123456789abcdef",
    });
  });

  // Verifies: WEB-PSA-22
  it("never publishes the one-time client secret", async () => {
    const { operations, published } = setup();

    const created = await operations.createPlatformServiceAccount({
      name: "fleet-bot",
    });
    const regenerated =
      await operations.regeneratePlatformServiceAccountSecret("psa-1");

    expect(created.credential.clientSecret).toBe(secret);
    expect(regenerated.credential.clientSecret).toBe(secret);
    expect(published.length).toBeGreaterThan(0);
    expect(JSON.stringify(published)).not.toContain(secret);
    expect(JSON.stringify(published)).not.toContain("fleet-bot");
  });

  // Verifies: WEB-PSA-22.01
  it("publishes one started and one conflicted fact for a refused delete", async () => {
    const refusal = new PlatformServiceAccountOperationError("conflicted", {
      code: "service_account_sole_gateway_owner",
      operationId: "op-9",
      soleOwnerRefusal: { gatewayIds: ["gw-1"], hiddenCount: 1 },
      statusCode: 409,
    });
    const { operations, published } = setup({
      deleteAccount: vi.fn(() => Promise.reject(refusal)),
    });

    const error: unknown = await operations
      .deletePlatformServiceAccount("psa-1")
      .catch((reason: unknown) => reason);

    expect(error).toBe(refusal);
    expect(error).toMatchObject({
      soleOwnerRefusal: { gatewayIds: ["gw-1"], hiddenCount: 1 },
    });
    expect(count(published, "platform-service-account.workflow.started")).toBe(
      1,
    );
    expect(
      count(published, "platform-service-account.workflow.completed"),
    ).toBe(1);
    const terminal = published.at(-1);
    expect(terminal?.name).toBe("platform-service-account.workflow.completed");
    expect(terminal?.fields).toEqual({
      action: "delete",
      failureKind: "conflicted",
      outcome: "conflicted",
    });
    expect(terminal?.context.operationId).toBe("op-9");
    expect(JSON.stringify(published)).not.toContain("gw-1");
  });

  it("publishes a denied fact for a 403", async () => {
    const { operations, published } = setup({
      createAccount: vi.fn(() =>
        Promise.reject(
          new PlatformServiceAccountOperationError("denied", {
            statusCode: 403,
          }),
        ),
      ),
    });

    await expect(
      operations.createPlatformServiceAccount({ name: "fleet-bot" }),
    ).rejects.toMatchObject({ kind: "denied" });

    expect(workflowNames(published)).toHaveLength(4);
    const dependency = published.find(
      ({ name }) => name === "platform-service-account.dependency.completed",
    );
    expect(dependency?.fields).toEqual({
      action: "create",
      failureKind: "denied",
      outcome: "denied",
    });
    expect(dependency?.context.parentInvocationId).toBe("correlation-1");
    expect(published.at(-1)?.fields).toMatchObject({ outcome: "denied" });
    expect(
      published.some(({ name }) => name === "platform-service-account.loaded"),
    ).toBe(false);
  });

  it("reports cancellation as a cancelled outcome", async () => {
    const abort = Object.assign(new Error("aborted"), { name: "AbortError" });
    const { operations, published } = setup({
      listAccounts: vi.fn(() => Promise.reject(abort)),
    });

    await expect(
      operations.listPlatformServiceAccounts(listRequest),
    ).rejects.toBe(abort);

    expect(workflowNames(published)).toHaveLength(4);
    expect(published.at(-1)?.fields).toEqual({
      action: "list",
      failureKind: "cancelled",
      outcome: "cancelled",
    });
  });

  it.each(failedCases)(
    "reports a $failureKind failure as a failed outcome",
    async ({ failure, failureKind }) => {
      const { operations, published } = setup({
        regenerateSecret: vi.fn(() => Promise.reject(failure)),
      });

      await expect(
        operations.regeneratePlatformServiceAccountSecret("psa-1"),
      ).rejects.toBe(failure);

      expect(
        count(published, "platform-service-account.workflow.started"),
      ).toBe(1);
      expect(
        count(published, "platform-service-account.workflow.completed"),
      ).toBe(1);
      expect(published.at(-1)?.fields).toEqual({
        action: "regenerate-secret",
        failureKind,
        outcome: "failed",
      });
      expect(published.at(-1)?.context.operationId).toBeUndefined();
    },
  );
});
