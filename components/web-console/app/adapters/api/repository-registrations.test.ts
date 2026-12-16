import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it, vi } from "vitest";

import { buildRegistrationGuidance } from "../../application/repository-registrations/registration-guidance";
import {
  repositoryRegistrationLookupUrlMaxLength,
  RepositoryRegistrationOperationError,
  type RepositoryRegistrationListRequest,
} from "../../application/repository-registrations/repository-registration-types";
import { createPolicyTransport } from "./policy-transport";
import {
  canonicalUrlOfReason,
  conflictUrlOfReason,
  createRepositoryRegistrationControlPlaneAdapter,
  repositoryListQuery,
  readRepositoryLinkContext,
  repositoryRegistrationFailureKindForStatus,
  toAcceptedRepositoryVerification,
  toRepositoryLinkContext,
  toRepositoryRegistration,
} from "./repository-registrations";

const base = "/api/hypershell/ext/repositories";
const context = { correlationId: "correlation-1" };

const apiRepository = {
  challenge: "hsrc_abc",
  challenge_id: "hsreg-r1",
  created_at: "2026-12-01T00:00:00Z",
  enforce_would_block: ["repository_not_verified"],
  forge_default_branch: "main",
  forge_full_name: "acme/app",
  forge_owner_id: 42,
  forge_repository_id: "123456789",
  href: "/api/hypershell/ext/repositories/r1",
  id: "r1",
  import_allowed: false,
  import_source: "none",
  instance_url: "https://api.hyp0.infra.hypershell.app",
  kind: "Repository",
  last_check_message: "",
  last_check_reason: "Observed",
  last_checked_at: "2026-12-01T00:00:05Z",
  name: "app",
  owners: [],
  pending_expires_at: "2026-12-25T06:00:00Z",
  provider: "github",
  pull_request: {
    author: "user-a",
    number: 7,
    title: "<b>Register</b>",
    url: "https://github.com/acme/app/pull/7",
  },
  registrant: "user-a",
  url: "https://github.com/acme/app",
  verification_mode: "enforce",
  verification_reason: "AwaitingProof",
  verification_request_answered_at: null,
  verification_requested_at: null,
  verification_state: "Pending",
  verified_at: null,
  verified_commit_sha: "",
};

const listRequest: RepositoryRegistrationListRequest = {
  order: "desc",
  page: 1,
  search: "",
  size: 20,
  sort: "created_at",
};

function json(
  status: number,
  body: unknown,
  headers: Record<string, string> = {},
): Response {
  return new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json", ...headers },
    status,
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
  const adapter = createRepositoryRegistrationControlPlaneAdapter(() =>
    createPolicyTransport(fetchImplementation),
  );
  const request = (index = 0) => {
    const [input, init] = fetchImplementation.mock.calls[index] ?? [];
    return {
      method: init?.method,
      url: typeof input === "string" ? input : "",
    };
  };
  const body = (index = 0): unknown => {
    const init = fetchImplementation.mock.calls[index]?.[1];
    return typeof init?.body === "string"
      ? (JSON.parse(init.body) as unknown)
      : undefined;
  };
  return { adapter, body, request };
}

async function failure(task: Promise<unknown>) {
  try {
    await task;
  } catch (error) {
    return error;
  }
  throw new Error("expected a failure");
}

interface GoldenCase {
  expected: Record<string, unknown>;
  name: string;
  repository: unknown;
  username: string;
}

const goldenPath = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../../../tests/fixtures/registration-guidance/golden.json",
);

