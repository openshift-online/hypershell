import type {
  CiTrustOptions,
  CiTrustRecord,
  EffectivePolicy,
  GatewayAccessDefaultWorkspace,
  GatewayAccessGrantRecord,
  GatewayAccessListRequest,
  GatewayAccessServiceAccountLookup,
  GatewayEffectivePolicies,
  GatewayOperations,
  GatewayRecord,
  GatewayUiNavigation,
  OpenShellGatewayServiceAccountRecord,
  PolicyMode,
  RepositoryLinkContext,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  GatewayOperationError,
  GatewayPage,
  GatewayUiProvider,
} from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { expect, spyOn, userEvent, within } from "storybook/test";
import { SandboxServices } from "../sandbox-services/sandbox-services";

const gateway: GatewayRecord = {
  activeSandboxCount: 3,
  canDelete: true,
  canEdit: true,
  clusterId: "cluster-ibm-public",
  clusterType: "IBM Public",
  consoleUrl: "https://payments-gateway.example.com/console",
  createdAt: "2026-10-29T09:41:25-05:00",
  createdBy: "kim-developer",
  externalDns: "https://payments-gateway.example.com",
  gatewayVersion: "1.8.0",
  id: "payments-gateway",
  name: "payments-gateway",
  namespace: "openshell-payments",
  oidcAudience: "openshell-cli",
  oidcClientId: "openshell-cli",
  oidcIssuer: "https://sso.example.com/realms/openshell",
  phase: "Running",
  provisioningConditions: [
    {
      conditionStatus: "Complete",
      message: "",
      type: "EnvironmentReady",
    },
    {
      conditionStatus: "Complete",
      message: "",
      type: "GatewayHealthy",
    },
  ],
  status: "Healthy",
};

function grant(
  record: Omit<GatewayAccessGrantRecord, "grantedAt" | "workspaces"> &
    Partial<Pick<GatewayAccessGrantRecord, "workspaces">>,
): GatewayAccessGrantRecord {
  return { grantedAt: "2026-11-04T10:20:00Z", workspaces: [], ...record };
}

// Two owners, an admin, a user, and two platform service accounts: one the
// caller can open and one it cannot (WEB-ACC-11).
const accessGrants: readonly GatewayAccessGrantRecord[] = [
  grant({
    name: "Kim Developer",
    role: "owner",
    roleBindingId: "rb-kim",
    userId: "u-kim",
    username: "kim-developer",
  }),
  grant({
    name: "Ada Lovelace",
    role: "owner",
    roleBindingId: "rb-ada",
    userId: "u-ada",
    username: "ada.lovelace",
  }),
  grant({
    name: "Jordan Automation",
    role: "admin",
    roleBindingId: "rb-jordan",
    userId: "u-jordan",
    username: "jordan-automation",
  }),
  grant({
    name: "Lin Chen",
    role: "user",
    roleBindingId: "rb-lin",
    userId: "u-lin",
    username: "lin.chen",
    workspaces: ["default", "billing"],
  }),
  grant({
    canViewServiceAccount: true,
    clientId: "hs-psa-35GtY7",
    name: "fleet-bot",
    role: "admin",
    roleBindingId: "rb-fleet-bot",
    serviceAccountId: "35GtY7",
    userId: "u-fleet-bot",
    username: "service-account-hs-psa-35GtY7",
  }),
  grant({
    canViewServiceAccount: false,
    clientId: "hs-psa-9Wq4Lm",
    name: "security-scanner",
    role: "user",
    roleBindingId: "rb-security-scanner",
    serviceAccountId: "9Wq4Lm",
    userId: "u-security-scanner",
    username: "service-account-hs-psa-9Wq4Lm",
    workspaces: ["default"],
  }),
];

// The default-workspace membership that HyperShell adds after a grant of the
// user role (WEB-ACC-05, GTW-ACC-19). The grant answers `pending`; the access
// list then reports the state that each story shows.
const defaultWorkspaceStates: Readonly<
  Record<GatewayAccessDefaultWorkspace["status"], GatewayAccessDefaultWorkspace>
> = {
  failed: {
    message:
      "The OpenShell gateway did not answer the request to add this identity to the default workspace.",
    reason: "default_workspace_bootstrap_failed",
    status: "failed",
  },
  pending: { status: "pending" },
  ready: { status: "ready" },
};

function danaGrant(
  defaultWorkspace: GatewayAccessDefaultWorkspace,
): GatewayAccessGrantRecord {
  return grant({
    defaultWorkspace,
    name: "Dana Scully",
    role: "user",
    roleBindingId: "rb-dana",
    userId: "u-dana",
    username: "dana",
  });
}

/**
 * Operations where granting Dana the user role answers `pending` and the
 * access list then reports `status` for Dana (WEB-ACC-05).
 */
function withDanaGrant(
  operations: GatewayOperations,
  status: GatewayAccessDefaultWorkspace["status"],
): GatewayOperations {
  // Dana joins the access list once the story grants the user role.
  let isGranted = false;
  const dana = danaGrant(defaultWorkspaceStates[status]);
  return {
    ...operations,
    grantGatewayAccess: () => {
      isGranted = true;
      return Promise.resolve(danaGrant(defaultWorkspaceStates.pending));
    },
    listGatewayAccess: async (gatewayId, request, signal) => {
      const page = await operations.listGatewayAccess(
        gatewayId,
        request,
        signal,
      );
      if (!isGranted || request.type === "service_account") {
        return page;
      }
      const items = request.search === "dana" ? [dana] : [dana, ...page.items];
      return { ...page, items, total: items.length };
    },
  };
}

const releaseBot: OpenShellGatewayServiceAccountRecord = {
  clientId: "hs-gsa-Kx7Pq2",
  createdAt: "2026-12-12T09:00:00Z",
  createdByUserId: "u-ada",
  expiresAt: "2027-03-12T09:00:00Z",
  gatewayId: "payments-gateway",
  id: "Kx7Pq2",
  name: "release-bot",
  role: "openshell-user",
  status: "ready",
  subject: "service-account-hs-gsa-kx7pq2",
  updatedAt: "2026-12-12T09:00:00Z",
  workspaces: [],
};

/**
 * Operations where creating the openshell-user account release-bot answers
 * `pending`, and reading it or listing the service accounts then reports
 * `status` (GTW-BOOT-04, WEB-GLIS-18, WEB-GLIS-19).
 */
