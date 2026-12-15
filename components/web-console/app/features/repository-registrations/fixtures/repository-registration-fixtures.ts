import type { RepositoryRegistration } from "../../../application/repository-registrations/repository-registration-types";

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
  importSource: "none",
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
