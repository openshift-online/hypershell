import {
  gatewayListSearchMaxLength,
  GatewayOperationError,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  SDKAPIError,
  type Gateway,
  type GatewayList,
  type ManagedCluster,
  type ManagedClusterList,
  type OpenShellGatewayServiceAccountCreateResponse,
  type OpenShellGatewayServiceAccountList,
  type OpenShellGatewayServiceAccountListItem,
} from "@openshift-online/hypershell-sdk";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { createGatewayControlPlaneAdapter } from "./gateway-operations";

const gatewayApi = {
  create: vi.fn(),
  delete: vi.fn(),
  get: vi.fn(),
  list: vi.fn(),
  placementAvailability: vi.fn(),
  update: vi.fn(),
};
const managedClusterApi = {
  get: vi.fn(),
  list: vi.fn(),
};
const serviceAccountApi = {
  create: vi.fn(),
  delete: vi.fn(),
  get: vi.fn(),
  list: vi.fn(),
  revoke: vi.fn(),
  updateRole: vi.fn(),
};
const gatewayAccessApi = {
  create: vi.fn(),
  delete: vi.fn(),
  list: vi.fn(),
  searchDirectory: vi.fn(),
  update: vi.fn(),
};
const gatewayApiFactory = vi.fn(() => ({
  gatewayAccesses: gatewayAccessApi,
  gateways: gatewayApi,
  managedClusters: managedClusterApi,
  openShellGatewayServiceAccounts: serviceAccountApi,
}));
const controlPlane = createGatewayControlPlaneAdapter(gatewayApiFactory);
const context = {
  correlationId: "11111111-1111-4111-8111-111111111111",
};
const listRequest = {
  page: 2,
  search: "team's gateway",
  size: 20,
  sortDirection: "desc",
  sortField: "status",
} as const;

function gateway(overrides: Partial<Gateway> = {}): Gateway {
  return {
    active_sandbox_count: 0,
    additional_ca_bundle: null,
    can_delete: false,
    can_manage_services: false,
    service_discovery_enabled: true,
    can_edit: false,
    cluster_id: "",
    console_address: "",
    created_at: null,
    created_by: "",
    created_by_service_account_id: "",
    credential_driver: "",
    dedicated_route: false,
    deployed_bundle: "",
    exposed_service_count: 0,
    external_dns: "gateway.example.com",
    gateway_service_routing: null,
    gateway_version: "",
    generation: 1,
    href: "/api/hypershell/v1/gateways/gateway-1",
    id: "gateway-1",
    image: "",
    kind: "Gateway",
    name: "Team gateway",
    namespace: "openshell",
    observed_generation: 1,
    observed_service_exposure_generation: 0,
    oidc: "",
    phase: "",
    provisioning_conditions: [],
    repository_id: "",
    route: "",
    route_address: "",
    server_dns_names: [],
    service_exposure_generation: 0,
    service_exposure_reason: "",
    service_exposure_state: "enabling",
    service_routing_cutover_phase: "requested",
    service_routing_cutover_reason: "",
    service_routing_cutover_requested_at: "",
    service_routing_cutover_requested_by: "",
    service_type: "",
    source_commit_sha: null,
    source_path: null,
    status: "Ready",
    supervisor_image: "",
    target_bundle: "",
    tls_mode: "",
    updated_at: null,
    workspace_mode: "managed",
    ...overrides,
  };
}

function gatewayList(
  items: Gateway[],
  total = items.length,
  page = 1,
): GatewayList {
  return {
    items,
    kind: "GatewayList",
    page,
    // eslint-disable-next-line no-restricted-syntax -- UIS-PERF-02: a fake API response page, not a request; the request size is the declared constant.
    size: items.length,
    total,
  };
}

function managedCluster(
  overrides: Partial<ManagedCluster> = {},
): ManagedCluster {
  return {
    api_server_url: "https://api.east.example.com",
    capabilities: [],
    created_at: null,
    health: {
      overall: "healthy",
      conditions: [],
    },
    href: "/api/hypershell/v1/managed_clusters/cluster-east",
    id: "cluster-east",
    kind: "ManagedCluster",
    kubeconfig_secret: "cluster-east-kubeconfig",
    last_seen_at: "",
    name: "Cluster East",
    oidc_subject: "",
    status: "Ready",
    updated_at: null,
    ...overrides,
  };
}

function managedClusterList(
  items: ManagedCluster[],
  total = items.length,
): ManagedClusterList {
  return {
    items,
    kind: "ManagedClusterList",
    page: 1,
    // eslint-disable-next-line no-restricted-syntax -- UIS-PERF-02: a fake API response page, not a request; the request size is the declared constant.
    size: items.length,
    total,
  };
}

function serviceAccount(
  overrides: Partial<OpenShellGatewayServiceAccountListItem> = {},
): OpenShellGatewayServiceAccountListItem {
  return {
    client_id: "service-client",
    created_at: "2026-08-21T12:00:00Z",
    created_by_user_id: "user-1",
    credential_type: "client_secret",
    description: "Deploy bot",
    expires_at: "2026-11-19T12:00:00Z",
    gateway_id: "gateway-1",
    id: "account-1",
    last_error: null,
    name: "deploy-bot",
    revoked_at: null,
    role: "openshell-user",
    status: "ready",
    subject: "service-subject",
    updated_at: "2026-08-21T12:00:00Z",
    workspaces: ["default"],
    ...overrides,
  };
}

function serviceAccountList(
  items: OpenShellGatewayServiceAccountListItem[],
): OpenShellGatewayServiceAccountList {
  return {
    capabilities: {
      allowed_roles: ["openshell-user"],
      can_create: true,
      can_manage_all: false,
      expiration_policy: {
        default_seconds: 7_776_000,
        maximum_seconds: 31_536_000,
        minimum_seconds: 3_600,
      },
    },
    items,
    page: 1,
    size: 20,
    total: items.length,
    workspace_visibility: { status: "available" },
  };
}