function withReleaseBot(
  operations: GatewayOperations,
  status: GatewayAccessDefaultWorkspace["status"],
): GatewayOperations {
  const current = {
    ...releaseBot,
    defaultWorkspace: defaultWorkspaceStates[status],
  };
  return {
    ...operations,
    createOpenShellGatewayServiceAccount: () =>
      Promise.resolve({
        credential: {
          accessTokenLifetimeSeconds: 300,
          audience: "openshell-payments-gateway",
          clientId: releaseBot.clientId,
          clientSecret: "storybook-placeholder-secret",
          gatewayEndpoint: "https://payments-gateway.example.com:443",
          gatewayName: "payments-gateway",
          issuer: "https://sso.example.com/realms/openshell",
          tokenEndpoint:
            "https://sso.example.com/realms/openshell/protocol/openid-connect/token",
        },
        serviceAccount: {
          ...releaseBot,
          defaultWorkspace: defaultWorkspaceStates.pending,
        },
      }),
    getOpenShellGatewayServiceAccount: () =>
      Promise.resolve({
        connection: {
          accessTokenLifetimeSeconds: 300,
          audience: "openshell-payments-gateway",
          clientId: releaseBot.clientId,
          gatewayEndpoint: "https://payments-gateway.example.com:443",
          gatewayName: "payments-gateway",
          issuer: "https://sso.example.com/realms/openshell",
          tokenEndpoint:
            "https://sso.example.com/realms/openshell/protocol/openid-connect/token",
        },
        serviceAccount: current,
      }),
    listOpenShellGatewayServiceAccounts: async (gatewayId, request, signal) => {
      const page = await operations.listOpenShellGatewayServiceAccounts(
        gatewayId,
        request,
        signal,
      );
      return { ...page, items: [current], total: 1 };
    },
  };
}

type MembershipStatus = GatewayAccessDefaultWorkspace["status"];

// How long a listed membership stays `pending` before the list reports the
// story's state. The tab's 3-second refresh reads it pending first, which is
// the baseline, and then observes the change (WEB-ACC-05, WEB-GLIS-18).
const listedMembershipPendingMilliseconds = 4_000;

/** The listed state: `pending` until the pending time ends, then `status`. */
function listedMembership(
  status: GatewayAccessDefaultWorkspace["status"],
): () => GatewayAccessDefaultWorkspace {
  const settlesAt = Date.now() + listedMembershipPendingMilliseconds;
  return () =>
    Date.now() < settlesAt
      ? defaultWorkspaceStates.pending
      : defaultWorkspaceStates[status];
}

/**
 * Operations where the access list already shows Dana with the user role,
 * `pending` first and then `status` (WEB-ACC-05 inline spinner and toasts).
 */
function withDanaListed(
  operations: GatewayOperations,
  status: GatewayAccessDefaultWorkspace["status"],
): GatewayOperations {
  const membership = listedMembership(status);
  return {
    ...operations,
    listGatewayAccess: async (gatewayId, request, signal) => {
      const page = await operations.listGatewayAccess(
        gatewayId,
        request,
        signal,
      );
      if (request.type === "service_account") {
        return page;
      }
      const items = [danaGrant(membership()), ...page.items];
      return { ...page, items, total: items.length };
    },
  };
}

/**
 * Operations where the service account list already shows release-bot,
 * `pending` first and then `status` (WEB-GLIS-18 inline spinner and toasts).
 */
function withReleaseBotListed(
  operations: GatewayOperations,
  status: GatewayAccessDefaultWorkspace["status"],
): GatewayOperations {
  const membership = listedMembership(status);
  return {
    ...operations,
    listOpenShellGatewayServiceAccounts: async (gatewayId, request, signal) => {
      const page = await operations.listOpenShellGatewayServiceAccounts(
        gatewayId,
        request,
        signal,
      );
      return {
        ...page,
        items: [{ ...releaseBot, defaultWorkspace: membership() }],
        total: 1,
      };
    },
  };
}

const ownedServiceAccounts = [
  {
    clientId: "hs-psa-Rp1Lx8",
    id: "Rp1Lx8",
    name: "release-pipeline",
    status: "ready",
    subject: "4f1c2b7e-release-pipeline",
  },
  {
    clientId: "hs-psa-Ne4Qz2",
    id: "Ne4Qz2",
    name: "nightly-eval-runner",
    status: "ready",
  },
  {
    clientId: "hs-psa-35GtY7",
    id: "35GtY7",
    name: "fleet-bot",
    status: "ready",
  },
  {
    clientId: "hs-psa-Pc2Wm9",
    id: "Pc2Wm9",
    name: "payments-ci",
    status: "disabled",
  },
  {
    clientId: "hs-psa-Dp3Vk5",
    id: "Dp3Vk5",
    name: "docs-preview-bot",
    status: "provisioning",
  },
] as const;

// What the client ID lookup returns on this gateway (GTW-ACC-16).
const serviceAccountLookups: Readonly<
  Record<string, GatewayAccessServiceAccountLookup>
> = {
  "hs-psa-35GtY7": {
    hasAccess: true,
    id: "35GtY7",
    name: "fleet-bot",
    role: "admin",
    status: "ready",
  },
  "hs-psa-9Wq4Lm": {
    hasAccess: true,
    id: "9Wq4Lm",
    name: "security-scanner",
    role: "user",
    status: "ready",
  },
  "hs-psa-Ml7Tr5": {
    hasAccess: false,
    id: "Ml7Tr5",
    name: "ml-training-scheduler",
    status: "ready",
  },
  "hs-psa-Ne4Qz2": {
    hasAccess: false,
    id: "Ne4Qz2",
    name: "nightly-eval-runner",
    status: "ready",
  },
  "hs-psa-Rp1Lx8": {
    hasAccess: false,
    id: "Rp1Lx8",
    name: "release-pipeline",
    status: "ready",
  },
};

