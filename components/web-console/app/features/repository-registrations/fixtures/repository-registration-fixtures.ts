import type {
  RepositoryImportedResources,
  RepositoryRegistration,
} from "../../../application/repository-registrations/repository-registration-types";

/*
 * Story and test fixtures for the repository registrations area. Values are
 * synthetic: the challenge is not a real credential.
 */
export const pendingRepositoryRegistration: RepositoryRegistration = {
  challenge: "hsrc_example_challenge",
  challengeId: "hsreg-r1",
  createdAt: "2026-12-01T09:30:00Z",
  enforceWouldBlock: ["repository_not_verified"],
  forgeDefaultBranch: "main",
  forgeFullName: "acme/app",
  forgeOwnerId: "42",
  forgeRepositoryId: "123456789",
  id: "r1",
  importAllowed: false,
  importPath: "",
  importSource: "none",
  importStatus: "",
  instanceUrl: "https://api.hyp0.infra.hypershell.app",
  lastCheckedAt: "2026-12-01T09:31:12Z",
  lastCheckMessage: "",
  lastCheckReason: "Observed",
  name: "app",
  owners: [],
  pendingExpiresAt: "2026-12-15T09:30:00Z",
  provider: "github",
  registrant: "srivera",
  url: "https://github.com/acme/app",
  verificationMode: "enforce",
  verificationReason: "AwaitingProof",
  verificationState: "Pending",
  verifiedCommitSha: "",
};

export const verifiedRepositoryRegistration: RepositoryRegistration = {
  ...pendingRepositoryRegistration,
  enforceWouldBlock: [],
  forgeFullName: "acme/payments",
  id: "r2",
  importAllowed: true,
  importSource: "verified_commit",
  lastCheckedAt: "2026-12-02T10:00:00Z",
  name: "payments",
  owners: ["srivera", "alovelace"],
  url: "https://github.com/acme/payments",
  verificationReason: "Verified",
  verificationState: "Verified",
  verifiedAt: "2026-12-02T10:00:00Z",
  verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
};

/** `count` registrations with distinct IDs, names, and states. */
export function repositoryRegistrationFixtures(
  count: number,
): RepositoryRegistration[] {
  const states = ["Pending", "Verified", "Unverified", "Superseded", "Expired"];
  return Array.from({ length: count }, (_, index) => {
    const number = String(index + 1).padStart(3, "0");
    const state = states[index % states.length] ?? "Pending";
    return {
      ...pendingRepositoryRegistration,
      createdAt: new Date(
        Date.UTC(2026, 10, 1) + index * 3_600_000,
      ).toISOString(),
      forgeFullName: `acme/service-${number}`,
      id: `r-${number}`,
      name: `service-${number}`,
      url: `https://github.com/acme/service-${number}`,
      verificationReason: state === "Verified" ? "Verified" : "AwaitingProof",
      verificationState: state,
    };
  });
}

/** The impact of a registration that imported nothing (WEB-REPO-15). */
export const noImportedResources: RepositoryImportedResources = {
  counts: {},
  gateways: [],
  platformServiceAccounts: [],
  registeredCiTrusts: 0,
  sources: [],
  total: 0,
};

/**
 * The impact of a registration that imported resources (WEB-REPO-15): more
 * gateways than the API names, so the modal shows how many are not named.
 */
export const someImportedResources: RepositoryImportedResources = {
  counts: {
    AgentRuntime: 2,
    Gateway: 12,
    PlatformServiceAccount: 1,
    ProviderSpec: 3,
  },
  gateways: Array.from(
    { length: 10 },
    (_, index) => `payments-gw-${String(index + 1)}`,
  ),
  platformServiceAccounts: ["payments-ci"],
  registeredCiTrusts: 0,
  sources: [
    ...Array.from({ length: 10 }, (_, index) => ({
      kind: "Gateway" as const,
      name: `payments-gw-${String(index + 1)}`,
      sourceCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      sourcePath: `.hypershell/gateways/payments-gw-${String(index + 1)}.yaml`,
    })),
    {
      kind: "PlatformServiceAccount" as const,
      name: "payments-ci",
      sourceCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      sourcePath: ".hypershell/platform/payments-ci-psa.yaml",
    },
  ],
  total: 18,
};

/**
 * Imported resources that no file of the repository declares (for example a
 * remote base or a generator), so each name links to the import root
 * (WEB-REPO-15.07, WEB-UIEX-10.02).
 */
export const importedResourcesWithoutSourceFile: RepositoryImportedResources = {
  ...someImportedResources,
  sources: someImportedResources.sources.map((source) => ({
    ...source,
    sourcePath: "",
  })),
};

/**
 * The reason of a refused delete of `payments`. The API gives the same text
 * as the read-time `delete_refusal` and as the `409` reason (PLAT-DATA-46.08).
 */
export const repositoryInUseReason =
  "payments is referenced by agent runtimes reviewer (ar-1) of gateway team-gw.";

/** A registration whose delete the API refuses before confirm. */
export const refusedImportedResources: RepositoryImportedResources = {
  ...someImportedResources,
  deleteRefusal: repositoryInUseReason,
};

/** The `Verified` registration `payments` with its delete impact. */
export function deletableRepositoryRegistration(
  importedResources: RepositoryImportedResources | undefined,
  overrides: Partial<RepositoryRegistration> = {},
): RepositoryRegistration {
  return {
    ...verifiedRepositoryRegistration,
    ...(importedResources === undefined ? {} : { importedResources }),
    ...overrides,
  };
}