describe("registration guidance golden cases", () => {
  // Verifies: PLAT-DATA-45, WEB-REPO-06, WEB-REPO-10
  const golden = JSON.parse(readFileSync(goldenPath, "utf8")) as {
    cases: GoldenCase[];
  };

  it("has cases", () => {
    expect(golden.cases.length).toBeGreaterThan(0);
  });

  it.each(golden.cases.map((entry) => [entry.name, entry] as const))(
    "%s",
    (_name, entry) => {
      const guidance = buildRegistrationGuidance(
        toRepositoryRegistration(entry.repository),
        entry.username,
      );
      const actual: Record<string, unknown> = {
        commit_message: guidance.commitMessage,
        edit_link: guidance.editLink,
        entry: guidance.entry,
        file_content: guidance.fileContent,
        kind: guidance.kind,
        new_file_link: guidance.newFileLink,
      };
      for (const [key, value] of Object.entries(entry.expected)) {
        expect(actual[key], key).toBe(value);
      }
    },
  );
});

describe("repository registration adapter", () => {
  // Verifies: WEB-REPO-03, WEB-REPO-04
  it("maps a Repository and keeps pull request text as data", () => {
    const repository = toRepositoryRegistration(apiRepository);
    expect(repository).toMatchObject({
      challenge: "hsrc_abc",
      enforceWouldBlock: ["repository_not_verified"],
      forgeOwnerId: "42",
      forgeRepositoryId: "123456789",
      importAllowed: false,
      pendingExpiresAt: "2026-12-25T06:00:00Z",
      pullRequest: {
        author: "user-a",
        number: 7,
        title: "<b>Register</b>",
        url: "https://github.com/acme/app/pull/7",
      },
      verificationState: "Pending",
    });
    expect(repository.verifiedAt).toBeUndefined();
    expect(repository.verificationRequestedAt).toBeUndefined();
  });

  // Verifies: WEB-REPO-09
  it("maps the last check and the answer to the last request", () => {
    const repository = toRepositoryRegistration({
      ...apiRepository,
      last_check_message:
        "The forge rejected the credential <b>[link](https://evil.example)</b>",
      last_check_reason: "ForgeCredentialRejected",
      last_checked_at: "2026-12-11T20:54:02.123456Z",
      verification_request_answered_at: "2026-12-11T20:54:02.123456Z",
      verification_requested_at: "2026-12-11T20:53:27Z",
    });
    expect(repository).toMatchObject({
      lastCheckMessage:
        "The forge rejected the credential <b>[link](https://evil.example)</b>",
      lastCheckReason: "ForgeCredentialRejected",
      lastCheckedAt: "2026-12-11T20:54:02.123456Z",
      verificationRequestAnsweredAt: "2026-12-11T20:54:02.123456Z",
      verificationRequestedAt: "2026-12-11T20:53:27Z",
    });
    const unchecked = toRepositoryRegistration({
      ...apiRepository,
      last_check_message: null,
      last_check_reason: null,
      last_checked_at: null,
    });
    expect(unchecked.lastCheckedAt).toBeUndefined();
    expect(unchecked.lastCheckMessage).toBe("");
    expect(unchecked.lastCheckReason).toBe("");
    expect(unchecked.verificationRequestAnsweredAt).toBeUndefined();
  });

  // Verifies: WEB-REPO-07, WEB-REPO-09
  it("keeps only the request time of a 202 body", () => {
    expect(
      toAcceptedRepositoryVerification({
        ...apiRepository,
        verification_requested_at: "2026-12-11T20:53:27.000001Z",
      }),
    ).toEqual({ verificationRequestedAt: "2026-12-11T20:53:27.000001Z" });
    expect(toAcceptedRepositoryVerification(apiRepository)).toEqual({});
    expect(toAcceptedRepositoryVerification(undefined)).toEqual({});
  });

  it("tolerates a pull request without title and author", () => {
    const repository = toRepositoryRegistration({
      ...apiRepository,
      challenge: null,
      pull_request: { number: 3, url: "https://github.com/acme/app/pull/3" },
    });
    expect(repository.challenge).toBeUndefined();
    expect(repository.pullRequest).toEqual({
      author: "",
      number: 3,
      title: "",
      url: "https://github.com/acme/app/pull/3",
    });
    expect(
      toRepositoryRegistration({ ...apiRepository, pull_request: null })
        .pullRequest,
    ).toBeUndefined();
  });

  // Verifies: WEB-REPO-03
  it("builds the list query with an escaped TSL search", () => {
    const query = repositoryListQuery({
      ...listRequest,
      order: "asc",
      search: "  my_app's%  ",
      sort: "name",
      state: "Pending",
    });
    expect(query.get("orderBy")).toBe("name asc");
    expect(query.get("page")).toBe("1");
    expect(query.get("size")).toBe("20");
    expect(query.get("search")).toBe(
      "(name ilike '%my\\_app''s\\%%' or url ilike '%my\\_app''s\\%%') and verification_state = 'Pending'",
    );
    expect(query.toString()).not.toContain("challenge");
    expect(repositoryListQuery(listRequest).has("search")).toBe(false);
  });

  it("keeps the longest list URL under 2 KiB", () => {
    const query = repositoryListQuery({
      ...listRequest,
      page: 999999999,
      search: "%_'\\".repeat(20),
      size: 100,
      state: "Superseded",
    });
    expect(`${base}?${query.toString()}`.length).toBeLessThan(2048);
    // Each character of a three-byte UTF-8 search is nine URL characters.
    const wide = repositoryListQuery({
      ...listRequest,
      page: 999999999,
      search: "\u20ac".repeat(60),
      size: 100,
      state: "Superseded",
    });
    expect(`${base}?${wide.toString()}`.length).toBeLessThan(2048);
  });

  it("reads one registration and a page", async () => {
    const { adapter, request } = setup(
      json(200, apiRepository),
      json(200, { items: [apiRepository], page: 2, size: 10, total: 11 }),
    );
    const repository = await adapter.getRepository("r 1", context);
    expect(repository).toMatchObject({ id: "r1" });
    expect(request(0)).toEqual({ method: "GET", url: `${base}/r%201` });
    const page = await adapter.listRepositories(
      { ...listRequest, page: 2, size: 10 },
      context,
    );
    expect(page).toMatchObject({ page: 2, size: 10, total: 11 });
    expect(page.items).toHaveLength(1);
    expect(request(1).url).toBe(
      `${base}?orderBy=created_at+desc&page=2&size=10`,
    );
  });

  // Verifies: WEB-REPO-09, WEB-REPO-11, WEB-REPO-17, WEB-REPO-18
  it("maps status as the import status in a detail and a list response", async () => {
    const status = [
      "PlatformServiceAccount: import_error: list CI providers failed",
      "PlatformServiceAccount/ci-bot: name_taken: <b>taken</b>",
    ].join("\n");
    const withStatus = { ...apiRepository, status };
    const { adapter } = setup(
      json(200, withStatus),
      json(200, {
        items: [withStatus, { ...apiRepository, id: "r2", status: null }],
        page: 1,
        size: 20,
        total: 2,
      }),
    );
    const repository = await adapter.getRepository("r1", context);
    expect(repository.importStatus).toBe(status);
    const page = await adapter.listRepositories(listRequest, context);
    expect(page.items.map((item) => item.importStatus)).toEqual([status, ""]);
  });

  // Verifies: WEB-REPO-09, WEB-REPO-17
  it("maps an absent or non-string status to the empty import status", () => {
    expect(toRepositoryRegistration(apiRepository).importStatus).toBe("");
    expect(
      toRepositoryRegistration({ ...apiRepository, status: 3 }).importStatus,
    ).toBe("");
  });

  // Verifies: WEB-REPO-07, WEB-REPO-08
  it("posts a verification request", async () => {
    const { adapter, request } = setup(
      json(202, {
        ...apiRepository,
        verification_requested_at: "2026-12-11T20:53:27Z",
      }),
    );
    await expect(adapter.requestVerification("r1", context)).resolves.toEqual({
      verificationRequestedAt: "2026-12-11T20:53:27Z",
    });
    expect(request()).toEqual({ method: "POST", url: `${base}/r1/verify` });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-15
  it("maps imported_resources with each field of PLAT-DATA-46", () => {
    const repository = toRepositoryRegistration({
      ...apiRepository,
      imported_resources: {
        counts: { CITrust: 1, Gateway: 1, PlatformServiceAccount: 1 },
        delete_refusal: "R1 is referenced by agent runtimes reviewer (ar-1).",
        gateways: ["gw-a"],
        platform_service_accounts: ["fullsend-hosted"],
        registered_ci_trusts: 2,
        total: 3,
      },
    });
    expect(repository.importedResources).toEqual({
      counts: { CITrust: 1, Gateway: 1, PlatformServiceAccount: 1 },
      deleteRefusal: "R1 is referenced by agent runtimes reviewer (ar-1).",
      gateways: ["gw-a"],
      platformServiceAccounts: ["fullsend-hosted"],
      registeredCiTrusts: 2,
      sources: [],
      total: 3,
    });
  });

  // Verifies: WEB-REPO-15.07, PLAT-DATA-46
  it("maps the source of each listed resource and drops unusable ones", () => {
    const sha = "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e";
    const repository = toRepositoryRegistration({
      ...apiRepository,
      import_path: "deploy/hypershell",
      imported_resources: {
        counts: { Gateway: 1, PlatformServiceAccount: 1 },
        gateways: ["gw-a"],
        platform_service_accounts: ["fullsend-hosted"],
        registered_ci_trusts: 0,
        sources: [
          {
            kind: "Gateway",
            name: "gw-a",
            source_commit_sha: sha,
            source_path: ".hypershell/gateway.yaml",
          },
          {
            kind: "PlatformServiceAccount",
            name: "fullsend-hosted",
            source_commit_sha: sha,
            source_path: null,
          },
          { kind: "CITrust", name: "trust-a" },
          { kind: "Gateway", name: "" },
          "not an object",
        ],
        total: 2,
      },
    });
    expect(repository.importPath).toBe("deploy/hypershell");
    expect(repository.importedResources?.sources).toEqual([
      {
        kind: "Gateway",
        name: "gw-a",
        sourceCommitSha: sha,
        sourcePath: ".hypershell/gateway.yaml",
      },
      {
        kind: "PlatformServiceAccount",
        name: "fullsend-hosted",
        sourceCommitSha: sha,
        sourcePath: "",
      },
    ]);
  });

  // Verifies: WEB-UIEX-10
  it("maps only the link fields of a Repository", () => {
    expect(
      toRepositoryLinkContext({
        ...apiRepository,
        import_path: "deploy",
        import_source: "legacy",
        verified_commit_sha: null,
      }),
    ).toStrictEqual({
      forgeDefaultBranch: "main",
      forgeFullName: "acme/app",
      importPath: "deploy",
      importSource: "legacy",
      provider: "github",
      url: "https://github.com/acme/app",
      verifiedCommitSha: "",
    });
    expect(toRepositoryLinkContext(null)).toStrictEqual({
      forgeDefaultBranch: "",
      forgeFullName: "",
      importPath: "",
      importSource: "",
      provider: "",
      url: "",
      verifiedCommitSha: "",
    });
  });

  // Verifies: WEB-UIEX-10
  it("reads the link context by ID with the abort signal", async () => {
    const request = vi.fn(() => Promise.resolve(apiRepository));
    const controller = new AbortController();

    const linkContext = await readRepositoryLinkContext(
      { request },
      "r 1",
      controller.signal,
    );

    expect(request).toHaveBeenCalledWith("GET", `${base}/r%201`, {
      signal: controller.signal,
    });
    expect(linkContext.forgeFullName).toBe("acme/app");
  });

  // Verifies: WEB-REPO-09, WEB-REPO-15
  it("maps an empty impact and keeps none when the field is absent", () => {
    expect(
      toRepositoryRegistration({
        ...apiRepository,
        imported_resources: {
          counts: {},
          gateways: [],
          platform_service_accounts: [],
          registered_ci_trusts: 0,
          total: 0,
        },
      }).importedResources,
    ).toEqual({
      counts: {},
      gateways: [],
      platformServiceAccounts: [],
      registeredCiTrusts: 0,
      sources: [],
      total: 0,
    });
    const absent = toRepositoryRegistration(apiRepository);
    expect(absent.importedResources).toBeUndefined();
    expect(
      toRepositoryRegistration({ ...apiRepository, imported_resources: null })
        .importedResources,
    ).toBeUndefined();
  });

  // Verifies: WEB-REPO-16
  it("deletes a registration", async () => {
    const { adapter, request } = setup(new Response(null, { status: 204 }));
    await expect(
      adapter.deleteRepository("r 1", context),
    ).resolves.toBeUndefined();
    expect(request()).toEqual({ method: "DELETE", url: `${base}/r%201` });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-16
  it.each([
    [
      409,
      "repository_in_use: R1 is referenced by agent runtimes reviewer (ar-1).",
      "conflicted",
      "repository_in_use",
      "R1 is referenced by agent runtimes reviewer (ar-1).",
    ],
    [
      503,
      "repository_delete_incomplete:   2 of 3 resources remain.",
      "unavailable",
      "repository_delete_incomplete",
      "2 of 3 resources remain.",
    ],
  ] as const)(
    "maps a %i delete failure with its code and detail",
    async (status, reason, kind, code, detail) => {
      const { adapter } = setup(
        json(status, {
          code: `HYPERSHELL-${String(status)}`,
          operation_id: "op-2",
          reason,
        }),
      );
      await expect(
        failure(adapter.deleteRepository("r1", context)),
      ).resolves.toMatchObject({
        code,
        detail,
        kind,
        operationId: "op-2",
        statusCode: status,
      });
    },
  );

  // Verifies: WEB-REPO-09, WEB-REPO-16
  it.each([
    [403, "HYPERSHELL-403", "denied", "HYPERSHELL-403"],
    [404, "HYPERSHELL-404", "not-found", "HYPERSHELL-404"],
    [409, "HYPERSHELL-409", "conflicted", "HYPERSHELL-409"],
    [
      503,
      "session_store_unavailable: the session store is down",
      "unavailable",
      "session_store_unavailable",
    ],
  ] as const)(
    "maps a %i delete failure without a detail",
    async (status, reason, kind, code) => {
      const { adapter } = setup(
        json(status, { code: `HYPERSHELL-${String(status)}`, reason }),
      );
      const error = await failure(adapter.deleteRepository("r1", context));
      expect(error).toMatchObject({ code, kind, statusCode: status });
      expect(
        (error as RepositoryRegistrationOperationError).detail,
      ).toBeUndefined();
    },
  );

  // Verifies: WEB-REPO-16
  it("maps a delete without a response to unavailable", async () => {
    const { adapter } = setup(new TypeError("Failed to fetch"));
    await expect(
      failure(adapter.deleteRepository("r1", context)),
    ).resolves.toMatchObject({ kind: "unavailable", noResponse: true });
  });

  // Verifies: WEB-REPO-09.01
  it("maps 429 with Retry-After to a rate-limited failure", async () => {
    const rateLimited = {
      code: "HYPERSHELL-429",
      kind: "Error",
      operation_id: "op-1",
      reason: "repository_verify_rate_limited: wait",
    };
    const { adapter } = setup(
      json(429, rateLimited, { "Retry-After": "40" }),
      json(429, rateLimited),
    );
    const first = await failure(adapter.requestVerification("r1", context));
    expect(first).toBeInstanceOf(RepositoryRegistrationOperationError);
    expect(first).toMatchObject({
      code: "repository_verify_rate_limited",
      kind: "rate-limited",
      operationId: "op-1",
      retryAfterSeconds: 40,
      statusCode: 429,
    });
    const second = await failure(adapter.requestVerification("r1", context));
    expect(second).toMatchObject({ retryAfterSeconds: 60 });
  });

  // Verifies: WEB-REPO-07, WEB-REPO-09
  it.each([
    [403, "HYPERSHELL-403", "denied", "HYPERSHELL-403"],
    [404, "HYPERSHELL-404", "not-found", "HYPERSHELL-404"],
    [
      409,
      "repository_registration_closed: the registration is Superseded",
      "conflicted",
      "repository_registration_closed",
    ],
    [
      503,
      "repository_verification_unavailable: verification is disabled",
      "unavailable",
      "repository_verification_unavailable",
    ],
  ] as const)(
    "maps a %i verification failure with its API error code",
    async (status, reason, kind, code) => {
      const { adapter } = setup(
        json(status, { code: `HYPERSHELL-${String(status)}`, reason }),
      );
      await expect(
        failure(adapter.requestVerification("r1", context)),
      ).resolves.toMatchObject({ code, kind, statusCode: status });
    },
  );

  it("maps a network failure to unavailable without a response", async () => {
    const { adapter } = setup(new TypeError("Failed to fetch"));
    await expect(
      failure(adapter.getRepository("r1", context)),
    ).resolves.toMatchObject({ kind: "unavailable", noResponse: true });
  });

  it.each([
    [400, "invalid"],
    [401, "denied"],
    [403, "denied"],
    [404, "not-found"],
    [409, "conflicted"],
    [422, "invalid"],
    [429, "rate-limited"],
    [503, "unavailable"],
    [418, "unknown"],
  ] as const)("maps status %i to %s", (status, kind) => {
    expect(repositoryRegistrationFailureKindForStatus(status)).toBe(kind);
  });
});

describe("register adapter", () => {
  const createRequest = {
    name: "acme/app",
    provider: "github",
    url: "https://github.com/acme/app",
  } as const;

  // Verifies: WEB-REPO-12, WEB-REPO-12.04, WEB-REPO-13.01
  it("posts only the name, the URL, and the provider", async () => {
    const { adapter, body, request } = setup(json(201, apiRepository));
    await expect(
      adapter.createRepository(createRequest, context),
    ).resolves.toMatchObject({ id: "r1", verificationState: "Pending" });
    expect(request()).toEqual({ method: "POST", url: base });
    expect(body()).toEqual({
      name: "acme/app",
      provider: "github",
      url: "https://github.com/acme/app",
    });
  });

  // Verifies: WEB-REPO-09, WEB-REPO-13, WEB-REPO-13.02, WEB-REPO-13.03, WEB-REPO-13.04, WEB-REPO-13.05
  it.each([
    [
      400,
      "repository_not_public: https://github.com/acme/secret",
      { code: "repository_not_public", kind: "invalid" },
    ],
    [
      400,
      "repository_url_not_canonical: https://github.com/acme/old: register the canonical url https://github.com/acme/new",
      {
        canonicalUrl: "https://github.com/acme/new",
        code: "repository_url_not_canonical",
        kind: "invalid",
      },
    ],
    [
      400,
      "repository_host_not_supported: gitlab.com",
      { code: "repository_host_not_supported", kind: "invalid" },
    ],
    [
      400,
      "invalid url: the url has a query",
      { code: "invalid_url", kind: "invalid" },
    ],
    [
      409,
      "repository_url_conflict: https://github.com/acme/tools",
      {
        code: "repository_url_conflict",
        conflictUrl: "https://github.com/acme/tools",
        kind: "conflicted",
      },
    ],
    [
      429,
      "repository_pending_limit: you hold 10 pending registrations; delete one or verify it first",
      { code: "repository_pending_limit", kind: "rate-limited" },
    ],
    [
      503,
      "forge_unavailable: github did not answer",
      { code: "forge_unavailable", kind: "unavailable" },
    ],
    [403, "forbidden", { code: "HYPERSHELL-403", kind: "denied" }],
  ] as const)(
    "maps a %i register failure: %s",
    async (status, reason, expected) => {
      const { adapter } = setup(
        json(status, { code: `HYPERSHELL-${String(status)}`, reason }),
      );
      await expect(
        failure(adapter.createRepository(createRequest, context)),
      ).resolves.toMatchObject({ ...expected, reason, statusCode: status });
    },
  );

  // Verifies: WEB-REPO-09
  it("carries no URL when the reason does not name one", async () => {
    const { adapter } = setup(
      json(400, {
        code: "HYPERSHELL-400",
        reason: "repository_url_not_canonical: moved",
      }),
      json(409, {
        code: "HYPERSHELL-409",
        reason: "repository_url_conflict: a registration exists",
      }),
    );
    const moved = await failure(
      adapter.createRepository(createRequest, context),
    );
    expect(moved).toMatchObject({ code: "repository_url_not_canonical" });
    expect((moved as RepositoryRegistrationOperationError).canonicalUrl).toBe(
      undefined,
    );
    const conflict = await failure(
      adapter.createRepository(createRequest, context),
    );
    expect(conflict).toMatchObject({ code: "repository_url_conflict" });
    expect((conflict as RepositoryRegistrationOperationError).conflictUrl).toBe(
      undefined,
    );
  });

  // Verifies: WEB-REPO-09
  it("reads the conflicting and the canonical URL only in their forms", () => {
    expect(
      conflictUrlOfReason("repository_url_conflict: https://github.com/a/b"),
    ).toBe("https://github.com/a/b");
    expect(
      conflictUrlOfReason("repository_url_conflict: http://github.com/a/b"),
    ).toBeUndefined();
    expect(
      conflictUrlOfReason("repository_not_public: https://github.com/a/b"),
    ).toBeUndefined();
    const canonical = (url: string) =>
      canonicalUrlOfReason(`x: register the canonical url ${url}`);
    expect(canonical("https://github.com/a/b")).toBe("https://github.com/a/b");
    expect(canonical("https://github.com/a/b/c")).toBeUndefined();
    expect(canonical("https://gitlab.com/a/b")).toBeUndefined();
    expect(canonical("https://github.com/a/b?x")).toBeUndefined();
  });

  // Verifies: WEB-REPO-09, WEB-REPO-13.03
  it("finds the verified registration with one bounded list request", async () => {
    const { adapter, request } = setup(
      json(200, { items: [{ ...apiRepository, id: "r-7", name: "tools" }] }),
      json(200, { items: [] }),
    );
    await expect(
      adapter.findVerifiedRepository("https://github.com/acme/tools", context),
    ).resolves.toEqual({ id: "r-7", name: "tools" });
    const url = new URL(request(0).url, "https://console.example");
    expect(url.pathname).toBe(base);
    expect(url.searchParams.get("size")).toBe("1");
    expect(url.searchParams.get("search")).toBe(
      "url ilike 'https://github.com/acme/tools' and verification_state = 'Verified'",
    );
    await expect(
      adapter.findVerifiedRepository("https://github.com/acme/tools", context),
    ).resolves.toBeNull();
  });

  // Verifies: WEB-REPO-09, WEB-REPO-13.03
  it("keeps the longest conflict lookup URL under 2 KiB", async () => {
    const { adapter, request } = setup(json(200, { items: [] }));
    // Each character of a three-byte UTF-8 URL is nine URL characters, more
    // than an escaped `'`, `%`, or `_`.
    await adapter.findVerifiedRepository(
      "\u20ac".repeat(repositoryRegistrationLookupUrlMaxLength),
      context,
    );
    const url = request(0).url;
    expect(url).toContain(`${base}?`);
    expect(url).toContain("%E2%82%AC");
    expect(url.length).toBeLessThan(2048);
  });

  // Verifies: WEB-REPO-13
  it("maps a register with no response to unavailable", async () => {
    const { adapter } = setup(new TypeError("Failed to fetch"));
    await expect(
      failure(adapter.createRepository(createRequest, context)),
    ).resolves.toMatchObject({ kind: "unavailable", noResponse: true });
  });
});