const gatewayOperations = {
  findGrantablePlatformServiceAccounts: (search: string) => {
    const items = ownedServiceAccounts.filter((account) =>
      account.name.includes(search.toLowerCase()),
    );
    return Promise.resolve({ items, total: items.length });
  },
  getPlatformServiceAccountSubject: () =>
    Promise.resolve("5a1c9e20-7b3d-4f6a-9c21-0d4e8b7f3a10"),
  grantGatewayAccess: () => Promise.resolve(accessGrants[0]),
  lookupGatewayAccessServiceAccount: (_gatewayId: string, clientId: string) => {
    const lookup = serviceAccountLookups[clientId];
    return lookup
      ? Promise.resolve(lookup)
      : Promise.reject(new GatewayOperationError("not-found"));
  },
  revokeGatewayAccess: () => Promise.resolve(),
  searchGatewayDirectory: () =>
    Promise.resolve([
      { name: "Dana Scully", subject: "sub-dana", username: "dana" },
    ]),
  getGatewayPlacement: () =>
    Promise.resolve({
      id: "cluster-ibm-public",
      name: "Cluster East",
      status: "Ready",
    }),
  listGatewayAccess: (
    _gatewayId: string,
    request: GatewayAccessListRequest,
  ) => {
    const items = accessGrants.filter(
      (item) =>
        request.type === undefined ||
        (request.type === "service_account") ===
          (item.serviceAccountId !== undefined),
    );
    return Promise.resolve({
      capabilities: {
        callerRole: "owner",
        canManageAccess: true,
        canManageOwners: true,
      },
      items,
      page: 1,
      size: 20,
      total: items.length,
      workspaceVisibility: { status: "available" },
      workspaces: ["billing", "default"],
    });
  },
  listOpenShellGatewayServiceAccounts: () =>
    Promise.resolve({
      capabilities: {
        allowedRoles: ["openshell-admin", "openshell-user"],
        canCreate: true,
        canManageAll: true,
        expirationPolicy: {
          defaultSeconds: 7776000,
          maximumSeconds: 31536000,
          minimumSeconds: 3600,
        },
      },
      items: [],
      page: 1,
      size: 20,
      total: 0,
      workspaceVisibility: { status: "available" },
    }),
} as unknown as GatewayOperations;

const gpuCedar = `forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.gpuCount > 1 }
unless { principal.roles.contains("gpu-users") };`;

const baselineCedar = `forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.cpuRequestMillis < 250 || context.cpuRequestMillis > 4000 };

forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.cpuLimitMillis > 8000 };

forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.memoryRequestBytes < 536870912 || context.memoryRequestBytes > 17179869184 };

forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.memoryLimitBytes > 34359738368 };`;

function bound(
  field: string,
  label: string,
  op: string,
  value: number,
  display: string,
) {
  const word = op === "<" ? "at least" : "at most";
  return {
    display,
    field,
    label,
    op,
    text: `${label}: ${word} ${display}`,
    value,
  };
}

function recognizedRule(bounds: ReturnType<typeof bound>[]) {
  return {
    bounds,
    cedar: "",
    recognized: true,
    summary: bounds.map(({ text }) => text),
  };
}

function effectivePolicies(globalMode: PolicyMode): GatewayEffectivePolicies {
  const platformEnforced = globalMode === "enforce";
  const baseline: EffectivePolicy = {
    builtIn: false,
    cedar: baselineCedar,
    condition: "applied",
    documentationUrl: "https://docs.example.com/hypershell/sandbox-resources",
    effectiveMode: globalMode,
    effectiveModeReason: platformEnforced ? "platform-enforced" : "audit",
    enforcementMode: "audit",
    id: "policy-sandbox-resource-baseline",
    name: "sandbox-resource-baseline",
    rendered: [
      recognizedRule([
        bound("cpuRequestMillis", "CPU request", "<", 250, "250m"),
        bound("cpuRequestMillis", "CPU request", ">", 4000, "4"),
      ]),
      recognizedRule([bound("cpuLimitMillis", "CPU limit", ">", 8000, "8")]),
      recognizedRule([
        bound("memoryRequestBytes", "Memory request", "<", 536870912, "512Mi"),
        bound("memoryRequestBytes", "Memory request", ">", 17179869184, "16Gi"),
      ]),
      recognizedRule([
        bound("memoryLimitBytes", "Memory limit", ">", 34359738368, "32Gi"),
      ]),
    ],
    revision: "r7",
    updatedAt: "2026-11-18T15:00:00Z",
    userMessage:
      "Sandboxes on shared clusters must set CPU and memory within platform limits. Ask #hypershell-help for an exception.",
  };
  const gpu: EffectivePolicy = {
    builtIn: false,
    cedar: gpuCedar,
    condition: "applied",
    effectiveMode: "enforce",
    effectiveModeReason: platformEnforced
      ? "platform-enforced"
      : "policy-enforced",
    enforcementMode: "enforce",
    id: "policy-gpu-sandbox-cap",
    name: "gpu-sandbox-cap",
    rendered: [{ bounds: [], cedar: gpuCedar, recognized: false, summary: [] }],
    revision: "r3",
    updatedAt: "2026-11-02T15:00:00Z",
    userMessage:
      "Sandboxes can use 1 GPU unless you are in gpu-users. Use an ML training gateway for larger jobs.",
  };
  return {
    defaults: {
      cpuLimit: "2",
      cpuRequest: "500m",
      memoryLimit: "4Gi",
      memoryRequest: "1Gi",
    },
    findings: [
      {
        gatewayId: gateway.id,
        id: "finding-1",
        occurredAt: "2026-11-20T15:12:00Z",
        operation: "CreateSandbox",
        outcome: "would-reject",
        policyNames: ["sandbox-resource-baseline"],
        principalSubject: "lin.chen",
        requestSummary: { cpuRequestMillis: 100 },
      },
      {
        gatewayId: gateway.id,
        id: "finding-2",
        occurredAt: "2026-11-20T14:47:00Z",
        operation: "CreateSandbox",
        outcome: "would-add-defaults",
        policyNames: ["sandbox-resource-baseline"],
        principalSubject: "ada.lovelace",
        requestSummary: { cpuLimitMillis: 2000, memoryLimitBytes: 4294967296 },
      },
      {
        gatewayId: gateway.id,
        id: "finding-3",
        occurredAt: "2026-11-19T22:03:00Z",
        operation: "CreateSandbox",
        outcome: "would-reject",
        policyNames: ["sandbox-resource-baseline"],
        principalSubject: "sam.okafor",
        requestSummary: { memoryRequestBytes: 268435456 },
      },
    ],
    findingsLast24h: { wouldAddDefaults: 1, wouldReject: 2 },
    gatewayId: gateway.id,
    globalMode,
    policies: [baseline, gpu],
    schemaVersion: "v1",
  };
}

