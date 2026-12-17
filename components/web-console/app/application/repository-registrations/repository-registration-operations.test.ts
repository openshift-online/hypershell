import { encodeForgeComponent } from "@openshift-online/hypershell-gateway-management-ui";
import { describe, expect, it, vi } from "vitest";

import {
  buildRegistrationGuidance,
  canRequestVerification,
  yamlDoubleQuoted,
} from "./registration-guidance";
import { createRepositoryRegistrationOperations } from "./repository-registration-operations";
import {
  repositoryRegistrationActions,
  repositoryRegistrationProbeCatalog,
  type RepositoryRegistrationProbe,
} from "./repository-registration-probes";
import {
  RepositoryRegistrationOperationError,
  repositoryRegistrationTslSearch,
  isRepositoryVerificationAnswered,
  repositoryVerificationAnswer,
  retryAfterSeconds,
  verifiedRepositoryRegistrationTslSearch,
  type RepositoryRegistration,
  type RepositoryRegistrationControlPlane,
} from "./repository-registration-types";

const repository: RepositoryRegistration = {
  challenge: "hsrc_secret_challenge",
  challengeId: "hsreg-r1",
  createdAt: "2026-12-01T00:00:00Z",
  enforceWouldBlock: ["repository_not_verified"],
  forgeDefaultBranch: "main",
  forgeFullName: "acme/app",
  forgeOwnerId: "42",
  forgeRepositoryId: "123456789",
  id: "r1",
  importAllowed: false,
  importPath: "",
  importSource: "none",
  importStatus:
    "PlatformServiceAccount/ci-bot: invalid_owner: secret-import-detail",
  instanceUrl: "https://api.hyp0.infra.hypershell.app",
  lastCheckedAt: "2026-12-01T00:00:05Z",
  lastCheckMessage: "",
  lastCheckReason: "Observed",
  name: "app",
  owners: [],
  provider: "github",
  pullRequest: {
    author: "user-a",
    number: 7,
    title: "Secret title",
    url: "https://github.com/acme/app/pull/7",
  },
  registrant: "user-a",
  url: "https://github.com/acme/app",
  verificationMode: "enforce",
  verificationReason: "AwaitingProof",
  verificationState: "Pending",
  verifiedCommitSha: "",
};

function setup(overrides: Partial<RepositoryRegistrationControlPlane> = {}) {
  const published: RepositoryRegistrationProbe[] = [];
  const controlPlane: RepositoryRegistrationControlPlane = {
    deleteRepository: vi.fn(() => Promise.resolve()),
    getRepository: vi.fn(() => Promise.resolve(repository)),
    listRepositories: vi.fn(() =>
      Promise.resolve({
        items: [repository, repository],
        page: 1,
        size: 20,
        total: 2,
      }),
    ),
    requestVerification: vi.fn(() =>
      Promise.resolve({ verificationRequestedAt: "2026-12-11T20:53:27Z" }),
    ),
    createRepository: vi.fn(() => Promise.resolve(repository)),
    findVerifiedRepository: vi.fn(() =>
      Promise.resolve({ id: "r-7", name: "tools" }),
    ),
    ...overrides,
  };
  const operations = createRepositoryRegistrationOperations({
    controlPlane,
    probes: { publish: (probe) => published.push(probe) },
    runtime: {
      createCorrelationId: () => "correlation-1",
      createTraceId: () => "0123456789abcdef0123456789abcdef",
      now: () => "2026-12-11T00:00:00.000Z",
    },
  });
  const spies = controlPlane as unknown as Readonly<
    Record<keyof RepositoryRegistrationControlPlane, ReturnType<typeof vi.fn>>
  >;
  return { controlPlane: spies, operations, published };
}