describe("gateway API operations adapter", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("maps one authoritative managed-cluster search page into placements", async () => {
    const abortController = new AbortController();
    managedClusterApi.list.mockResolvedValue(
      managedClusterList([managedCluster()]),
    );

    await expect(
      controlPlane.findGatewayPlacements(" team's east ", {
        ...context,
        signal: abortController.signal,
      }),
    ).resolves.toEqual({
      hasMore: false,
      items: [
        {
          id: "cluster-east",
          name: "Cluster East",
          status: "Ready",
        },
      ],
    });
    expect(managedClusterApi.list).toHaveBeenCalledOnce();
    expect(managedClusterApi.list).toHaveBeenCalledWith(
      {
        orderBy: "name asc",
        page: 1,
        search: "oidc_subject <> '' and name ilike '%team''s east%'",
        size: 20,
      },
      { signal: abortController.signal },
    );
  });

  it("maps one gateway-scoped service-account page and preserves literal search", async () => {
    serviceAccountApi.list.mockResolvedValue(
      serviceAccountList([serviceAccount()]),
    );

    await expect(
      controlPlane.listOpenShellGatewayServiceAccounts(
        "gateway-1",
        {
          order: "desc",
          page: 1,
          search: "bot%_'\\",
          size: 20,
          sort: "created_at",
          status: "ready",
        },
        context,
      ),
    ).resolves.toMatchObject({
      capabilities: {
        allowedRoles: ["openshell-user"],
        canCreate: true,
        canManageAll: false,
      },
      items: [
        {
          clientId: "service-client",
          id: "account-1",
          subject: "service-subject",
        },
      ],
      total: 1,
    });
    expect(serviceAccountApi.list).toHaveBeenCalledWith(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "bot%_'\\",
        size: 20,
        sort: "created_at",
        status: "ready",
      },
      { signal: undefined },
    );
  });

  it("maps one-time create credentials and repeatable lifecycle operations", async () => {
    const credential = {
      access_token_lifetime_seconds: 300,
      audience: "gateway-audience",
      client_id: "service-client",
      client_secret: "one-time-secret",
      gateway_endpoint: "https://gateway.example.test:443",
      gateway_name: "team-gateway",
      grant_type: "client_credentials" as const,
      issuer: "https://issuer.example.test/realms/openshell",
      token_endpoint:
        "https://issuer.example.test/realms/openshell/protocol/openid-connect/token",
    };
    const created: OpenShellGatewayServiceAccountCreateResponse = {
      ...serviceAccount(),
      credential,
    };
    serviceAccountApi.create.mockResolvedValue(created);
    serviceAccountApi.get.mockResolvedValue({
      ...serviceAccount(),
      connection: credential,
    });
    serviceAccountApi.revoke.mockResolvedValue(
      serviceAccount({ status: "revoking" }),
    );
    serviceAccountApi.delete.mockResolvedValue(undefined);
    serviceAccountApi.updateRole.mockResolvedValue(
      serviceAccount({ role: "openshell-admin" }),
    );

    await expect(
      controlPlane.createOpenShellGatewayServiceAccount(
        "gateway-1",
        {
          expiresAt: "2026-11-19T12:00:00Z",
          name: "deploy-bot",
          role: "openshell-user",
        },
        context,
      ),
    ).resolves.toMatchObject({
      credential: { clientSecret: "one-time-secret" },
      serviceAccount: { id: "account-1" },
    });
    await expect(
      controlPlane.getOpenShellGatewayServiceAccount(
        "gateway-1",
        "account-1",
        context,
      ),
    ).resolves.toMatchObject({ connection: { clientId: "service-client" } });
    await expect(
      controlPlane.revokeOpenShellGatewayServiceAccount(
        "gateway-1",
        "account-1",
        context,
      ),
    ).resolves.toMatchObject({ status: "revoking" });
    await expect(
      controlPlane.updateOpenShellGatewayServiceAccountRole(
        "gateway-1",
        "account-1",
        { role: "openshell-admin" },
        context,
      ),
    ).resolves.toMatchObject({ role: "openshell-admin" });
    expect(serviceAccountApi.updateRole).toHaveBeenCalledWith(
      "gateway-1",
      "account-1",
      { role: "openshell-admin" },
      expect.anything(),
    );
    await expect(
      controlPlane.deleteOpenShellGatewayServiceAccount(
        "gateway-1",
        "account-1",
        context,
      ),
    ).resolves.toBeUndefined();
  });

  it("resolves a managed cluster into a gateway placement", async () => {
    const abortController = new AbortController();
    managedClusterApi.get.mockResolvedValue(managedCluster());

    await expect(
      controlPlane.getGatewayPlacement("cluster-east", {
        ...context,
        signal: abortController.signal,
      }),
    ).resolves.toMatchObject({
      id: "cluster-east",
      name: "Cluster East",
    });
    expect(managedClusterApi.get).toHaveBeenCalledWith("cluster-east", {
      signal: abortController.signal,
    });
  });

  // Verifies: WEB-UDOC-07
  it("carries the cluster capability labels so runbooks can find VPN gateways", async () => {
    managedClusterApi.list.mockResolvedValue(
      managedClusterList([
        managedCluster({
          capabilities: ["network/vpn", "provider/aws"],
          id: "cluster-east",
        }),
      ]),
    );

    await expect(
      controlPlane.getGatewayPlacements(["cluster-east"], context),
    ).resolves.toEqual([
      expect.objectContaining({
        capabilities: ["network/vpn", "provider/aws"],
        id: "cluster-east",
      }),
    ]);
  });

  it("resolves a cold page of distinct cluster identifiers in one batch", async () => {
    const clusterIds = Array.from(
      { length: 20 },
      (_, index) => `cluster-${String(index)}`,
    ).sort();
    managedClusterApi.list.mockResolvedValue(
      managedClusterList(
        clusterIds.map((id) => managedCluster({ id, name: `Name for ${id}` })),
      ),
    );

    await expect(
      controlPlane.getGatewayPlacements(
        [...clusterIds, " cluster-0 ", "", "cluster-1"],
        context,
      ),
    ).resolves.toHaveLength(20);
    expect(managedClusterApi.list).toHaveBeenCalledOnce();
    expect(managedClusterApi.list).toHaveBeenCalledWith(
      {
        orderBy: "id asc",
        page: 1,
        // eslint-disable-next-line no-restricted-syntax -- UIS-PERF-02: test expectation for one batch of 20 ids, below the declared batch size of 25.
        search: `id in (${clusterIds.map((id) => `'${id}'`).join(", ")})`,
        size: 25,
      },
      { signal: undefined },
    );
    expect(managedClusterApi.get).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UDOC-07.02, UIS-PERF-02.03
  it("splits 101 distinct cluster ids into 5 declared batches of at most 25", async () => {
    const distinct = Array.from(
      { length: 101 },
      (_, index) => `cluster-${String(index).padStart(3, "0")}`,
    );
    managedClusterApi.list.mockImplementation(
      (request: { search?: string }) => {
        const ids = [...(request.search ?? "").matchAll(/'([^']+)'/gu)].map(
          (match) => match[1] ?? "",
        );
        return Promise.resolve(
          managedClusterList(ids.map((id) => managedCluster({ id }))),
        );
      },
    );

    await expect(
      controlPlane.getGatewayPlacements(
        [...distinct, "cluster-000", "cluster-050", "cluster-100"],
        context,
      ),
    ).resolves.toHaveLength(101);

    expect(managedClusterApi.list).toHaveBeenCalledTimes(5);
    const requested: string[] = [];
    for (const [request] of managedClusterApi.list.mock.calls as [
      { search: string; size: number },
    ][]) {
      const ids = [...request.search.matchAll(/'([^']+)'/gu)].map(
        (match) => match[1] ?? "",
      );
      expect(ids.length).toBeLessThanOrEqual(25);
      expect(request.size).toBe(25);
      const url = `/api/hypershell/v1/managed_clusters?${new URLSearchParams({
        orderBy: "id asc",
        page: "1",
        search: request.search,
        size: String(request.size),
      }).toString()}`;
      expect(url.length).toBeLessThan(2048);
      requested.push(...ids);
    }
    expect(requested).toHaveLength(101);
    expect(new Set(requested).size).toBe(101);
  });

  it("rejects an inconsistent cluster batch response", async () => {
    managedClusterApi.list.mockResolvedValue(
      managedClusterList([managedCluster({ id: "cluster-unrequested" })]),
    );

    await expect(
      controlPlane.getGatewayPlacements(["cluster-east"], context),
    ).rejects.toMatchObject({ kind: "unavailable" });
  });

  it("skips the cluster API when a placement batch has no identifiers", async () => {
    await expect(
      controlPlane.getGatewayPlacements(["", "  "], context),
    ).resolves.toEqual([]);
    expect(managedClusterApi.list).not.toHaveBeenCalled();
  });

  it("uses the API search grammar for quoted batch identifiers", async () => {
    managedClusterApi.list.mockResolvedValue(managedClusterList([]));

    await controlPlane.getGatewayPlacements(["team's\\cluster"], context);

    expect(managedClusterApi.list).toHaveBeenCalledWith(
      expect.objectContaining({
        search: "id in ('team''s\\cluster')",
      }),
      { signal: undefined },
    );
  });

  it("reports when a bounded placement search has more results", async () => {
    managedClusterApi.list.mockResolvedValue(
      managedClusterList(
        Array.from({ length: 20 }, (_, index) =>
          managedCluster({
            id: `cluster-${String(index)}`,
            name: `Cluster ${String(index)}`,
          }),
        ),
        21,
      ),
    );

    await expect(
      controlPlane.findGatewayPlacements("", context),
    ).resolves.toMatchObject({ hasMore: true });
    expect(managedClusterApi.list).toHaveBeenCalledOnce();
    expect(managedClusterApi.list).toHaveBeenCalledWith(
      expect.objectContaining({ search: "oidc_subject <> ''" }),
      expect.anything(),
    );
  });

  it("treats ILIKE wildcard and escape characters as search literals", async () => {
    managedClusterApi.list.mockResolvedValue(managedClusterList([]));
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.findGatewayPlacements("my_cluster%\\west's", context);
    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "my_cluster%\\west's",
      },
      context,
    );

    expect(managedClusterApi.list).toHaveBeenCalledWith(
      expect.objectContaining({
        search:
          "oidc_subject <> '' and name ilike '%my\\_cluster\\%\\\\west''s%'",
      }),
      { signal: undefined },
    );
    expect(gatewayApi.list).toHaveBeenCalledWith(
      expect.objectContaining({
        search:
          "name ilike '%my\\_cluster\\%\\\\west''s%' or cluster_id ilike '%my\\_cluster\\%\\\\west''s%' or status ilike '%my\\_cluster\\%\\\\west''s%' or route_address ilike '%my\\_cluster\\%\\\\west''s%' or external_dns ilike '%my\\_cluster\\%\\\\west''s%'",
      }),
      { signal: undefined },
    );
  });

  it("maps exactly one authoritative gateway page with search and sort", async () => {
    const abortController = new AbortController();
    gatewayApi.list.mockResolvedValueOnce(
      gatewayList([gateway({ created_at: "2026-08-10T14:30:00Z" })], 21, 2),
    );

    await expect(
      controlPlane.listGateways(listRequest, {
        ...context,
        signal: abortController.signal,
      }),
    ).resolves.toMatchObject({
      items: [
        {
          createdAt: "2026-08-10T14:30:00Z",
          id: "gateway-1",
          name: "Team gateway",
        },
      ],
      page: 2,
      size: 20,
      total: 21,
    });
    expect(gatewayApiFactory).toHaveBeenCalledWith(context.correlationId);
    expect(gatewayApi.list).toHaveBeenCalledOnce();
    expect(gatewayApi.list).toHaveBeenCalledWith(
      {
        orderBy: "status desc",
        page: 2,
        search:
          "name ilike '%team''s gateway%' or cluster_id ilike '%team''s gateway%' or status ilike '%team''s gateway%' or route_address ilike '%team''s gateway%' or external_dns ilike '%team''s gateway%'",
        size: 20,
      },
      { signal: abortController.signal },
    );
  });

  it("sorts displayed route endpoints by their authoritative field", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "",
        sortDirection: "asc",
        sortField: "endpoint",
      },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      expect.objectContaining({ orderBy: "route_address asc" }),
      { signal: undefined },
    );
  });

  it("includes creator usernames in gateway search only when requested", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      { ...listRequest, page: 1, search: "kim-developer" },
      context,
    );
    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "kim-developer",
        searchCreatedBy: true,
      },
      context,
    );

    expect(gatewayApi.list).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({
        search:
          "name ilike '%kim-developer%' or cluster_id ilike '%kim-developer%' or status ilike '%kim-developer%' or route_address ilike '%kim-developer%' or external_dns ilike '%kim-developer%'",
      }),
      { signal: undefined },
    );
    expect(gatewayApi.list).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        search:
          "name ilike '%kim-developer%' or cluster_id ilike '%kim-developer%' or status ilike '%kim-developer%' or route_address ilike '%kim-developer%' or external_dns ilike '%kim-developer%' or gateway_creators.username ilike '%kim-developer%'",
      }),
      { signal: undefined },
    );
  });

  // Verifies: WEB-GLIS-06.04, UIS-PERF-02
  it.each(["a", "_", "'", "\\", "é", "界", "😀"])(
    "keeps a maximum-length %s gateway search URL shorter than 2 KiB",
    async (character) => {
      const page = 999999999;
      // The adapter rejects a response for a different page, so echo it.
      gatewayApi.list.mockResolvedValue(gatewayList([], 0, page));
      const search = character.repeat(
        Math.floor(gatewayListSearchMaxLength / character.length),
      );

      await controlPlane.listGateways(
        {
          ...listRequest,
          onlyMine: true,
          page,
          search,
          searchCreatedBy: true,
          size: 100,
          sortField: "activeSandboxes",
        },
        context,
      );

      const [[request]] = gatewayApi.list.mock.calls as [
        [Record<string, boolean | number | string>],
      ];
      const url = `/api/hypershell/v1/gateways?${new URLSearchParams(
        Object.entries(request).map(([key, value]) => [key, String(value)]),
      ).toString()}`;
      expect(url.length).toBeLessThan(2048);
    },
  );

  it("sorts gateway creators by the API created-by field", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "",
        sortDirection: "desc",
        sortField: "owner",
      },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      expect.objectContaining({ orderBy: "created_by desc" }),
      { signal: undefined },
    );
  });

  it("sorts the sandbox column by the authoritative count field", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "",
        sortDirection: "desc",
        sortField: "activeSandboxes",
      },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      expect.objectContaining({ orderBy: "active_sandbox_count desc" }),
      { signal: undefined },
    );
  });

  // Verifies: WEB-GLIS-02.12, OSG-SVCX-16
  it.each(["asc", "desc"] as const)(
    "sorts the Services column by the server-computed count (%s)",
    async (sortDirection) => {
      gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

      await controlPlane.listGateways(
        {
          ...listRequest,
          page: 1,
          search: "",
          sortDirection,
          sortField: "exposedServices",
        },
        context,
      );

      expect(gatewayApi.list).toHaveBeenCalledWith(
        expect.objectContaining({
          orderBy: `exposed_service_count ${sortDirection}`,
        }),
        { signal: undefined },
      );
    },
  );

  // Verifies: WEB-GLIS-02.17
  it("maps an API that rejects the Services sort to a typed list failure", async () => {
    gatewayApi.list.mockRejectedValue(
      new SDKAPIError({
        code: "",
        href: "",
        id: "",
        kind: "Error",
        operation_id: "operation-1",
        reason: "invalid orderBy field: exposed_service_count",
        status_code: 400,
      }),
    );

    const failure = await controlPlane
      .listGateways(
        {
          ...listRequest,
          sortDirection: "desc",
          sortField: "exposedServices",
        },
        context,
      )
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({ kind: "unknown" });
    expect(gatewayApi.list).toHaveBeenCalledOnce();
  });

  it("maps explicit OIDC connection values from the gateway response", async () => {
    gatewayApi.get.mockResolvedValue(
      gateway({
        oidc: JSON.stringify({
          audience: "openshell-api",
          client_id: "openshell-cli",
          issuer: "https://issuer.example.test/realms/openshell",
        }),
      }),
    );

    await expect(
      controlPlane.getGateway("gateway-1", context),
    ).resolves.toMatchObject({
      oidcAudience: "openshell-api",
      oidcClientId: "openshell-cli",
      oidcIssuer: "https://issuer.example.test/realms/openshell",
    });
  });

  it("derives the endpoint from route_address when external_dns is absent", async () => {
    gatewayApi.get.mockResolvedValue(
      gateway({
        external_dns: "",
        route_address: "grpcs://openshell-gw-test.apps.example.com:443",
      }),
    );

    await expect(
      controlPlane.getGateway("gateway-1", context),
    ).resolves.toMatchObject({
      externalDns: "openshell-gw-test.apps.example.com:443",
    });
  });

  it("maps console_address to the console URL so the open-console action renders", async () => {
    gatewayApi.get.mockResolvedValue(
      gateway({
        console_address: "https://console-openshell-abc123.gw.localhost",
      }),
    );

    await expect(
      controlPlane.getGateway("gateway-1", context),
    ).resolves.toMatchObject({
      consoleUrl: "https://console-openshell-abc123.gw.localhost",
    });
  });

  // Verifies: WEB-VER-04.01
  it("maps gateway_version to the reconciled gateway version", async () => {
    gatewayApi.get.mockResolvedValue(
      gateway({ gateway_version: " v0.0.109-rh9a8f8 " }),
    );

    await expect(
      controlPlane.getGateway("gateway-1", context),
    ).resolves.toMatchObject({ gatewayVersion: "v0.0.109-rh9a8f8" });
  });

  it("sorts gateways by the API gateway-version field", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      {
        ...listRequest,
        page: 1,
        search: "",
        sortDirection: "asc",
        sortField: "version",
      },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      expect.objectContaining({ orderBy: "gateway_version asc" }),
      { signal: undefined },
    );
  });

  it("leaves the console URL unavailable when console_address is absent", async () => {
    gatewayApi.get.mockResolvedValue(gateway({ console_address: "" }));

    const result = await controlPlane.getGateway("gateway-1", context);

    expect(result.consoleUrl).toBeUndefined();
  });

  it("keeps malformed OIDC connection values unavailable", async () => {
    gatewayApi.get.mockResolvedValue(gateway({ oidc: "not-json" }));

    const result = await controlPlane.getGateway("gateway-1", context);

    expect(result.oidcAudience).toBeUndefined();
    expect(result.oidcClientId).toBeUndefined();
    expect(result.oidcIssuer).toBeUndefined();
  });

  it("rejects an incomplete upstream page instead of returning a partial list", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([gateway()], 41, 2));

    await expect(
      controlPlane.listGateways(listRequest, context),
    ).rejects.toMatchObject({ kind: "unavailable" });
    expect(gatewayApi.list).toHaveBeenCalledOnce();
  });

  it("omits a search expression when the filter is blank", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      { ...listRequest, page: 1, search: "   " },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      { orderBy: "status desc", page: 1, size: 20 },
      { signal: undefined },
    );
  });

  // Verifies: WEB-GLIS-02.11
  it.each(["asc", "desc"] as const)(
    "sorts Created %s on the server by the full creation timestamp",
    async (sortDirection) => {
      gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

      await controlPlane.listGateways(
        {
          ...listRequest,
          page: 1,
          search: "",
          sortDirection,
          sortField: "created",
        },
        context,
      );

      expect(gatewayApi.list).toHaveBeenCalledWith(
        { orderBy: `created_at ${sortDirection}`, page: 1, size: 20 },
        { signal: undefined },
      );
    },
  );

  it("sorts gateways by the API creation timestamp", async () => {
    gatewayApi.list.mockResolvedValue(gatewayList([], 0, 1));

    await controlPlane.listGateways(
      { ...listRequest, page: 1, search: "", sortField: "created" },
      context,
    );

    expect(gatewayApi.list).toHaveBeenCalledWith(
      { orderBy: "created_at desc", page: 1, size: 20 },
      { signal: undefined },
    );
  });

  it("provisions from placement intent with name and placement only", async () => {
    gatewayApi.create.mockResolvedValue(gateway({}));

    await controlPlane.provisionGateway(
      {
        name: "team-gateway",
        placement: { selector: ["network/public", "provider/aws"] },
      },
      context,
    );

    expect(gatewayApi.create).toHaveBeenCalledWith(
      {
        name: "team-gateway",
        placement: { selector: ["network/public", "provider/aws"] },
      },
      { signal: undefined },
    );
  });

  it("maps backend placement availability", async () => {
    gatewayApi.placementAvailability.mockResolvedValue({
      placements: [
        {
          available: true,
          selector: ["network/public", "provider/aws"],
        },
        {
          available: false,
          reason: "no-eligible-cluster",
          selector: ["network/vpn", "provider/ibm"],
        },
      ],
    });

    if (controlPlane.getGatewayPlacementAvailability === undefined) {
      throw new Error("placement availability operation is unavailable");
    }
    await expect(
      controlPlane.getGatewayPlacementAvailability(
        [
          ["network/public", "provider/aws"],
          ["network/vpn", "provider/ibm"],
        ],
        context,
      ),
    ).resolves.toEqual({
      placements: [
        {
          available: true,
          reason: undefined,
          selector: ["network/public", "provider/aws"],
        },
        {
          available: false,
          reason: "no-eligible-cluster",
          selector: ["network/vpn", "provider/ibm"],
        },
      ],
    });
    expect(gatewayApi.placementAvailability).toHaveBeenCalledWith(
      {
        selectors: [
          ["network/public", "provider/aws"],
          ["network/vpn", "provider/ibm"],
        ],
      },
      { signal: undefined },
    );
  });

  it("maps detail, rename, and deletion operations", async () => {
    gatewayApi.get.mockResolvedValue(gateway());
    gatewayApi.update.mockResolvedValue(gateway({ name: "Renamed gateway" }));
    gatewayApi.delete.mockResolvedValue(undefined);

    await expect(
      controlPlane.getGateway("gateway-1", context),
    ).resolves.toMatchObject({ id: "gateway-1", name: "Team gateway" });
    await expect(
      controlPlane.renameGateway("gateway-1", "Renamed gateway", context),
    ).resolves.toMatchObject({ name: "Renamed gateway" });
    await expect(
      controlPlane.removeGateway("gateway-1", context),
    ).resolves.toBeUndefined();

    expect(gatewayApi.get).toHaveBeenCalledWith("gateway-1", {
      signal: undefined,
    });
    expect(gatewayApi.update).toHaveBeenCalledWith(
      "gateway-1",
      { name: "Renamed gateway" },
      { signal: undefined },
    );
    expect(gatewayApi.delete).toHaveBeenCalledWith("gateway-1", {
      signal: undefined,
    });
  });

  it("maps SDK failures into stable application failures", async () => {
    serviceAccountApi.create.mockRejectedValue(
      new SDKAPIError({
        code: "service_account_name_exists",
        href: "",
        id: "",
        kind: "Error",
        operation_id: "operation-1",
        reason: "raw provider detail",
        status_code: 409,
      }),
    );

    const failure = await controlPlane
      .createOpenShellGatewayServiceAccount(
        "gateway-1",
        {
          expiresAt: "2026-11-19T12:00:00Z",
          name: "deploy-bot",
          role: "openshell-user",
        },
        context,
      )
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({
      code: "service-account-name-exists",
      kind: "conflict",
      operationId: "operation-1",
    });
    expect((failure as Error).message).not.toContain("raw provider detail");
  });

  it("does not expose unrecognized API error codes", async () => {
    gatewayApi.update.mockRejectedValue(
      new SDKAPIError({
        code: "provider_specific_conflict",
        href: "",
        id: "",
        kind: "Error",
        operation_id: "operation-2",
        reason: "raw provider detail",
        status_code: 409,
      }),
    );

    const failure = await controlPlane
      .renameGateway("gateway-1", "Existing gateway", context)
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({
      code: undefined,
      detail: undefined,
      kind: "conflict",
      operationId: "operation-2",
    });
    expect((failure as Error).message).not.toContain("raw provider detail");
  });

  // Verifies: WEB-GLIS-18.08
  it("maps the default-workspace membership state of service accounts", async () => {
    serviceAccountApi.list.mockResolvedValue(
      serviceAccountList([
        serviceAccount({ default_workspace: { status: "pending" } }),
        serviceAccount({ default_workspace: { status: "ready" } }),
        serviceAccount({
          default_workspace: {
            message: " OpenShell is not reachable. ",
            reason: "openshell_unavailable",
            status: "failed",
          },
        }),
        serviceAccount(),
      ]),
    );

    const page = await controlPlane.listOpenShellGatewayServiceAccounts(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "",
        size: 20,
        sort: "created_at",
      },
      context,
    );

    expect(page.items.map((item) => item.defaultWorkspace)).toEqual([
      { status: "pending" },
      { status: "ready" },
      {
        message: "OpenShell is not reachable.",
        reason: "openshell_unavailable",
        status: "failed",
      },
      undefined,
    ]);
    expect(page.items[3]).not.toHaveProperty("defaultWorkspace");
  });

  it("maps the gateway access list to a domain page with joined fields", async () => {
    gatewayAccessApi.list.mockResolvedValue({
      capabilities: {
        caller_role: "owner",
        can_manage_access: true,
        can_manage_owners: true,
      },
      items: [
        {
          email: null,
          granted_at: "2026-10-01T00:00:00Z",
          name: "Ann Owner",
          role: "owner",
          role_binding_id: "rb-1",
          user_id: "u-1",
          username: "ann",
          workspaces: [],
        },
      ],
      page: 1,
      size: 20,
      total: 1,
      workspace_visibility: { status: "available" },
      workspaces: ["billing", "default"],
    });

    const page = await controlPlane.listGatewayAccess(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "",
        size: 20,
        sort: "granted_at",
        workspace: "default",
      },
      context,
    );

    expect(gatewayAccessApi.list).toHaveBeenCalledWith(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        size: 20,
        sort: "granted_at",
        workspace: "default",
      },
      { signal: undefined },
    );
    expect(page.capabilities).toEqual({
      callerRole: "owner",
      canManageAccess: true,
      canManageOwners: true,
    });
    expect(page.items[0]).toMatchObject({
      name: "Ann Owner",
      role: "owner",
      roleBindingId: "rb-1",
      userId: "u-1",
      username: "ann",
      workspaces: [],
    });
    expect(page.items[0]).not.toHaveProperty("email");
    expect(page.workspaces).toEqual(["billing", "default"]);
    expect(page.workspaceVisibility).toEqual({ status: "available" });
  });

  // Verifies: GTW-BOOT-08.03
  it("maps unavailable workspace visibility with the server reason", async () => {
    gatewayAccessApi.list.mockResolvedValue({
      capabilities: { can_manage_access: true, can_manage_owners: true },
      items: [],
      page: 1,
      size: 20,
      total: 0,
      workspace_visibility: {
        code: "workspace_visibility_unavailable",
        message:
          "HyperShell could not connect to the OpenShell gateway to read workspace memberships.",
        status: "unavailable",
      },
      workspaces: [],
    });
    serviceAccountApi.list.mockResolvedValue({
      ...serviceAccountList([]),
      workspace_visibility: { status: "unavailable" },
    });
    const request = {
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    } as const;

    const accessPage = await controlPlane.listGatewayAccess(
      "gateway-1",
      { ...request, sort: "granted_at" },
      context,
    );
    const serviceAccountPage =
      await controlPlane.listOpenShellGatewayServiceAccounts(
        "gateway-1",
        request,
        context,
      );

    expect(accessPage.workspaceVisibility).toEqual({
      detail:
        "HyperShell could not connect to the OpenShell gateway to read workspace memberships.",
      status: "unavailable",
    });
    expect(serviceAccountPage.workspaceVisibility).toEqual({
      status: "unavailable",
    });
  });

  it("grants access and maps the resulting record", async () => {
    gatewayAccessApi.create.mockResolvedValue({
      email: "dana@example.com",
      granted_at: "2026-10-02T00:00:00Z",
      name: "Dana",
      role: "user",
      role_binding_id: "rb-2",
      user_id: "u-2",
      username: "dana",
      workspaces: ["default"],
    });

    const record = await controlPlane.grantGatewayAccess(
      "gateway-1",
      {
        role: "user",
        skipDefaultWorkspaceBootstrap: true,
        username: "dana",
      },
      context,
    );

    expect(gatewayAccessApi.create).toHaveBeenCalledWith(
      "gateway-1",
      {
        role: "user",
        skip_default_workspace_bootstrap: true,
        username: "dana",
      },
      { signal: undefined },
    );
    expect(record).toMatchObject({
      email: "dana@example.com",
      role: "user",
      userId: "u-2",
      workspaces: ["default"],
    });
  });

  it("maps a 409 on role change to a conflict (last-owner protection)", async () => {
    gatewayAccessApi.update.mockRejectedValue(
      new SDKAPIError({
        code: "conflict",
        href: "",
        id: "",
        kind: "Error",
        operation_id: "op-c",
        reason: "a gateway must keep at least one owner",
        status_code: 409,
      }),
    );

    const failure = await controlPlane
      .changeGatewayAccessRole("gateway-1", "u-1", "user", context)
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({ kind: "conflict" });
  });

  it("maps a 403 on revoke to denied", async () => {
    gatewayAccessApi.delete.mockRejectedValue(
      new SDKAPIError({
        code: "forbidden",
        href: "",
        id: "",
        kind: "Error",
        operation_id: "op-d",
        reason: "only owners can revoke an owner",
        status_code: 403,
      }),
    );

    const failure = await controlPlane
      .revokeGatewayAccess("gateway-1", "u-1", context)
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({ kind: "denied" });
  });

  it("searches the directory and maps candidates", async () => {
    gatewayAccessApi.searchDirectory.mockResolvedValue({
      items: [
        { email: null, name: "Dana", subject: "sub-1", username: "dana" },
      ],
    });

    const candidates = await controlPlane.searchGatewayDirectory(
      "gateway-1",
      "da",
      context,
    );

    expect(gatewayAccessApi.searchDirectory).toHaveBeenCalledWith(
      "gateway-1",
      "da",
      { signal: undefined },
    );
    expect(candidates).toEqual([
      { name: "Dana", subject: "sub-1", username: "dana" },
    ]);
  });
});