const ciTrustRecords: readonly CiTrustRecord[] = [
  {
    ciProviderId: "prov-github",
    createdAt: "2026-12-01T10:00:00Z",
    gatewayId: "payments-gateway",
    id: "cit-payments-deploy",
    name: "payments-deploy",
    role: "openshell-user",
    status: {
      exchangeEndpoint: "https://ci-broker.example.com/v1/exchange",
      workflowHint:
        "- uses: openshift-online/hypershell-ci-login@v1\n  with:\n    gateway: payments-gateway",
      workspace: "ci-payments-deploy",
    },
    subject: [
      { key: "repository", value: "acme/payments" },
      { key: "environment", value: "production" },
      { key: "events", value: ["push", "workflow_dispatch"] },
    ],
    updatedAt: "2026-12-01T10:00:00Z",
  },
  {
    ciProviderId: "prov-github",
    createdAt: "2026-12-02T09:00:00Z",
    gatewayId: "payments-gateway",
    id: "cit-fullsend-main",
    name: "fullsend-main",
    registeredRepositoryId: "repo-fullsend",
    repositoryId: "repo-fullsend",
    repositoryRegistration: "repository_not_verified",
    role: "openshell-admin",
    sourceCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
    sourcePath: ".hypershell/platform/fullsend-main-ci-trust.yaml",
    status: {},
    subject: [
      { key: "repository", value: "acme/fullsend" },
      { key: "ref", value: "refs/heads/main" },
    ],
    updatedAt: "2026-12-02T09:00:00Z",
  },
  {
    ciProviderId: "prov-gitlab",
    createdAt: "2026-12-03T08:00:00Z",
    gatewayId: "payments-gateway",
    id: "cit-ledger-release",
    name: "ledger-release",
    role: "openshell-user",
    status: {
      exchangeEndpoint: "https://ci-broker.example.com/v1/exchange",
      workspace: "ci-ledger-release",
    },
    subject: [
      { key: "project_path", value: "finance/ledger" },
      { key: "ref_protected", value: true },
    ],
    updatedAt: "2026-12-03T08:00:00Z",
  },
];

type CiTrustStoryState = "broker-unavailable" | "empty" | "manage" | "view";

/**
 * What the read of the `Repository` of a repository-managed trust answers
 * (WEB-CIT-06, WEB-UIEX-10): its link context, or `403`.
 */
type RepositoryLinkStoryState = "denied" | "linked";

const fullsendLinkContext: RepositoryLinkContext = {
  forgeDefaultBranch: "main",
  forgeFullName: "acme/fullsend",
  importPath: "",
  importSource: "verified_commit",
  provider: "github",
  url: "https://github.com/acme/fullsend",
  verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
};

function withRepositoryLinks(
  operations: GatewayOperations,
  state: RepositoryLinkStoryState | undefined,
): GatewayOperations {
  if (state === undefined) {
    return operations;
  }
  return {
    ...operations,
    getRepositoryLinkContext: () =>
      state === "linked"
        ? Promise.resolve(fullsendLinkContext)
        : Promise.reject(new GatewayOperationError("denied")),
  };
}

function ciTrustOptions(state: CiTrustStoryState): CiTrustOptions {
  return {
    allowedRoles: state === "view" ? [] : ["openshell-user", "openshell-admin"],
    brokerAvailable: state !== "broker-unavailable",
    canManage: state !== "view",
    gatewayId: "payments-gateway",
    providers: [
      {
        forge: "github",
        id: "prov-github",
        name: "github-actions",
        ready: true,
      },
      { forge: "gitlab", id: "prov-gitlab", name: "gitlab-ci", ready: false },
    ],
    providersTotal: 2,
  };
}

function withCiTrusts(
  operations: GatewayOperations,
  state: CiTrustStoryState,
): GatewayOperations {
  // The story keeps its own list so that create and delete show their result.
  let records = state === "empty" ? [] : [...ciTrustRecords];
  return {
    ...operations,
    createCiTrust: (input) => {
      const created: CiTrustRecord = {
        ciProviderId: input.ciProviderId,
        createdAt: "2026-12-14T10:00:00Z",
        gatewayId: input.gatewayId,
        id: `cit-${String(records.length + 1)}`,
        name: input.name ?? "acme-app-openshell-user",
        role: input.role,
        status: {},
        subject: Object.entries(input.subject).map(([key, value]) => ({
          key,
          value: value as boolean | string | readonly string[],
        })),
        updatedAt: "2026-12-14T10:00:00Z",
      };
      records = [...records, created];
      return Promise.resolve(created);
    },
    deleteCiTrust: (ciTrustId) => {
      records = records.filter(({ id }) => id !== ciTrustId);
      return Promise.resolve();
    },
    getCiTrustOptions: () => Promise.resolve(ciTrustOptions(state)),
    listCiTrusts: (_gatewayId, request) =>
      Promise.resolve({
        items: records.slice(
          (request.page - 1) * request.size,
          request.page * request.size,
        ),
        page: request.page,
        size: request.size,
        total: records.length,
      }),
  };
}

type GatewayDetailStoryTab =
  | "details"
  | "connection"
  | "services"
  | "user-access"
  | "service-accounts"
  | "policies"
  | "ci-trusts";

/**
 * The read of the active tab never settles (`loading`) or fails (`error`), so
 * the tab shows its heading block above the spinner or the load error alert
 * with Retry (WEB-GLIS-07, WEB-GLIS-25.06).
 */
type TabLoadState = "error" | "loading";

function tabRead(state: TabLoadState): Promise<never> {
  return state === "loading"
    ? new Promise<never>(() => undefined)
    : Promise.reject(new GatewayOperationError("unknown"));
}

function withTabLoadState(
  operations: GatewayOperations,
  activeTab: GatewayDetailStoryTab,
  state: TabLoadState | undefined,
): GatewayOperations {
  if (state === undefined) {
    return operations;
  }
  const read = () => tabRead(state);
  switch (activeTab) {
    case "user-access":
      return { ...operations, listGatewayAccess: read };
    case "service-accounts":
      return { ...operations, listOpenShellGatewayServiceAccounts: read };
    case "policies":
      return { ...operations, getGatewayEffectivePolicies: read };
    case "ci-trusts":
      return { ...operations, listCiTrusts: read };
    default:
      return operations;
  }
}

/**
 * The Services tab in the state that `GatewayServices` renders while the
 * service list is loading or after it fails: the heading block stays, with a
 * plain refresh button in place of the table toolbar refresh, and the
 * inventory card shows the spinner or the danger alert with Retry.
 */
function ServicesTabPreview({ state }: { state: TabLoadState }) {
  // The heading links to the service authentication article (WEB-GLIS-33),
  // so the section needs a router.
  return (
    <MemoryRouter>
      <SandboxServices
        change={() => Promise.resolve({ applied: true })}
        copy={() => Promise.resolve()}
        error={state === "error" ? "unavailable" : undefined}
        isRefreshing={state === "loading"}
        onStateChange={() => undefined}
        refresh={() => undefined}
        state={{
          page: 1,
          pageSize: 20,
          query: "",
          sortColumnId: "name",
          sortDirection: "asc",
        }}
      />
    </MemoryRouter>
  );
}

const navigation: GatewayUiNavigation = {
  collectionHref: "/gateways",
  createHref: "/gateways/new",
  detailHref: (gatewayId) => `/gateways/${gatewayId}`,
  navigate: () => undefined,
  platformServiceAccountDetailHref: (id) => `/platform-service-accounts/${id}`,
  platformServiceAccountsHref: "/platform-service-accounts",
};