describe("repository registration operations", () => {
  // Verifies: WEB-REPO-09
  it("publishes started, dependency, loaded, and one terminal fact", async () => {
    const { controlPlane, operations, published } = setup();
    const page = await operations.listRepositoryRegistrations({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
    expect(page.items).toHaveLength(2);
    expect(published.map((probe) => probe.name)).toEqual([
      "repository-registration.workflow.started",
      "repository-registration.dependency.attempted",
      "repository-registration.dependency.completed",
      "repository-registration.loaded",
      "repository-registration.workflow.completed",
    ]);
    expect(published[3]?.fields).toEqual({ action: "list", itemCount: 2 });
    expect(controlPlane.listRepositories).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-REPO-17, WEB-REPO-18
  it("keeps the challenge and the pull request out of every probe", async () => {
    const { operations, published } = setup();
    await operations.getRepositoryRegistration("r1");
    await operations.listRepositoryRegistrations({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
    const text = JSON.stringify(published);
    expect(text).not.toContain("secret-import-detail");
    expect(text).not.toContain("invalid_owner");
    expect(text).not.toContain("hsrc_secret_challenge");
    expect(text).not.toContain("Secret title");
    expect(text).not.toContain("user-a");
    expect(text).not.toContain("acme");
  });

  // Verifies: WEB-REPO-07, WEB-REPO-08
  it("ends a 429 with the outcome refused and the refusal rate_limited", async () => {
    const rateLimited = new RepositoryRegistrationOperationError(
      "rate-limited",
      { operationId: "op-1", retryAfterSeconds: 17, statusCode: 429 },
    );
    const { operations, published } = setup({
      requestVerification: vi.fn(() => Promise.reject(rateLimited)),
    });
    const request = operations.requestRepositoryVerification("r1");
    await expect(request).rejects.toBe(rateLimited);
    const terminal = published.at(-1);
    expect(terminal?.name).toBe("repository-registration.workflow.completed");
    expect(terminal?.fields).toEqual({
      action: "request-verification",
      failureKind: "rate-limited",
      outcome: "refused",
      refusal: "rate_limited",
    });
    expect(
      published.filter(
        (probe) => probe.name === "repository-registration.workflow.completed",
      ),
    ).toHaveLength(1);
  });

  it("maps a closed registration to the outcome conflicted", async () => {
    const { operations, published } = setup({
      requestVerification: vi.fn(() =>
        Promise.reject(new RepositoryRegistrationOperationError("conflicted")),
      ),
    });
    await expect(
      operations.requestRepositoryVerification("r1"),
    ).rejects.toBeInstanceOf(RepositoryRegistrationOperationError);
    expect(published.at(-1)?.fields).toMatchObject({
      outcome: "conflicted",
      refusal: null,
    });
  });

  // Verifies: WEB-REPO-09
  it("keeps the action catalog and the probe catalog in agreement", async () => {
    const { operations, published } = setup();
    await operations.listRepositoryRegistrations({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
    await operations.getRepositoryRegistration("r1");
    await operations.requestRepositoryVerification("r1");
    await operations.registerRepository({
      name: "acme/app",
      provider: "github",
      url: "https://github.com/acme/app",
    });
    await operations.findVerifiedRepositoryRegistration(
      "https://github.com/acme/tools",
    );
    await operations.deleteRepositoryRegistration("r1");
    operations.recordRepositoryDeleteRequested("row", "single");
    const names = new Set<string>(
      repositoryRegistrationProbeCatalog.map(({ name }) => name),
    );
    for (const probe of published) {
      expect(names.has(probe.name)).toBe(true);
    }
    expect(names.size).toBe(new Set(published.map(({ name }) => name)).size);
    expect(
      new Set(
        published.flatMap((probe) =>
          "action" in probe.fields ? [probe.fields.action] : [],
        ),
      ),
    ).toEqual(new Set(repositoryRegistrationActions));
  });

  // Verifies: WEB-REPO-09, WEB-REPO-16
  it("publishes one started and one succeeded fact for a delete", async () => {
    const { controlPlane, operations, published } = setup();
    await operations.deleteRepositoryRegistration("r1");
    expect(controlPlane.deleteRepository).toHaveBeenCalledWith("r1", {
      correlationId: "correlation-1",
    });
    expect(published.map((probe) => probe.name)).toEqual([
      "repository-registration.workflow.started",
      "repository-registration.dependency.attempted",
      "repository-registration.dependency.completed",
      "repository-registration.workflow.completed",
    ]);
    expect(published.at(-1)?.fields).toEqual({
      action: "delete",
      failureKind: null,
      outcome: "succeeded",
      refusal: null,
    });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-16
  it.each([
    [
      "in_use",
      new RepositoryRegistrationOperationError("conflicted", {
        code: "repository_in_use",
        detail: "R1 is referenced by agent runtimes reviewer (ar-1).",
        statusCode: 409,
      }),
    ],
    [
      "denied",
      new RepositoryRegistrationOperationError("denied", { statusCode: 403 }),
    ],
    [
      "already_deleted",
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    ],
    [
      "delete_incomplete",
      new RepositoryRegistrationOperationError("unavailable", {
        code: "repository_delete_incomplete",
        detail: "Gateway gw-a remains.",
        statusCode: 503,
      }),
    ],
  ] as const)(
    "ends a delete with the refusal %s and no reason text",
    async (refusal, error) => {
      const { operations, published } = setup({
        deleteRepository: vi.fn(() => Promise.reject(error)),
      });
      await expect(operations.deleteRepositoryRegistration("r1")).rejects.toBe(
        error,
      );
      const terminals = published.filter(
        (probe) => probe.name === "repository-registration.workflow.completed",
      );
      expect(terminals).toHaveLength(1);
      expect(terminals[0]?.fields).toMatchObject({
        action: "delete",
        outcome: "refused",
        refusal,
      });
      const text = JSON.stringify(published);
      expect(text).not.toContain("reviewer");
      expect(text).not.toContain("gw-a");
      expect(text).not.toContain("r1");
    },
  );

  // Verifies: WEB-REPO-09, WEB-REPO-16.05
  it.each([
    [
      new RepositoryRegistrationOperationError("unavailable", {
        code: "session_store_unavailable",
        statusCode: 503,
      }),
      "unavailable",
    ],
    [
      new RepositoryRegistrationOperationError("conflicted", {
        code: "HYPERSHELL-409",
        statusCode: 409,
      }),
      "conflicted",
    ],
    [
      new RepositoryRegistrationOperationError("unavailable", {
        noResponse: true,
      }),
      "unavailable",
    ],
  ] as const)(
    "ends any other delete failure without a refusal",
    async (error, failureKind) => {
      const { operations, published } = setup({
        deleteRepository: vi.fn(() => Promise.reject(error)),
      });
      await expect(operations.deleteRepositoryRegistration("r1")).rejects.toBe(
        error,
      );
      expect(published.at(-1)?.fields).toMatchObject({
        action: "delete",
        failureKind,
        refusal: null,
      });
      expect(published.at(-1)?.fields).not.toMatchObject({
        outcome: "succeeded",
      });
    },
  );

  // Verifies: WEB-REPO-09
  it("records an opened delete confirmation with bounded fields only", () => {
    const { operations, published } = setup();
    operations.recordRepositoryDeleteRequested("guidance", "typed");
    expect(published).toHaveLength(1);
    expect(published[0]?.name).toBe("repository-registration.delete-requested");
    expect(published[0]?.fields).toEqual({
      confirmation: "typed",
      entryPoint: "guidance",
    });
    expect(Object.isFrozen(published[0])).toBe(true);
  });

  it("passes the invocation context to the control plane", async () => {
    const controller = new AbortController();
    const { controlPlane, operations } = setup();
    await operations.getRepositoryRegistration("r1", controller.signal);
    await expect(
      operations.requestRepositoryVerification("r1"),
    ).resolves.toEqual({ verificationRequestedAt: "2026-12-11T20:53:27Z" });
    expect(controlPlane.getRepository).toHaveBeenCalledWith("r1", {
      correlationId: "correlation-1",
      signal: controller.signal,
    });
    expect(controlPlane.requestVerification).toHaveBeenCalledWith("r1", {
      correlationId: "correlation-1",
    });
  });
});

describe("register operations", () => {
  const createRequest = {
    name: "App repo",
    provider: "github",
    url: "https://github.com/acme/app",
  } as const;

  // Verifies: WEB-REPO-09, WEB-REPO-12
  it("sends the register request through the executor", async () => {
    const { controlPlane, operations, published } = setup();
    await expect(operations.registerRepository(createRequest)).resolves.toBe(
      repository,
    );
    expect(controlPlane.createRepository).toHaveBeenCalledWith(createRequest, {
      correlationId: "correlation-1",
    });
    expect(published.map((probe) => probe.name)).toEqual([
      "repository-registration.workflow.started",
      "repository-registration.dependency.attempted",
      "repository-registration.dependency.completed",
      "repository-registration.workflow.completed",
    ]);
    expect(published.at(-1)?.fields).toEqual({
      action: "register",
      failureKind: null,
      outcome: "succeeded",
      refusal: null,
    });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-09.02
  it.each([
    [
      "invalid",
      400,
      "repository_not_public",
      "refused",
      "repository_not_public",
    ],
    ["invalid", 400, "invalid_url", "refused", "invalid_url"],
    [
      "invalid",
      400,
      "repository_url_not_canonical",
      "refused",
      "repository_url_not_canonical",
    ],
    [
      "invalid",
      400,
      "repository_host_not_supported",
      "refused",
      "repository_host_not_supported",
    ],
    ["invalid", 400, "HYPERSHELL-400", "refused", "other"],
    [
      "conflicted",
      409,
      "repository_url_conflict",
      "conflicted",
      "repository_url_conflict",
    ],
    [
      "rate-limited",
      429,
      "repository_pending_limit",
      "refused",
      "repository_pending_limit",
    ],
    ["unavailable", 503, "forge_unavailable", "failed", "forge_unavailable"],
    ["unavailable", 503, "session_store_unavailable", "failed", "other"],
    ["denied", 403, "HYPERSHELL-403", "denied", "other"],
  ] as const)(
    "ends a %s %i %s register with a bounded refusal",
    async (kind, statusCode, code, outcome, refusal) => {
      const failure = new RepositoryRegistrationOperationError(kind, {
        canonicalUrl: "https://github.com/acme/new",
        code,
        conflictUrl: "https://github.com/acme/tools",
        statusCode,
      });
      const { operations, published } = setup({
        createRepository: vi.fn(() => Promise.reject(failure)),
      });
      await expect(operations.registerRepository(createRequest)).rejects.toBe(
        failure,
      );
      const terminals = published.filter(
        (probe) => probe.name === "repository-registration.workflow.completed",
      );
      expect(terminals).toHaveLength(1);
      expect(terminals[0]?.fields).toEqual({
        action: "register",
        failureKind: kind,
        outcome,
        refusal,
      });
      const text = JSON.stringify(published);
      expect(text).not.toContain("acme");
      expect(text).not.toContain("App repo");
    },
  );

  // Verifies: WEB-REPO-09
  it("gives a register with no response no refusal", async () => {
    const failure = new RepositoryRegistrationOperationError("unavailable", {
      noResponse: true,
    });
    const { operations, published } = setup({
      createRepository: vi.fn(() => Promise.reject(failure)),
    });
    await expect(operations.registerRepository(createRequest)).rejects.toBe(
      failure,
    );
    expect(published.at(-1)?.fields).toEqual({
      action: "register",
      failureKind: "unavailable",
      outcome: "failed",
      refusal: null,
    });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-13.03
  it("finds the verified registration of a URL, and skips a long URL", async () => {
    const { controlPlane, operations, published } = setup();
    await expect(
      operations.findVerifiedRepositoryRegistration(
        "https://github.com/acme/tools",
      ),
    ).resolves.toEqual({ id: "r-7", name: "tools" });
    expect(controlPlane.findVerifiedRepository).toHaveBeenCalledWith(
      "https://github.com/acme/tools",
      { correlationId: "correlation-1" },
    );
    expect(published.at(-1)?.fields).toMatchObject({
      action: "find-verified",
      outcome: "succeeded",
    });
    expect(JSON.stringify(published)).not.toContain("tools");

    const long = `https://github.com/acme/${"a".repeat(180)}`;
    expect(long.length).toBeGreaterThan(200);
    await expect(
      operations.findVerifiedRepositoryRegistration(long),
    ).resolves.toBeNull();
    expect(controlPlane.findVerifiedRepository).toHaveBeenCalledTimes(1);
  });
});

describe("repository registration helpers", () => {
  // Verifies: WEB-REPO-07, PLAT-DATA-43
  it("answers a request when the answer is not earlier than the request", () => {
    const requested = "2026-12-11T20:53:27.123456Z";
    const answered = (verificationRequestAnsweredAt?: string) =>
      isRepositoryVerificationAnswered(
        verificationRequestAnsweredAt === undefined
          ? {}
          : { verificationRequestAnsweredAt },
        requested,
      );
    expect(answered("2026-12-11T20:53:29Z")).toBe(true);
    expect(answered(requested)).toBe(true);
    expect(answered("2026-12-11T20:53:27.123457Z")).toBe(true);
    expect(answered("2026-12-11T20:53:27.123455Z")).toBe(false);
    expect(answered("2026-12-11T20:53:27.123Z")).toBe(false);
    expect(answered("2026-12-11T20:53:26Z")).toBe(false);
    expect(answered(undefined)).toBe(false);
    expect(answered("not a time")).toBe(false);
    // A 202 without verification_requested_at counts as unanswered.
    expect(
      isRepositoryVerificationAnswered(
        { verificationRequestAnsweredAt: "2026-12-11T20:53:29Z" },
        undefined,
      ),
    ).toBe(false);
  });

  // Verifies: WEB-REPO-05, WEB-REPO-07
  it("never reports an unknown check outcome as a successful read", () => {
    const answer = (lastCheckReason: string, verificationState = "Pending") =>
      repositoryVerificationAnswer({
        lastCheckReason,
        verificationReason: "RegistrationFileMissing",
        verificationState,
      });
    expect(answer("ForgeUnavailable")).toEqual({
      kind: "read-failed",
      reason: "ForgeUnavailable",
    });
    expect(answer("ForgeCredentialRejected", "Verified").kind).toBe(
      "read-failed",
    );
    expect(answer("Observed")).toEqual({
      kind: "not-verified",
      reason: "RegistrationFileMissing",
    });
    expect(answer("Observed", "Verified").kind).toBe("verified");
    expect(answer("SomethingNew", "Verified")).toEqual({
      kind: "unknown",
      reason: "SomethingNew",
    });
    expect(answer("").kind).toBe("unknown");
  });

  // Verifies: WEB-REPO-07
  it("reads Retry-After as whole seconds, else 60", () => {
    expect(retryAfterSeconds("17")).toBe(17);
    expect(retryAfterSeconds(undefined)).toBe(60);
    expect(retryAfterSeconds("soon")).toBe(60);
    expect(retryAfterSeconds("-3")).toBe(60);
  });

  // Verifies: WEB-REPO-03
  it("escapes the search literal for TSL", () => {
    expect(repositoryRegistrationTslSearch({ search: "my_app's%" })).toBe(
      "(name ilike '%my\\_app''s\\%%' or url ilike '%my\\_app''s\\%%')",
    );
    expect(
      repositoryRegistrationTslSearch({ search: "", state: "Expired" }),
    ).toBe("verification_state = 'Expired'");
  });

  // Verifies: WEB-REPO-09, WEB-REPO-13.03
  it("escapes the conflicting URL as a literal for the verified lookup", () => {
    expect(
      verifiedRepositoryRegistrationTslSearch("https://github.com/acme/tools"),
    ).toBe(
      "url ilike 'https://github.com/acme/tools' and verification_state = 'Verified'",
    );
    expect(
      verifiedRepositoryRegistrationTslSearch("https://github.com/a_b/o'k%"),
    ).toBe(
      "url ilike 'https://github.com/a\\_b/o''k\\%' and verification_state = 'Verified'",
    );
  });

  // Verifies: PLAT-DATA-45
  it("quotes and encodes guidance values", () => {
    expect(yamlDoubleQuoted('a"b\\c\u2028')).toBe('"a\\"b\\\\c\\u2028"');
    expect(encodeForgeComponent("a b/\u00e9~")).toBe("a%20b%2F%C3%A9~");
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.02
  it("gives the view link with each edit link of Change the file", () => {
    const guidance = buildRegistrationGuidance(
      {
        ...repository,
        forgeDefaultBranch: "release/2.x",
        owners: ["maint-1", "maint-2"],
        verificationReason: "RegistrationEntryMismatch",
        verificationState: "Unverified",
      },
      "maint-1",
    );
    expect(guidance.kind).toBe("change_file");
    expect(guidance.viewLink).toBe(
      "https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml",
    );
    expect(guidance.editLink).toBe(
      "https://github.com/acme/app/edit/release/2.x/.hypershell/registration.yaml",
    );
    expect(guidance.verifiedViewLink).toBeNull();
    expect(guidance.verifiedEditLink).toBeNull();
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.10
  it("links a verified registration to the file that verified it", () => {
    const sha = "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e";
    const verified = {
      ...repository,
      owners: ["maint-1"],
      verificationReason: "Verified",
      verificationState: "Verified",
      verifiedCommitSha: sha,
    };
    const guidance = buildRegistrationGuidance(verified, "maint-1");
    expect(guidance.kind).toBe("verified");
    expect(guidance.verifiedViewLink).toBe(
      `https://github.com/acme/app/blob/${sha}/.hypershell/registration.yaml`,
    );
    expect(guidance.verifiedEditLink).toBe(
      "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
    );
    expect(guidance.editLink).toBeNull();
    expect(guidance.newFileLink).toBeNull();
    expect(guidance.viewLink).toBeNull();

    const noBranch = buildRegistrationGuidance(
      { ...verified, forgeDefaultBranch: "" },
      "maint-1",
    );
    expect(noBranch.verifiedViewLink).toBe(guidance.verifiedViewLink);
    expect(noBranch.verifiedEditLink).toBeNull();

    const noCommit = buildRegistrationGuidance(
      { ...verified, verifiedCommitSha: "4f2c9e1" },
      "maint-1",
    );
    expect(noCommit.verifiedViewLink).toBeNull();
    expect(noCommit.verifiedEditLink).toBeNull();
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.10
  it("gives no view link to the kinds without the file", () => {
    for (const input of [
      { ...repository, verificationState: "Superseded" },
      { ...repository, instanceUrl: "" },
      { ...repository, verificationReason: "RepositoryNotPublic" },
      { ...repository, challenge: "" },
      { ...repository, forgeDefaultBranch: "" },
    ]) {
      const guidance = buildRegistrationGuidance(input, "user-a");
      expect(guidance.viewLink).toBeNull();
      expect(guidance.verifiedViewLink).toBeNull();
      expect(guidance.verifiedEditLink).toBeNull();
    }
  });

  // Verifies: WEB-REPO-06
  it("hides an entry that needs a username in no-auth mode", () => {
    const anonymous = { ...repository, owners: [], registrant: "" };
    expect(buildRegistrationGuidance(anonymous, "").kind).toBe("hidden");
    expect(buildRegistrationGuidance(anonymous, "user-b").kind).toBe(
      "add_file",
    );
  });

  // Verifies: WEB-REPO-07
  it("offers Verify now to the registrant, an owner, and an admin", () => {
    const signedIn = {
      isAuthDisabled: false,
      isPlatformAdmin: false,
      username: "user-a",
    };
    expect(canRequestVerification(repository, signedIn)).toBe(true);
    expect(
      canRequestVerification(repository, { ...signedIn, username: "user-b" }),
    ).toBe(false);
    expect(
      canRequestVerification(
        { ...repository, owners: ["user-b"] },
        { ...signedIn, username: "user-b" },
      ),
    ).toBe(true);
    expect(
      canRequestVerification(repository, {
        ...signedIn,
        isPlatformAdmin: true,
        username: "admin",
      }),
    ).toBe(true);
    expect(
      canRequestVerification(
        { ...repository, verificationState: "Verified" },
        signedIn,
      ),
    ).toBe(false);
    expect(
      canRequestVerification({ ...repository, instanceUrl: "" }, signedIn),
    ).toBe(false);
  });
});