describe("gateway effective policies adapter", () => {
  // Verifies: WEB-GLIS-26
  it("reads a gateway's effective policies through the policy transport", async () => {
    const request = vi.fn(() =>
      Promise.resolve({
        defaults: { cpu_limit: "2", cpu_request: "500m" },
        gateway_id: "gateway/1",
        global_mode: "enforce",
        policies: [
          {
            effective_mode: "enforce",
            effective_mode_reason: "platform_enforced",
            name: "cap",
            target: { exclude: ["other-gateway"] },
          },
        ],
      }),
    );
    const policyFactory = vi.fn(() => ({ request }));
    const adapter = createGatewayControlPlaneAdapter(
      gatewayApiFactory,
      policyFactory,
    );

    const result = await adapter.getGatewayEffectivePolicies?.(
      "gateway/1",
      context,
    );

    expect(policyFactory).toHaveBeenCalledWith(context.correlationId);
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/v1/gateways/gateway%2F1/effective_policies",
      { signal: undefined },
    );
    expect(result?.globalMode).toBe("enforce");
    expect(result?.defaults).toEqual({ cpuLimit: "2", cpuRequest: "500m" });
    expect(result?.policies[0]?.effectiveModeReason).toBe("platform-enforced");
    expect(JSON.stringify(result)).not.toContain("other-gateway");
  });

  it("maps a denied effective policies read to a typed error", async () => {
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request: () =>
        Promise.reject(
          new SDKAPIError({
            code: "forbidden",
            href: "",
            id: "",
            kind: "Error",
            operation_id: "op-1",
            reason: "denied",
            status_code: 403,
          }),
        ),
    }));

    await expect(
      adapter.getGatewayEffectivePolicies?.("gateway-1", context),
    ).rejects.toMatchObject({ kind: "denied", operationId: "op-1" });
  });

  it("omits effective policies without a policy transport", () => {
    expect("getGatewayEffectivePolicies" in controlPlane).toBe(false);
  });
});