const currentUser = { subject: "ada.lovelace", username: "ada.lovelace" };

const serviceAccountCreator = {
  createdBy: "fleet-bot",
  createdByServiceAccountId: "35GtY7",
} as const;

function GatewayDetailProductionPreview({
  activeTab,
  ciTrusts = "manage",
  createdByServiceAccount = false,
  defaultWorkspace,
  globalMode = "audit",
  initialPolicyName,
  listedDefaultWorkspace,
  listedServiceAccountDefaultWorkspace,
  repositoryLinks,
  serviceAccountDefaultWorkspace,
  tabLoadState,
}: {
  activeTab: GatewayDetailStoryTab;
  /** What the CI trust options of the gateway allow (WEB-CIT-06, WEB-CIT-07). */
  ciTrusts?: CiTrustStoryState;
  createdByServiceAccount?: boolean;
  /** The default-workspace state the access list reports after a grant. */
  defaultWorkspace?: GatewayAccessDefaultWorkspace["status"];
  globalMode?: PolicyMode;
  initialPolicyName?: string;
  /**
   * The state that the access list reports for the listed user Dana after it
   * reported `pending` first.
   */
  listedDefaultWorkspace?: MembershipStatus;
  /**
   * The state that the service account list reports for the listed account
   * release-bot after it reported `pending` first.
   */
  listedServiceAccountDefaultWorkspace?: MembershipStatus;
  /** What the read of the `Repository` of a managed trust answers. */
  repositoryLinks?: RepositoryLinkStoryState;
  /**
   * The default-workspace state of the created service account release-bot
   * after its creation answers `pending`.
   */
  serviceAccountDefaultWorkspace?: GatewayAccessDefaultWorkspace["status"];
  /** The active tab's read never settles or fails (WEB-GLIS-25.06). */
  tabLoadState?: TabLoadState;
}) {
  // A fresh client per story keeps one story's policy data out of another.
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { refetchOnWindowFocus: false, retry: false },
        },
      }),
  );
  const operations = useMemo(() => {
    const base = withRepositoryLinks(
      withCiTrusts(
        {
          ...gatewayOperations,
          getGatewayEffectivePolicies: () =>
            Promise.resolve(effectivePolicies(globalMode)),
        },
        ciTrusts,
      ),
      repositoryLinks,
    );
    const listed =
      listedDefaultWorkspace === undefined
        ? base
        : withDanaListed(base, listedDefaultWorkspace);
    const granted =
      defaultWorkspace === undefined
        ? listed
        : withDanaGrant(listed, defaultWorkspace);
    const accounts =
      listedServiceAccountDefaultWorkspace === undefined
        ? granted
        : withReleaseBotListed(granted, listedServiceAccountDefaultWorkspace);
    const created =
      serviceAccountDefaultWorkspace === undefined
        ? accounts
        : withReleaseBot(accounts, serviceAccountDefaultWorkspace);
    return withTabLoadState(created, activeTab, tabLoadState);
  }, [
    activeTab,
    ciTrusts,
    defaultWorkspace,
    globalMode,
    listedDefaultWorkspace,
    listedServiceAccountDefaultWorkspace,
    repositoryLinks,
    serviceAccountDefaultWorkspace,
    tabLoadState,
  ]);
  // Only the Services tab stories show the Services tab, in its load state.
  const servicesLoadState = activeTab === "services" ? tabLoadState : undefined;
  return (
    <IntlProvider locale="en">
      <QueryClientProvider client={queryClient}>
        <GatewayUiProvider
          currentUser={currentUser}
          gateways={operations}
          navigation={navigation}
        >
          <GatewayPage
            activeTab={activeTab}
            gateway={
              servicesLoadState
                ? { ...gateway, canManageServices: true }
                : createdByServiceAccount
                  ? { ...gateway, ...serviceAccountCreator }
                  : gateway
            }
            gatewayId={gateway.id}
            initialPolicyName={initialPolicyName}
            services={
              servicesLoadState ? (
                <ServicesTabPreview state={servicesLoadState} />
              ) : undefined
            }
          />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>
  );
}

const meta = {
  title: "Production/Gateways/Gateway detail",
  component: GatewayDetailProductionPreview,
  parameters: {
    layout: "fullscreen",
  },
  render: (args) => <GatewayDetailProductionPreview {...args} />,
} satisfies Meta<typeof GatewayDetailProductionPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Details: Story = {
  args: { activeTab: "details" },
};

export const Connection: Story = {
  args: { activeTab: "connection" },
};

export const UserAccess: Story = {
  args: { activeTab: "user-access" },
};

export const UserAccessSelfRoleChange: Story = {
  args: { activeTab: "user-access" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await canvas.findByRole("button", {
        name: "Change gateway role: Ada Lovelace",
      }),
    );
    await userEvent.click(await body.findByRole("option", { name: /Admin/u }));
    const dialog = await body.findByRole("dialog", {
      name: "Change your own gateway role?",
    });
    const confirm = within(dialog).getByRole("button", {
      name: "Change my gateway role",
    });
    await expect(confirm.className).toContain("pf-m-primary");
    await expect(confirm.className).not.toContain("pf-m-danger");
    await expect(
      dialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).toBeNull();
  },
};

/**
 * The browser refuses the clipboard write: the command block shows the inline
 * failure alert and announces it, and never shows Copied (WEB-GLIS-29.02).
 * This is the canonical copy failure example of the command-output pattern.
 */
export const ConnectionCopyFailure: Story = {
  args: { activeTab: "connection" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", {
        name: /Install the OpenShell CLI/u,
      }),
    );
    // Spy after the first interaction, which can install the test clipboard.
    const writeText = spyOn(navigator.clipboard, "writeText").mockRejectedValue(
      new DOMException("Clipboard write refused", "NotAllowedError"),
    );
    await userEvent.click(
      await canvas.findByRole("button", {
        name: "Copy command for step 1, Install the OpenShell CLI",
      }),
    );
    await expect(
      await canvas.findByRole("heading", {
        name: /Couldn't copy to the clipboard/u,
      }),
    ).toBeVisible();
    await expect(canvas.queryByText("Copied")).toBeNull();
    await expect(writeText).toHaveBeenCalled();
  },
};

export const ServiceAccounts: Story = {
  args: { activeTab: "service-accounts" },
};

export const PoliciesAuditOnly: Story = {
  args: { activeTab: "policies", globalMode: "audit" },
};

export const PoliciesEnforced: Story = {
  args: { activeTab: "policies", globalMode: "enforce" },
};

export const PolicyDetailsDrawer: Story = {
  args: {
    activeTab: "policies",
    globalMode: "audit",
    initialPolicyName: "gpu-sandbox-cap",
  },
};

export const CiTrusts: Story = {
  args: { activeTab: "ci-trusts" },
  name: "CI trusts",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText("Requires environment production"),
    ).toBeInTheDocument();
    await expect(
      canvas.getByText("Events: push, workflow_dispatch"),
    ).toBeInTheDocument();
  },
};

/**
 * An expanded repository-managed trust names its declaring file and links to
 * it at the imported commit and on the default branch (WEB-CIT-06,
 * WEB-UIEX-10).
 */
export const CiTrustRepositoryManagedSourceFile: Story = {
  args: { activeTab: "ci-trusts", repositoryLinks: "linked" },
  name: "Repository-managed source file",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Details of fullsend-main" }),
    );
    await expect(
      await canvas.findByRole("link", {
        name: "View file .hypershell/platform/fullsend-main-ci-trust.yaml in the repository (opens in a new tab)",
      }),
    ).toHaveAttribute(
      "href",
      `${fullsendLinkContext.url}/blob/${fullsendLinkContext.verifiedCommitSha}/.hypershell/platform/fullsend-main-ci-trust.yaml`,
    );
    await expect(
      canvas.getByRole("link", {
        name: "Edit file .hypershell/platform/fullsend-main-ci-trust.yaml in the repository (opens in a new tab)",
      }),
    ).toHaveAttribute(
      "href",
      `${fullsendLinkContext.url}/edit/main/.hypershell/platform/fullsend-main-ci-trust.yaml`,
    );
  },
};

/**
 * The viewer cannot read the `Repository` (`403`): the expanded trust keeps
 * its repository-managed message and shows no source file (WEB-CIT-06).
 */
export const CiTrustRepositoryManagedWithoutRepositoryAccess: Story = {
  args: { activeTab: "ci-trusts", repositoryLinks: "denied" },
  name: "Repository-managed without repository access",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Details of fullsend-main" }),
    );
    await expect(
      await canvas.findByText(
        /The \.hypershell declaration of its repository manages this trust/u,
      ),
    ).toBeInTheDocument();
    await expect(canvas.queryByText(/Declared in/u)).toBeNull();
    await expect(canvas.queryByRole("link", { name: /View file/u })).toBeNull();
  },
};

export const CiTrustsViewer: Story = {
  args: { activeTab: "ci-trusts", ciTrusts: "view" },
  name: "CI trusts viewer",
};

export const CiTrustsBrokerUnavailable: Story = {
  args: { activeTab: "ci-trusts", ciTrusts: "broker-unavailable" },
  name: "CI trusts broker unavailable",
};

export const CiTrustsEmpty: Story = {
  args: { activeTab: "ci-trusts", ciTrusts: "empty" },
  name: "CI trusts empty",
};

export const CiTrustCreate: Story = {
  args: { activeTab: "ci-trusts" },
  name: "Create CI trust",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Create CI trust" }),
    );
    const dialog = within(
      await within(canvasElement.ownerDocument.body).findByRole("dialog"),
    );
    await userEvent.selectOptions(
      dialog.getByLabelText(/^CI provider/u),
      "prov-github",
    );
    await userEvent.click(dialog.getByRole("radio", { name: "Choose events" }));
    await userEvent.type(
      dialog.getByRole("textbox", { name: "Event name" }),
      "push,release,",
    );
    await expect(
      dialog.getByRole("button", { name: "Remove event release" }),
    ).toBeInTheDocument();
  },
};

export const DetailsCreatedByServiceAccount: Story = {
  args: { activeTab: "details", createdByServiceAccount: true },
};

type PlayContext = Parameters<NonNullable<Story["play"]>>[0];

async function openGrantAccess({ canvasElement }: PlayContext) {
  const canvas = within(canvasElement);
  const body = within(canvasElement.ownerDocument.body);
  await userEvent.click(
    await canvas.findByRole("button", { name: "Grant access" }),
  );
  const dialog = within(
    await body.findByRole("dialog", { name: "Grant access" }),
  );
  return { body, dialog };
}

async function openServiceAccountChoice(context: PlayContext) {
  const { body, dialog } = await openGrantAccess(context);
  await userEvent.click(
    dialog.getByRole("button", { name: "Platform service account" }),
  );
  const finder = dialog.getByRole("combobox", {
    name: "Find a platform service account",
  });
  return { body, dialog, finder };
}

async function pasteClientId(context: PlayContext, clientId: string) {
  const { dialog, finder } = await openServiceAccountChoice(context);
  await userEvent.click(finder);
  await userEvent.paste(clientId);
  return dialog;
}

export const UserAccessServiceAccountFilter: Story = {
  args: { activeTab: "user-access" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Filter by type" }),
    );
    await userEvent.click(
      await body.findByRole("option", { name: "Platform service accounts" }),
    );
    await expect(
      await canvas.findByRole("link", { name: "fleet-bot" }),
    ).toBeVisible();
  },
};

export const AddUsers: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const { dialog } = await openGrantAccess(context);
    await expect(
      dialog.getByRole("combobox", { name: "Search the identity directory" }),
    ).toBeVisible();
  },
};

/** Grants Dana the user role and returns the result dialog (WEB-ACC-05). */
async function grantDanaUserRole(context: PlayContext) {
  const { body, dialog } = await openGrantAccess(context);
  await userEvent.click(
    dialog.getByRole("combobox", { name: "Search the identity directory" }),
  );
  await userEvent.click(await body.findByText(/Dana Scully/u));
  await userEvent.click(dialog.getByRole("radio", { name: /User/u }));
  await userEvent.click(dialog.getByRole("button", { name: "Grant access" }));
  return within(await body.findByRole("dialog", { name: "Access granted" }));
}

export const GrantAccessDefaultWorkspacePending: Story = {
  args: { activeTab: "user-access", defaultWorkspace: "pending" },
  play: async (context) => {
    const result = await grantDanaUserRole(context);
    await expect(
      await result.findByText(
        "Access granted. Adding this user to the default workspace... The default workspace is shared with other gateway users.",
      ),
    ).toBeVisible();
  },
};

export const GrantAccessDefaultWorkspaceReady: Story = {
  args: { activeTab: "user-access", defaultWorkspace: "ready" },
  play: async (context) => {
    const result = await grantDanaUserRole(context);
    await expect(
      await result.findByText(
        "Access granted. This user can now use the default workspace. The default workspace is shared with other gateway users.",
      ),
    ).toBeVisible();
  },
};