describe("gateway access platform service account adapter", () => {
  function sdkError(statusCode: number, code = "error") {
    return new SDKAPIError({
      code,
      href: "",
      id: "",
      kind: "Error",
      operation_id: "op-psa",
      reason: "refused",
      status_code: statusCode,
    });
  }

  beforeEach(() => {
    vi.clearAllMocks();
  });

  // Verifies: WEB-ACC-02.02, WEB-ACC-03.02
  it("maps account rows and sends the subject type filter", async () => {
    gatewayAccessApi.list.mockResolvedValue({
      capabilities: { can_manage_access: true, can_manage_owners: true },
      items: [
        {
          can_view_service_account: false,
          client_id: "hs-psa-35GtY7",
          granted_at: "2026-11-04T10:20:00Z",
          name: "fleet-bot",
          role: "admin",
          role_binding_id: "rb-psa",
          service_account_id: "35GtY7",
          user_id: "u-psa",
          username: "service-account-hs-psa-35GtY7",
          workspaces: [],
        },
        {
          can_view_service_account: true,
          granted_at: "2026-10-01T00:00:00Z",
          name: "Ann Owner",
          role: "owner",
          role_binding_id: "rb-1",
          user_id: "u-1",
          username: "ann",
          workspaces: [],
        },
      ],
      page: 1,
      size: 20,
      total: 2,
      workspace_visibility: { status: "available" },
      workspaces: [],
    });

    const page = await controlPlane.listGatewayAccess(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "hs-psa-35GtY7",
        size: 20,
        sort: "granted_at",
        type: "service_account",
      },
      context,
    );

    expect(gatewayAccessApi.list).toHaveBeenCalledWith(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "hs-psa-35GtY7",
        size: 20,
        sort: "granted_at",
        type: "service_account",
      },
      { signal: undefined },
    );
    expect(page.items[0]).toMatchObject({
      canViewServiceAccount: false,
      clientId: "hs-psa-35GtY7",
      name: "fleet-bot",
      serviceAccountId: "35GtY7",
    });
    // People rows carry no account fields, even if the server sent one.
    expect(page.items[1]).not.toHaveProperty("serviceAccountId");
    expect(page.items[1]).not.toHaveProperty("canViewServiceAccount");
  });

  // Verifies: WEB-ACC-05.08
  it("maps the default-workspace membership state of user rows", async () => {
    const row = {
      granted_at: "2026-12-01T09:00:00Z",
      name: "Dana Scully",
      role: "user" as const,
      user_id: "u-dana",
      username: "dana",
      workspaces: [],
    };
    gatewayAccessApi.list.mockResolvedValue({
      capabilities: { can_manage_access: true, can_manage_owners: true },
      items: [
        {
          ...row,
          default_workspace: { status: "pending" },
          role_binding_id: "rb-pending",
        },
        {
          ...row,
          default_workspace: { status: "ready" },
          role_binding_id: "rb-ready",
        },
        {
          ...row,
          default_workspace: {
            message: " The gateway refused the member. ",
            reason: "default_workspace_bootstrap_failed",
            status: "failed",
          },
          role_binding_id: "rb-failed",
        },
        {
          ...row,
          default_workspace: { message: " ", status: "failed" },
          role_binding_id: "rb-failed-bare",
        },
        {
          ...row,
          // A status this console does not know is never shown as ready.
          default_workspace: { status: "retrying" as "pending" },
          role_binding_id: "rb-unknown",
        },
        { ...row, role_binding_id: "rb-untracked" },
      ],
      page: 1,
      size: 20,
      total: 6,
      workspace_visibility: { status: "available" },
      workspaces: [],
    });

    const page = await controlPlane.listGatewayAccess(
      "gateway-1",
      {
        order: "desc",
        page: 1,
        search: "dana",
        size: 20,
        sort: "granted_at",
      },
      context,
    );

    expect(page.items.map((item) => item.defaultWorkspace)).toEqual([
      { status: "pending" },
      { status: "ready" },
      {
        message: "The gateway refused the member.",
        reason: "default_workspace_bootstrap_failed",
        status: "failed",
      },
      { status: "failed" },
      undefined,
      undefined,
    ]);
    expect(page.items[5]).not.toHaveProperty("defaultWorkspace");
  });

  // Verifies: WEB-ACC-13.01
  it("grants a platform service account by ID without a username", async () => {
    gatewayAccessApi.create.mockResolvedValue({
      granted_at: "2026-12-08T00:00:00Z",
      name: "ml-training-scheduler",
      role: "user",
      role_binding_id: "rb-psa",
      service_account_id: "psa-8Tr5",
      user_id: "u-psa",
      username: "service-account-hs-psa-8Tr5",
      workspaces: ["default"],
    });

    const record = await controlPlane.grantGatewayAccess(
      "gateway-1",
      {
        role: "user",
        serviceAccountId: "psa-8Tr5",
        skipDefaultWorkspaceBootstrap: false,
      },
      context,
    );

    expect(gatewayAccessApi.create).toHaveBeenCalledWith(
      "gateway-1",
      {
        role: "user",
        service_account_id: "psa-8Tr5",
        skip_default_workspace_bootstrap: false,
      },
      { signal: undefined },
    );
    expect(record.serviceAccountId).toBe("psa-8Tr5");
  });

  // Verifies: WEB-ACC-13.02
  it("maps a 409 account grant refusal to a conflict", async () => {
    gatewayAccessApi.create.mockRejectedValue(sdkError(409, "conflict"));

    await expect(
      controlPlane.grantGatewayAccess(
        "gateway-1",
        { role: "admin", serviceAccountId: "psa-1" },
        context,
      ),
    ).rejects.toMatchObject({ kind: "conflict" });
  });

  // Verifies: WEB-ACC-12.01
  it("lists the caller's accounts as one bounded page sorted by name", async () => {
    const request = vi.fn(() =>
      Promise.resolve({
        items: [
          {
            client_id: "hs-psa-Rp1",
            id: "Rp1",
            name: "release-pipeline",
            status: "ready",
            subject: "sub-1",
          },
          {
            client_id: "hs-psa-Pc2",
            disabled_at: "2026-12-01T00:00:00Z",
            id: "Pc2",
            name: "payments-ci",
            status: "ready",
          },
          {
            client_id: "hs-psa-X",
            id: "X",
            name: "future-bot",
            status: "something-new",
          },
        ],
        page: 1,
        size: 20,
        total: 31,
      }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    const page = await adapter.findGrantablePlatformServiceAccounts?.(
      "release",
      context,
    );

    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/v1/platform_service_accounts?order=asc&page=1&size=20&sort=name&search=release",
      { signal: undefined },
    );
    expect(page).toEqual({
      items: [
        {
          clientId: "hs-psa-Rp1",
          id: "Rp1",
          name: "release-pipeline",
          status: "ready",
          subject: "sub-1",
        },
        {
          clientId: "hs-psa-Pc2",
          id: "Pc2",
          name: "payments-ci",
          status: "disabled",
        },
        {
          clientId: "hs-psa-X",
          id: "X",
          name: "future-bot",
          status: "error",
        },
      ],
      total: 31,
    });
  });

  // Verifies: WEB-ACC-12.02, WEB-ACC-12.03, WEB-ACC-12.04
  it("looks up a client ID on the gateway and maps 404 to not found", async () => {
    const request = vi
      .fn()
      .mockResolvedValueOnce({
        has_access: true,
        id: "9Wq4Lm",
        name: "security-scanner",
        role: "user",
        status: "ready",
      })
      .mockRejectedValueOnce(sdkError(404, "not_found"));
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    await expect(
      adapter.lookupGatewayAccessServiceAccount?.(
        "gateway/1",
        "hs-psa-9Wq4Lm",
        context,
      ),
    ).resolves.toEqual({
      hasAccess: true,
      id: "9Wq4Lm",
      name: "security-scanner",
      role: "user",
      status: "ready",
    });
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/v1/gateways/gateway%2F1/access/service_account?client_id=hs-psa-9Wq4Lm",
      { signal: undefined },
    );
    await expect(
      adapter.lookupGatewayAccessServiceAccount?.(
        "gateway-1",
        "hs-psa-unknown",
        context,
      ),
    ).rejects.toMatchObject({ kind: "not-found" });
  });

  // Verifies: WEB-ACC-02
  it("reads the subject of one platform service account", async () => {
    const request = vi.fn(() =>
      Promise.resolve({ id: "Ne4Qz2", subject: "sub-nightly" }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    await expect(
      adapter.getPlatformServiceAccountSubject?.("Ne4Qz2", context),
    ).resolves.toBe("sub-nightly");
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/v1/platform_service_accounts/Ne4Qz2",
      { signal: undefined },
    );
  });

  // Verifies: WEB-GLIS-02.06
  it("maps the platform service account creator marker", async () => {
    gatewayApi.get.mockResolvedValue({
      cluster_id: "cluster-1",
      created_by: "fleet-bot",
      created_by_service_account_id: "35GtY7",
      id: "gateway-1",
      name: "research-gateway",
      namespace: "openshell",
    });

    const record = await controlPlane.getGateway("gateway-1", context);

    expect(record).toMatchObject({
      createdBy: "fleet-bot",
      createdByServiceAccountId: "35GtY7",
    });
  });
});