export const GrantAccessDefaultWorkspaceFailed: Story = {
  args: { activeTab: "user-access", defaultWorkspace: "failed" },
  play: async (context) => {
    const result = await grantDanaUserRole(context);
    await expect(
      await result.findByText(/HyperShell retries automatically\./u),
    ).toBeVisible();
  },
};

/**
 * Creates the openshell-user account release-bot and returns the setup
 * dialog (WEB-GLIS-19).
 */
async function createReleaseBot({ canvasElement }: PlayContext) {
  const canvas = within(canvasElement);
  const body = within(canvasElement.ownerDocument.body);
  const [createButton] = await canvas.findAllByRole("button", {
    name: "Create gateway service account",
  });
  if (!createButton) {
    throw new Error("Create gateway service account button was not found");
  }
  await userEvent.click(createButton);
  const dialog = within(
    await body.findByRole("dialog", {
      name: "Create gateway service account",
    }),
  );
  await userEvent.type(
    dialog.getByRole("textbox", { name: "Service account name" }),
    "release-bot",
  );
  await userEvent.click(
    dialog.getByRole("button", { name: "Create gateway service account" }),
  );
  return within(
    await body.findByRole("dialog", { name: "Set up release-bot" }),
  );
}

export const ServiceAccountDefaultWorkspacePending: Story = {
  args: {
    activeTab: "service-accounts",
    serviceAccountDefaultWorkspace: "pending",
  },
  play: async (context) => {
    const setup = await createReleaseBot(context);
    await expect(
      await setup.findByText(
        "Service account created. Adding it to the default workspace... The default workspace is shared with other gateway users.",
      ),
    ).toBeVisible();
  },
};

export const ServiceAccountSecretLeave: Story = {
  args: {
    activeTab: "service-accounts",
    serviceAccountDefaultWorkspace: "ready",
  },
  name: "Service account secret leave confirmation",
  play: async (context) => {
    const setup = await createReleaseBot(context);
    await userEvent.click(setup.getByRole("button", { name: "Close" }));
    const body = within(context.canvasElement.ownerDocument.body);
    const dialog = await body.findByRole("dialog", {
      name: /Leave without saving the client secret\?$/u,
    });
    await expect(
      dialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).not.toBeNull();
    await expect(
      within(dialog).getByRole("button", { name: "Leave setup" }).className,
    ).toContain("pf-m-danger");
  },
};

export const ServiceAccountDefaultWorkspaceReady: Story = {
  args: {
    activeTab: "service-accounts",
    serviceAccountDefaultWorkspace: "ready",
  },
  play: async (context) => {
    const setup = await createReleaseBot(context);
    await expect(
      await setup.findByText(
        "Service account created. It can now use the default workspace. The default workspace is shared with other gateway users.",
      ),
    ).toBeVisible();
  },
};

export const ServiceAccountDefaultWorkspaceFailed: Story = {
  args: {
    activeTab: "service-accounts",
    serviceAccountDefaultWorkspace: "failed",
  },
  play: async (context) => {
    const setup = await createReleaseBot(context);
    await expect(
      await setup.findByText(/could not add it to the default workspace yet/u),
    ).toBeVisible();
  },
};

// The time a play waits for the 3-second refresh to observe a listed
// membership change (WEB-ACC-05, WEB-GLIS-18).
const membershipToastWait = { timeout: 10_000 };

/**
 * The toast with `title`, which PatternFly portals to the body, so the play
 * can check its variant class.
 */
async function membershipToast({ canvasElement }: PlayContext, title: string) {
  const body = within(canvasElement.ownerDocument.body);
  const toastTitle = await body.findByText(title, {}, membershipToastWait);
  const toast = toastTitle.closest(".pf-m-toast .pf-v6-c-alert");
  if (!toast) {
    throw new Error(`Toast ${title} was not found`);
  }
  return toast;
}

export const UserAccessDefaultWorkspacePendingRow: Story = {
  args: { activeTab: "user-access", listedDefaultWorkspace: "pending" },
  name: "User access default workspace pending row",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("progressbar", {
        name: "Adding Dana Scully to the default workspace",
      }),
    ).toBeVisible();
  },
};

export const UserAccessDefaultWorkspaceAddedToast: Story = {
  args: { activeTab: "user-access", listedDefaultWorkspace: "ready" },
  name: "User access default workspace added toast",
  play: async (context) => {
    const toast = await membershipToast(
      context,
      "Dana Scully added to the default workspace",
    );
    await expect(toast.className).toContain("pf-m-success");
  },
};

export const UserAccessDefaultWorkspaceFailedToast: Story = {
  args: { activeTab: "user-access", listedDefaultWorkspace: "failed" },
  name: "User access default workspace failed toast",
  play: async (context) => {
    const toast = await membershipToast(
      context,
      "HyperShell couldn't add Dana Scully to the default workspace",
    );
    await expect(toast.className).toContain("pf-m-danger");
    await expect(toast.textContent).toContain(
      "HyperShell retries automatically.",
    );
  },
};

export const ServiceAccountDefaultWorkspacePendingRow: Story = {
  args: {
    activeTab: "service-accounts",
    listedServiceAccountDefaultWorkspace: "pending",
  },
  name: "Service account default workspace pending row",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("progressbar", {
        name: "Adding release-bot to the default workspace",
      }),
    ).toBeVisible();
  },
};

export const ServiceAccountDefaultWorkspaceAddedToast: Story = {
  args: {
    activeTab: "service-accounts",
    listedServiceAccountDefaultWorkspace: "ready",
  },
  name: "Service account default workspace added toast",
  play: async (context) => {
    const toast = await membershipToast(
      context,
      "release-bot added to the default workspace",
    );
    await expect(toast.className).toContain("pf-m-success");
  },
};

export const ServiceAccountDefaultWorkspaceFailedToast: Story = {
  args: {
    activeTab: "service-accounts",
    listedServiceAccountDefaultWorkspace: "failed",
  },
  name: "Service account default workspace failed toast",
  play: async (context) => {
    const toast = await membershipToast(
      context,
      "HyperShell couldn't add release-bot to the default workspace",
    );
    await expect(toast.className).toContain("pf-m-danger");
  },
};

export const GrantAccessToServiceAccount: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const { body, finder } = await openServiceAccountChoice(context);
    await userEvent.click(finder);
    await expect(
      await body.findByRole("option", { name: /payments-ci/u }),
    ).toBeVisible();
  },
};

export const GrantAccessServiceAccountSelected: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const { body, dialog, finder } = await openServiceAccountChoice(context);
    await userEvent.click(finder);
    await userEvent.click(
      await body.findByRole("option", { name: /release-pipeline/u }),
    );
    await expect(
      await dialog.findByText("Client ID hs-psa-Rp1Lx8"),
    ).toBeVisible();
  },
};

export const GrantAccessPastedClientId: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const dialog = await pasteClientId(context, "hs-psa-Ml7Tr5");
    await expect(
      await dialog.findByText("Found ml-training-scheduler"),
    ).toBeVisible();
  },
};

export const GrantAccessPastedClientIdUnavailable: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const dialog = await pasteClientId(context, "hs-psa-9Wq4Lm");
    await expect(
      await dialog.findByText(/already has access to this gateway/u),
    ).toBeVisible();
  },
};

export const GrantAccessClientIdNotFound: Story = {
  args: { activeTab: "user-access" },
  play: async (context) => {
    const dialog = await pasteClientId(context, "hs-psa-8Kq2WzRt5YbN");
    await expect(
      await dialog.findByText(/No platform service account has the client ID/u),
    ).toBeVisible();
  },
};

export const RemoveServiceAccountAccess: Story = {
  args: { activeTab: "user-access" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Remove access: fleet-bot" }),
    );
    await expect(
      await body.findByRole("dialog", {
        name: /Remove access for fleet-bot\?/u,
      }),
    ).toBeVisible();
  },
};

// The gateway request never settles (`loading`) or fails with the given kind,
// so the page shows only its load state and a link back to the gateway list
// (WEB-GLIS-30).
function GatewayDetailLoadStatePreview({
  kind,
}: {
  kind: "denied" | "loading" | "not-found" | "unavailable";
}) {
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { refetchOnWindowFocus: false, retry: false },
        },
      }),
  );
  const operations = useMemo(
    () => ({
      ...gatewayOperations,
      getGateway: () =>
        kind === "loading"
          ? new Promise<never>(() => undefined)
          : Promise.reject(new GatewayOperationError(kind)),
    }),
    [kind],
  );
  return (
    <IntlProvider locale="en">
      <QueryClientProvider client={queryClient}>
        <GatewayUiProvider
          currentUser={currentUser}
          gateways={operations}
          navigation={navigation}
        >
          <GatewayPage gatewayId="payments-gateway" />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>
  );
}

// Loading: the first gateway request shows the spinner (WEB-GLIS-30).
export const Loading: Story = {
  // The custom render ignores args; meta requires activeTab on every story.
  args: { activeTab: "details" },
  render: () => <GatewayDetailLoadStatePreview kind="loading" />,
};

// Recoverable load failure: an inline danger alert with Retry (WEB-GLIS-30).
export const LoadError: Story = {
  name: "Load error",
  // The custom render ignores args; meta requires activeTab on every story.
  args: { activeTab: "details" },
  render: () => <GatewayDetailLoadStatePreview kind="unavailable" />,
};

// Denied: no Retry, because repeating the request cannot change the result.
export const Denied: Story = {
  // The custom render ignores args; meta requires activeTab on every story.
  args: { activeTab: "details" },
  render: () => <GatewayDetailLoadStatePreview kind="denied" />,
};

// Not found: no Retry, and Go to gateways leads back to the list.
export const NotFound: Story = {
  name: "Not found",
  // The custom render ignores args; meta requires activeTab on every story.
  args: { activeTab: "details" },
  render: () => <GatewayDetailLoadStatePreview kind="not-found" />,
};

// The Details and Connection tabs show the gateway record, so the page-level
// Loading and Load error stories cover them. Every other tab has its own
// Loading and Load error stories (WEB-GLIS-25.06).

/** The tab keeps its heading above the loading spinner (WEB-GLIS-07). */
function expectTabLoading(heading: string, loadingLabel: string) {
  return async ({ canvasElement }: PlayContext) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", { level: 2, name: heading }),
    ).toBeVisible();
    await expect(
      canvas.getByRole("progressbar", { name: loadingLabel }),
    ).toBeInTheDocument();
  };
}

/** The tab keeps its heading above the danger alert with Retry (WEB-GLIS-07). */
function expectTabLoadError(heading: string) {
  return async ({ canvasElement }: PlayContext) => {
    const canvas = within(canvasElement);
    // CI trusts retry a failed read once before they show the error.
    await expect(
      await canvas.findByRole("button", { name: "Retry" }, { timeout: 5000 }),
    ).toBeEnabled();
    await expect(
      canvas.getByRole("heading", { level: 2, name: heading }),
    ).toBeVisible();
  };
}

export const ServicesTabLoading: Story = {
  args: { activeTab: "services", tabLoadState: "loading" },
  name: "Services tab loading",
  play: expectTabLoading("Sandbox services", "Loading services"),
};

export const ServicesTabLoadError: Story = {
  args: { activeTab: "services", tabLoadState: "error" },
  name: "Services tab load error",
  play: expectTabLoadError("Sandbox services"),
};

export const UserAccessTabLoading: Story = {
  args: { activeTab: "user-access", tabLoadState: "loading" },
  name: "User access tab loading",
  play: expectTabLoading("Gateway access", "Loading access"),
};

export const UserAccessTabLoadError: Story = {
  args: { activeTab: "user-access", tabLoadState: "error" },
  name: "User access tab load error",
  play: expectTabLoadError("Gateway access"),
};

export const ServiceAccountsTabLoading: Story = {
  args: { activeTab: "service-accounts", tabLoadState: "loading" },
  name: "Gateway service accounts tab loading",
  play: expectTabLoading("Gateway service accounts", "Loading service account"),
};

export const ServiceAccountsTabLoadError: Story = {
  args: { activeTab: "service-accounts", tabLoadState: "error" },
  name: "Gateway service accounts tab load error",
  play: expectTabLoadError("Gateway service accounts"),
};

export const PoliciesTabLoading: Story = {
  args: { activeTab: "policies", tabLoadState: "loading" },
  name: "Policies tab loading",
  play: expectTabLoading("Policies", "Loading policies"),
};

export const PoliciesTabLoadError: Story = {
  args: { activeTab: "policies", tabLoadState: "error" },
  name: "Policies tab load error",
  play: expectTabLoadError("Policies"),
};

export const CiTrustsTabLoading: Story = {
  args: { activeTab: "ci-trusts", tabLoadState: "loading" },
  name: "CI trusts tab loading",
  play: expectTabLoading("CI trusts", "Loading CI trusts"),
};

export const CiTrustsTabLoadError: Story = {
  args: { activeTab: "ci-trusts", tabLoadState: "error" },
  name: "CI trusts tab load error",
  play: expectTabLoadError("CI trusts"),
};