describe("gateway CI trusts adapter", () => {
  function sdkError(statusCode: number, reason = "refused") {
    return new SDKAPIError({
      code: "error",
      href: "",
      id: "",
      kind: "Error",
      operation_id: "op-cit",
      reason,
      status_code: statusCode,
    });
  }

  // Verifies: WEB-CIT-02, WEB-CIT-03, WEB-CIT-11, WEB-CIT-14
  it("lists one server page of a gateway's CI trusts and keeps every subject key", async () => {
    const request = vi.fn(() =>
      Promise.resolve({
        items: [
          {
            ci_provider_id: "prov-1",
            created_at: "2026-12-01T00:00:00Z",
            gateway_id: "gw'1",
            id: "cit-1",
            name: "acme-app-ci",
            repository_id: "",
            repository_registration: "repository_not_verified",
            registered_repository_id: "R1",
            role: "openshell-user",
            status: {
              exchange_endpoint: "https://broker.example/exchange",
              workflow_hint: "uses: hypershell/login@v1",
              workspace: "ci",
            },
            subject: {
              environment: "production",
              events: ["push", "workflow_dispatch"],
              future_key: "kept",
              ref_protected: true,
              repository: "acme/app",
            },
            updated_at: "2026-12-01T00:00:00Z",
          },
        ],
        kind: "CITrustList",
        page: 2,
        size: 20,
        total: 21,
      }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    const page = await adapter.listCiTrusts?.(
      "gw'1",
      { page: 2, size: 20 },
      context,
    );

    expect(request).toHaveBeenCalledWith(
      "GET",
      `/api/hypershell/ext/ci_trusts?${new URLSearchParams({
        orderBy: "name asc",
        page: "2",
        search: "gateway_id = 'gw''1'",
        size: "20",
      }).toString()}`,
      { signal: undefined },
    );
    expect(page?.total).toBe(21);
    const trust = page?.items[0];
    expect(trust?.repositoryId).toBeUndefined();
    expect(trust?.registeredRepositoryId).toBe("R1");
    expect(trust?.repositoryRegistration).toBe("repository_not_verified");
    expect(trust?.status).toEqual({
      exchangeEndpoint: "https://broker.example/exchange",
      workflowHint: "uses: hypershell/login@v1",
      workspace: "ci",
    });
    expect(trust?.subject).toEqual([
      { key: "environment", value: "production" },
      { key: "events", value: ["push", "workflow_dispatch"] },
      { key: "future_key", value: "kept" },
      { key: "ref_protected", value: true },
      { key: "repository", value: "acme/app" },
    ]);
  });

  // Verifies: WEB-CIT-07, WEB-CIT-08
  it("reads the CI trust options of a gateway", async () => {
    const request = vi.fn(() =>
      Promise.resolve({
        allowed_roles: ["openshell-user", "openshell-admin"],
        broker_available: true,
        can_manage: true,
        gateway_id: "gw-1",
        providers: [
          {
            forge: "github",
            id: "prov-1",
            name: "github-actions",
            ready: true,
          },
          { forge: "svn", id: "prov-2", name: "odd", ready: false },
        ],
        providers_total: 2,
      }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    const options = await adapter.getCiTrustOptions?.("gw-1", context);

    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/ext/ci_trusts/options?gateway_id=gw-1",
      { signal: undefined },
    );
    expect(options).toEqual({
      allowedRoles: ["openshell-user", "openshell-admin"],
      brokerAvailable: true,
      canManage: true,
      gatewayId: "gw-1",
      providers: [
        { forge: "github", id: "prov-1", name: "github-actions", ready: true },
        { id: "prov-2", name: "odd", ready: false },
      ],
      providersTotal: 2,
    });
  });

  // Verifies: WEB-CIT-08, WEB-CIT-09
  it("creates a CI trust with a snake_case body and no empty name", async () => {
    const request = vi.fn(() =>
      Promise.resolve({
        ci_provider_id: "prov-1",
        gateway_id: "gw-1",
        id: "cit-2",
        name: "derived",
        role: "openshell-user",
        status: {},
        subject: { events: ["push"], repository: "acme/app" },
      }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    const trust = await adapter.createCiTrust?.(
      {
        ciProviderId: "prov-1",
        gatewayId: "gw-1",
        role: "openshell-user",
        subject: { events: ["push"], repository: "acme/app" },
      },
      context,
    );

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/api/hypershell/ext/ci_trusts",
      {
        body: {
          ci_provider_id: "prov-1",
          gateway_id: "gw-1",
          role: "openshell-user",
          subject: { events: ["push"], repository: "acme/app" },
        },
        signal: undefined,
      },
    );
    expect(trust?.name).toBe("derived");
    expect(trust?.status).toEqual({});
  });

  // Verifies: WEB-CIT-08
  it.each([
    [400, "invalid", "event_not_allowed: subject.events: pull_request_target"],
    [403, "denied", "refused"],
    [409, "conflict", "refused"],
    [503, "unavailable", "refused"],
  ] as const)(
    "maps a %s create refusal to %s",
    async (statusCode, kind, reason) => {
      const adapter = createGatewayControlPlaneAdapter(
        gatewayApiFactory,
        () => ({
          request: () => Promise.reject(sdkError(statusCode, reason)),
        }),
      );

      const failure: unknown = await adapter
        .createCiTrust?.(
          {
            ciProviderId: "prov-1",
            gatewayId: "gw-1",
            role: "openshell-user",
            subject: { repository: "acme/app" },
          },
          context,
        )
        .catch((error: unknown) => error);

      expect(failure).toBeInstanceOf(GatewayOperationError);
      expect(failure).toMatchObject({ kind, operationId: "op-cit" });
      if (statusCode === 400) {
        expect(failure).toMatchObject({ detail: reason });
      }
    },
  );

  // Verifies: WEB-CIT-10
  it("deletes a CI trust and maps a missing trust to not-found", async () => {
    const request = vi.fn(() => Promise.resolve(undefined));
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    await adapter.deleteCiTrust?.("cit/1", context);

    expect(request).toHaveBeenCalledWith(
      "DELETE",
      "/api/hypershell/ext/ci_trusts/cit%2F1",
      { signal: undefined },
    );

    const missing = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request: () => Promise.reject(sdkError(404)),
    }));
    await expect(
      missing.deleteCiTrust?.("cit-1", context),
    ).rejects.toMatchObject({ kind: "not-found" });
  });

  // Verifies: WEB-CIT-06, WEB-UIEX-10
  it("maps the source path and commit of a repository-managed CI trust", async () => {
    const sha = "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e";
    const trust = (source: Record<string, unknown>) => ({
      ci_provider_id: "prov-1",
      created_at: "2026-12-01T00:00:00Z",
      gateway_id: "gw-1",
      id: "cit-1",
      name: "acme-app-ci",
      repository_id: "R1",
      role: "openshell-user",
      status: {},
      subject: { repository: "acme/app" },
      updated_at: "2026-12-01T00:00:00Z",
      ...source,
    });
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request: () =>
        Promise.resolve({
          items: [
            trust({
              source_commit_sha: sha,
              source_path: ".hypershell/ci/acme-app-ci.yaml",
            }),
            trust({ source_commit_sha: null, source_path: null }),
          ],
          page: 1,
          size: 20,
          total: 2,
        }),
    }));

    const page = await adapter.listCiTrusts?.(
      "gw-1",
      { page: 1, size: 20 },
      context,
    );

    expect(page?.items[0]).toMatchObject({
      repositoryId: "R1",
      sourceCommitSha: sha,
      sourcePath: ".hypershell/ci/acme-app-ci.yaml",
    });
    expect(page?.items[1]?.sourcePath).toBeUndefined();
    expect(page?.items[1]?.sourceCommitSha).toBeUndefined();
  });

  // Verifies: WEB-UIEX-10
  it("reads only the link fields of a Repository by ID", async () => {
    const controller = new AbortController();
    const request = vi.fn(() =>
      Promise.resolve({
        challenge: "hsrc_not_mapped",
        forge_default_branch: "main",
        forge_full_name: "openshift-online/hypershell",
        id: "R1",
        import_path: null,
        import_source: "verified_commit",
        owners: ["maint-1"],
        provider: "github",
        url: "https://github.com/openshift-online/hypershell",
        verified_commit_sha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      }),
    );
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request,
    }));

    const linkContext = await adapter.getRepositoryLinkContext?.("R/1", {
      ...context,
      signal: controller.signal,
    });

    expect(request).toHaveBeenCalledWith(
      "GET",
      "/api/hypershell/ext/repositories/R%2F1",
      { signal: controller.signal },
    );
    expect(linkContext).toStrictEqual({
      forgeDefaultBranch: "main",
      forgeFullName: "openshift-online/hypershell",
      importPath: "",
      importSource: "verified_commit",
      provider: "github",
      url: "https://github.com/openshift-online/hypershell",
      verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
    });
  });

  // Verifies: WEB-UIEX-10
  it.each([
    [403, "denied"],
    [404, "not-found"],
    [503, "unavailable"],
  ] as const)("maps a %s Repository read to %s", async (statusCode, kind) => {
    const adapter = createGatewayControlPlaneAdapter(gatewayApiFactory, () => ({
      request: () => Promise.reject(sdkError(statusCode)),
    }));

    const failure: unknown = await adapter
      .getRepositoryLinkContext?.("R1", context)
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(GatewayOperationError);
    expect(failure).toMatchObject({ kind });
  });

  it("omits the CI trust operations without a policy transport", () => {
    expect("listCiTrusts" in controlPlane).toBe(false);
    expect("createCiTrust" in controlPlane).toBe(false);
    expect("getRepositoryLinkContext" in controlPlane).toBe(false);
  });
});
