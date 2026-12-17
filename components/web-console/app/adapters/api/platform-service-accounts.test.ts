import { describe, expect, it, vi } from "vitest";

import {
  PlatformServiceAccountOperationError,
  platformServiceAccountSearchMaxLength,
  type PlatformServiceAccountListRequest,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  createPlatformServiceAccountControlPlaneAdapter,
  platformServiceAccountFailureKindForStatus,
} from "./platform-service-accounts";
import {
  createPolicyTransport,
  PolicyTransportError,
  type PolicyTransport,
} from "./policy-transport";

const base = "/api/hypershell/v1/platform_service_accounts";
const context = { correlationId: "correlation-1" };
const secret = "s3cr3t-value";

const apiOwner = {
  created_at: "2026-11-01T00:00:00Z",
  email: "ada@example.com",
  name: null,
  user_id: "user-2",
  username: "ada",
};

const owner = {
  createdAt: "2026-11-01T00:00:00Z",
  email: "ada@example.com",
  userId: "user-2",
  username: "ada",
};

const apiAccount = {
  client_id: "psa-fleet-bot",
  cost_center: null,
  created_at: "2026-11-01T00:00:00Z",
  created_by_user_id: "user-1",
  description: "Fleet automation",
  disabled_at: null,
  id: "psa-1",
  last_error: null,
  name: "fleet-bot",
  owners: [apiOwner],
  secret_generated_at: "2026-11-01T00:00:00Z",
  status: "ready",
  subject: "service-account-psa-fleet-bot",
  updated_at: "2026-11-02T00:00:00Z",
  user_id: "user-9",
};

const account = {
  clientId: "psa-fleet-bot",
  createdAt: "2026-11-01T00:00:00Z",
  createdByUserId: "user-1",
  description: "Fleet automation",
  federatedCredentials: [],
  id: "psa-1",
  name: "fleet-bot",
  owners: [owner],
  secretGeneratedAt: "2026-11-01T00:00:00Z",
  status: "ready",
  subject: "service-account-psa-fleet-bot",
  updatedAt: "2026-11-02T00:00:00Z",
};

const apiConnection = {
  access_token_lifetime_seconds: 300,
  client_id: "psa-fleet-bot",
  grant_type: "client_credentials",
  issuer: "https://sso.example.com/realms/hypershell",
  management_scope: "hypershell-api",
  token_endpoint:
    "https://sso.example.com/realms/hypershell/protocol/openid-connect/token",
};

const connection = {
  accessTokenLifetimeSeconds: 300,
  clientId: "psa-fleet-bot",
  issuer: "https://sso.example.com/realms/hypershell",
  managementScope: "hypershell-api",
  tokenEndpoint:
    "https://sso.example.com/realms/hypershell/protocol/openid-connect/token",
};

const listRequest: PlatformServiceAccountListRequest = {
  costCenter: "",
  order: "desc",
  page: 1,
  search: "",
  size: 20,
  sort: "created_at",
};

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json" },
    status,
  });
}

function noContent(): Response {
  return new Response(null, { status: 204 });
}

function apiError(
  status: number,
  code: string,
  extra: Record<string, unknown> = {},
): Response {
  return json(status, {
    code,
    kind: "Error",
    operation_id: "op-1",
    reason: `Reason for ${code}`,
    ...extra,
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
  const adapter = createPlatformServiceAccountControlPlaneAdapter(() =>
    createPolicyTransport(fetchImplementation),
  );
  const request = (index = 0) => {
    const [input, init] = fetchImplementation.mock.calls[index] ?? [];
    const body: unknown =
      typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    return {
      body,
      method: init?.method,
      signal: init?.signal,
      url: typeof input === "string" ? input : "",
    };
  };
  return { adapter, fetchImplementation, request };
}

async function failure(
  promise: Promise<unknown>,
): Promise<PlatformServiceAccountOperationError> {
  const error: unknown = await promise.then(
    () => undefined,
    (reason: unknown) => reason,
  );
  expect(error).toBeInstanceOf(PlatformServiceAccountOperationError);
  return error as PlatformServiceAccountOperationError;
}

function query(url: string): URLSearchParams {
  return new URL(url, "https://console.example.com").searchParams;
}

function urlBytes(url: string): number {
  return new TextEncoder().encode(url).length;
}

/** Characters with the longest percent-encoding per UTF-16 code unit. */
const longestEncodedText = "\u{20AC}".repeat(3000);

function path(url: string): string {
  return new URL(url, "https://console.example.com").pathname;
}

describe("platform service account API adapter", () => {
  // Verifies: WEB-PSA-22
  it("maps status codes to typed failure kinds", () => {
    expect(platformServiceAccountFailureKindForStatus(400)).toBe("invalid");
    expect(platformServiceAccountFailureKindForStatus(422)).toBe("invalid");
    expect(platformServiceAccountFailureKindForStatus(401)).toBe("denied");
    expect(platformServiceAccountFailureKindForStatus(403)).toBe("denied");
    expect(platformServiceAccountFailureKindForStatus(404)).toBe("not-found");
    expect(platformServiceAccountFailureKindForStatus(409)).toBe("conflicted");
    expect(platformServiceAccountFailureKindForStatus(408)).toBe("unavailable");
    expect(platformServiceAccountFailureKindForStatus(429)).toBe("unavailable");
    expect(platformServiceAccountFailureKindForStatus(503)).toBe("unavailable");
    expect(platformServiceAccountFailureKindForStatus(418)).toBe("unknown");
  });

  describe("listAccounts", () => {
    // Verifies: WEB-PSA-21
    it("sends paging and sort and omits empty filters", async () => {
      const { adapter, request } = setup(
        json(200, { items: [apiAccount], page: 1, size: 20, total: 1 }),
      );

      const page = await adapter.listAccounts(listRequest, context);

      expect(request().method).toBe("GET");
      expect(request().url).toBe(
        `${base}?order=desc&page=1&size=20&sort=created_at`,
      );
      expect(page).toStrictEqual({
        items: [account],
        page: 1,
        size: 20,
        total: 1,
      });
    });

    // Verifies: WEB-PSA-02.01
    it("sends the search text as a literal with the filters", async () => {
      const { adapter, request } = setup(json(200, { items: [], total: 0 }));
      const controller = new AbortController();

      const page = await adapter.listAccounts(
        {
          costCenter: "cc-1042",
          order: "asc",
          page: 2,
          search: "fleet bot%_'&size=1",
          size: 50,
          sort: "name",
          status: "disabled",
        },
        { ...context, signal: controller.signal },
      );

      const params = query(request().url);
      expect(path(request().url)).toBe(base);
      expect(Object.fromEntries(params)).toEqual({
        cost_center: "cc-1042",
        order: "asc",
        page: "2",
        search: "fleet bot%_'&size=1",
        size: "50",
        sort: "name",
        status: "disabled",
      });
      expect(request().signal).toBe(controller.signal);
      expect(page).toEqual({ items: [], page: 2, size: 50, total: 0 });
    });

    // Verifies: WEB-PSA-24, UIS-PERF-02
    it("bounds search and cost center so the URL stays under 2 KiB", async () => {
      const { adapter, request } = setup(json(200, { items: [], total: 0 }));

      await adapter.listAccounts(
        {
          ...listRequest,
          costCenter: longestEncodedText,
          page: 999_999_999,
          search: longestEncodedText,
          size: 100,
          status: "provisioning",
        },
        context,
      );

      const params = query(request().url);
      expect(params.get("search")).toBe(
        longestEncodedText.slice(0, platformServiceAccountSearchMaxLength),
      );
      expect(params.get("cost_center")).toBe(longestEncodedText.slice(0, 64));
      expect(urlBytes(request().url)).toBeLessThan(2048);
    });

    it("maps a partial account defensively", async () => {
      const { adapter } = setup(
        json(200, {
          items: [
            {
              cost_center: "cc-1042",
              disabled_at: "2026-11-03T00:00:00Z",
              id: "psa-2",
              status: "brand-new",
            },
          ],
          page: 1,
          size: 20,
          total: 1,
        }),
      );

      const page = await adapter.listAccounts(listRequest, context);

      expect(page.items[0]).toStrictEqual({
        clientId: "",
        costCenter: "cc-1042",
        createdAt: "",
        createdByUserId: "",
        disabledAt: "2026-11-03T00:00:00Z",
        federatedCredentials: [],
        id: "psa-2",
        name: "",
        owners: [],
        status: "brand-new",
        subject: "",
        updatedAt: "",
      });
    });

    it("maps a 400 to invalid with the API message", async () => {
      const { adapter } = setup(apiError(400, "invalid_query"));

      const error = await failure(adapter.listAccounts(listRequest, context));

      expect(error).toMatchObject({
        code: "invalid_query",
        kind: "invalid",
        noResponse: false,
        operationId: "op-1",
        reason: "Reason for invalid_query",
        statusCode: 400,
      });
    });
  });

  describe("getAccount", () => {
    it("maps the account with its connection details", async () => {
      const { adapter, request } = setup(
        json(200, { ...apiAccount, connection: apiConnection }),
      );

      const detail = await adapter.getAccount("psa/1 x", context);

      expect(request().url).toBe(`${base}/psa%2F1%20x`);
      expect(detail).toStrictEqual({ ...account, connection });
    });

    it("keeps an absent connection as an empty value", async () => {
      const { adapter } = setup(json(200, apiAccount));

      const detail = await adapter.getAccount("psa-1", context);

      expect(detail.connection).toStrictEqual({});
    });

    it("maps a 404 to not-found", async () => {
      const { adapter } = setup(apiError(404, "not_found"));

      const error = await failure(adapter.getAccount("psa-1", context));

      expect(error).toMatchObject({
        code: "not_found",
        kind: "not-found",
        statusCode: 404,
      });
      expect(error.reason).toBeUndefined();
    });
  });

  describe("createAccount", () => {
    // Verifies: WEB-PSA-11
    it("posts the entries and returns the one-time credential", async () => {
      const { adapter, request } = setup(
        json(201, {
          ...apiAccount,
          credential: { ...apiConnection, client_secret: secret },
        }),
      );

      const result = await adapter.createAccount(
        { costCenter: "cc-1042", description: "", name: "fleet-bot" },
        context,
      );

      expect(request().method).toBe("POST");
      expect(request().url).toBe(base);
      expect(request().body).toEqual({
        cost_center: "cc-1042",
        name: "fleet-bot",
      });
      expect(result.account).toStrictEqual(account);
      expect(result.credential).toStrictEqual({
        ...connection,
        clientSecret: secret,
      });
    });

    it("rejects a response without a usable credential", async () => {
      const { adapter } = setup(
        json(201, { ...apiAccount, credential: { client_id: "psa-1" } }),
      );

      const error = await failure(
        adapter.createAccount({ name: "fleet-bot" }, context),
      );

      expect(error.kind).toBe("unknown");
      expect(JSON.stringify(error)).not.toContain(secret);
    });

    it.each([
      { code: "service_account_name_exists", kind: "conflicted", status: 409 },
      { code: "forbidden", kind: "denied", status: 403 },
      { code: "keycloak_unavailable", kind: "unavailable", status: 503 },
    ])("maps $status $code to $kind", async ({ code, kind, status }) => {
      const { adapter } = setup(apiError(status, code));

      const error = await failure(
        adapter.createAccount({ name: "fleet-bot" }, context),
      );

      expect(error).toMatchObject({
        code,
        kind,
        noResponse: false,
        statusCode: status,
      });
      expect(error.reason).toBeUndefined();
      expect(error.soleOwnerRefusal).toBeUndefined();
    });

    it("maps a 400 to invalid with the validation message", async () => {
      const { adapter } = setup(
        json(400, {
          code: "invalid_request",
          reason: "cost_center must match ^[A-Za-z0-9._-]+$",
        }),
      );

      const error = await failure(
        adapter.createAccount({ name: "fleet-bot" }, context),
      );

      expect(error).toMatchObject({
        kind: "invalid",
        reason: "cost_center must match ^[A-Za-z0-9._-]+$",
        statusCode: 400,
      });
      expect(error.operationId).toBeUndefined();
    });

    // Verifies: WEB-PSA-08
    it("maps a network failure to an unknown outcome without a response", async () => {
      const network = new TypeError("Failed to fetch");
      const { adapter } = setup(network);

      const error = await failure(
        adapter.createAccount({ name: "fleet-bot" }, context),
      );

      expect(error).toMatchObject({
        cause: network,
        kind: "unavailable",
        noResponse: true,
      });
      expect(error.statusCode).toBeUndefined();
    });

    it("maps a timeout to an unknown outcome without a response", async () => {
      const timeout = Object.assign(new Error("timed out"), {
        name: "TimeoutError",
      });
      const { adapter } = setup(timeout);

      const error = await failure(
        adapter.createAccount({ name: "fleet-bot" }, context),
      );

      expect(error).toMatchObject({ kind: "unavailable", noResponse: true });
    });

    it("propagates cancellation unchanged", async () => {
      const abort = Object.assign(new Error("aborted"), { name: "AbortError" });
      const { adapter } = setup(abort);

      await expect(
        adapter.createAccount({ name: "fleet-bot" }, context),
      ).rejects.toBe(abort);
    });
  });

  describe("updateAccount", () => {
    // Verifies: WEB-PSA-12
    it("patches only the changed fields and sends a cleared value", async () => {
      const { adapter, request } = setup(
        json(200, { ...apiAccount, description: null, owners: undefined }),
      );

      const updated = await adapter.updateAccount(
        "psa-1",
        { costCenter: "", description: "" },
        context,
      );

      expect(request().method).toBe("PATCH");
      expect(request().url).toBe(`${base}/psa-1`);
      expect(request().body).toEqual({ cost_center: "", description: "" });
      expect(updated.owners).toEqual([]);
      expect("description" in updated).toBe(false);
    });

    it("sends a rename alone", async () => {
      const { adapter, request } = setup(json(200, apiAccount));

      await adapter.updateAccount("psa-1", { name: "fleet-bot-2" }, context);

      expect(request().body).toEqual({ name: "fleet-bot-2" });
    });

    it("maps 409 service_account_name_exists to conflicted", async () => {
      const { adapter } = setup(apiError(409, "service_account_name_exists"));

      const error = await failure(
        adapter.updateAccount("psa-1", { name: "taken" }, context),
      );

      expect(error).toMatchObject({
        code: "service_account_name_exists",
        kind: "conflicted",
      });
    });
  });

  describe("regenerateSecret", () => {
    it("returns the new credential", async () => {
      const { adapter, request } = setup(
        json(200, {
          ...apiAccount,
          credential: { ...apiConnection, client_secret: secret },
        }),
      );

      const result = await adapter.regenerateSecret("psa-1", context);

      expect(request().method).toBe("POST");
      expect(request().url).toBe(`${base}/psa-1/regenerate_secret`);
      expect(request().body).toBeUndefined();
      expect(result.credential.clientSecret).toBe(secret);
      expect(result.account.id).toBe("psa-1");
    });

    it.each([
      { code: "service_account_not_mutable", kind: "conflicted", status: 409 },
      { code: "keycloak_unavailable", kind: "unavailable", status: 503 },
      { code: "forbidden", kind: "denied", status: 403 },
    ])("maps $status $code to $kind", async ({ code, kind, status }) => {
      const { adapter } = setup(apiError(status, code));

      const error = await failure(adapter.regenerateSecret("psa-1", context));

      expect(error).toMatchObject({ code, kind, statusCode: status });
    });
  });

  describe("disableAccount and enableAccount", () => {
    // Verifies: WEB-PSA-14
    it("maps 200 to applied and 202 to accepted", async () => {
      const { adapter, request } = setup(
        json(200, { ...apiAccount, status: "disabled" }),
        json(202, { ...apiAccount, status: "disabled" }),
        json(200, apiAccount),
        json(202, apiAccount),
      );

      const disabled = await adapter.disableAccount("psa-1", context);
      const pendingDisable = await adapter.disableAccount("psa-1", context);
      const enabled = await adapter.enableAccount("psa-1", context);
      const pendingEnable = await adapter.enableAccount("psa-1", context);

      expect(disabled.outcome).toBe("applied");
      expect(disabled.account.status).toBe("disabled");
      expect(pendingDisable.outcome).toBe("accepted");
      expect(enabled.outcome).toBe("applied");
      expect(pendingEnable.outcome).toBe("accepted");
      expect(request(0)).toMatchObject({
        method: "POST",
        url: `${base}/psa-1/disable`,
      });
      expect(request(2)).toMatchObject({
        method: "POST",
        url: `${base}/psa-1/enable`,
      });
    });

    it("maps 409 service_account_not_mutable to conflicted", async () => {
      const { adapter } = setup(
        apiError(409, "service_account_not_mutable"),
        apiError(409, "service_account_not_mutable"),
      );

      const disable = await failure(adapter.disableAccount("psa-1", context));
      const enable = await failure(adapter.enableAccount("psa-1", context));

      expect(disable).toMatchObject({
        code: "service_account_not_mutable",
        kind: "conflicted",
      });
      expect(enable.kind).toBe("conflicted");
    });

    it("fails typed when the transport cannot report the status", async () => {
      const transport: PolicyTransport = {
        request: () => Promise.resolve(apiAccount),
      };
      const adapter = createPlatformServiceAccountControlPlaneAdapter(
        () => transport,
      );

      const error = await failure(adapter.disableAccount("psa-1", context));

      expect(error.kind).toBe("unknown");
    });
  });

  describe("deleteAccount", () => {
    // Verifies: WEB-PSA-15
    it("maps 204 to deleted and 202 to accepted", async () => {
      const { adapter, request } = setup(
        noContent(),
        json(202, { ...apiAccount, status: "deleting" }),
      );

      const deleted = await adapter.deleteAccount("psa-1", context);
      const accepted = await adapter.deleteAccount("psa-1", context);

      expect(deleted).toBe("deleted");
      expect(accepted).toBe("accepted");
      expect(request()).toMatchObject({
        method: "DELETE",
        url: `${base}/psa-1`,
      });
    });

    // Verifies: WEB-PSA-22.01
    it("maps the sole gateway owner refusal to a typed value", async () => {
      const { adapter } = setup(
        apiError(409, "service_account_sole_gateway_owner", {
          gateway_ids: ["gw-ci", "gw-edge"],
          hidden_count: 2,
        }),
      );

      const error = await failure(adapter.deleteAccount("psa-1", context));

      expect(error).toMatchObject({
        code: "service_account_sole_gateway_owner",
        kind: "conflicted",
        operationId: "op-1",
        statusCode: 409,
      });
      expect(error.soleOwnerRefusal).toEqual({
        gatewayIds: ["gw-ci", "gw-edge"],
        hiddenCount: 2,
      });
    });

    it("maps a malformed refusal body to empty values", async () => {
      const { adapter } = setup(
        apiError(409, "service_account_sole_gateway_owner", {
          gateway_ids: null,
          hidden_count: "3",
        }),
      );

      const error = await failure(adapter.deleteAccount("psa-1", context));

      expect(error.soleOwnerRefusal).toEqual({
        gatewayIds: [],
        hiddenCount: 0,
      });
    });

    it("attaches no refusal to another conflict or to a 404", async () => {
      const { adapter } = setup(
        apiError(409, "service_account_not_mutable", { gateway_ids: ["gw"] }),
        apiError(404, "not_found"),
      );

      const conflict = await failure(adapter.deleteAccount("psa-1", context));
      const missing = await failure(adapter.deleteAccount("psa-1", context));

      expect(conflict.soleOwnerRefusal).toBeUndefined();
      expect(missing).toMatchObject({ kind: "not-found", statusCode: 404 });
      expect(missing.soleOwnerRefusal).toBeUndefined();
    });
  });

  describe("listGateways", () => {
    // Verifies: WEB-PSA-20.01, WEB-PSA-20.02
    it("reads one page with the hidden count and the sole owner filter", async () => {
      const { adapter, request } = setup(
        json(200, {
          hidden_count: 2,
          items: [
            { id: "gw-1", name: "gw-ci", role: "owner", sole_owner: true },
            { id: "gw-2", name: "gw-lab", role: "admin", sole_owner: false },
            { id: "gw-3", name: "gw-edge", role: "viewer" },
          ],
          page: 1,
          size: 20,
          total: 3,
        }),
        json(200, { hidden_count: 1, items: [], total: 0 }),
      );

      const page = await adapter.listGateways(
        "psa-1",
        { page: 1, size: 20 },
        context,
      );
      const sole = await adapter.listGateways(
        "psa-1",
        { page: 1, size: 20, soleOwner: true },
        context,
      );

      expect(request(0).url).toBe(`${base}/psa-1/gateways?page=1&size=20`);
      expect(request(1).url).toBe(
        `${base}/psa-1/gateways?page=1&size=20&sole_owner=true`,
      );
      expect(page).toEqual({
        hiddenCount: 2,
        items: [
          { id: "gw-1", name: "gw-ci", role: "owner", soleOwner: true },
          { id: "gw-2", name: "gw-lab", role: "admin", soleOwner: false },
          { id: "gw-3", name: "gw-edge", role: "user", soleOwner: false },
        ],
        page: 1,
        size: 20,
        total: 3,
      });
      expect(sole).toEqual({
        hiddenCount: 1,
        items: [],
        page: 1,
        size: 20,
        total: 0,
      });
    });

    it("maps a 404 to not-found", async () => {
      const { adapter } = setup(apiError(404, "not_found"));

      const error = await failure(
        adapter.listGateways("psa-1", { page: 1, size: 20 }, context),
      );

      expect(error.kind).toBe("not-found");
    });
  });

  describe("owners", () => {
    // Verifies: WEB-PSA-19
    it("lists the owners", async () => {
      const { adapter, request } = setup(
        json(200, {
          items: [
            apiOwner,
            {
              created_at: "2026-11-02T00:00:00Z",
              email: null,
              name: "Grace Hopper",
              user_id: "user-3",
              username: "grace",
            },
          ],
        }),
      );

      const owners = await adapter.listOwners("psa-1", context);

      expect(request()).toMatchObject({
        method: "GET",
        url: `${base}/psa-1/owners`,
      });
      expect(owners).toStrictEqual([
        owner,
        {
          createdAt: "2026-11-02T00:00:00Z",
          name: "Grace Hopper",
          userId: "user-3",
          username: "grace",
        },
      ]);
    });

    it("searches the owner directory with the literal text", async () => {
      const { adapter, request } = setup(
        json(200, {
          items: [
            { email: "ada@example.com", name: "Ada", username: "ada" },
            { email: null, name: null, subject: "s-1", username: "adam" },
          ],
        }),
        json(200, { items: [] }),
      );

      const users = await adapter.searchOwnerDirectory(
        "psa-1",
        "a&b c%",
        context,
      );
      await adapter.searchOwnerDirectory("psa-1", "", context);

      expect(path(request(0).url)).toBe(`${base}/psa-1/owners/directory`);
      expect(query(request(0).url).get("search")).toBe("a&b c%");
      expect(request(1).url).toBe(`${base}/psa-1/owners/directory?search=`);
      expect(users).toStrictEqual([
        { email: "ada@example.com", name: "Ada", username: "ada" },
        { username: "adam" },
      ]);
    });

    // Verifies: WEB-PSA-19, UIS-PERF-02
    it("bounds the owner directory search so the URL stays under 2 KiB", async () => {
      const { adapter, request } = setup(json(200, { items: [] }));

      await adapter.searchOwnerDirectory("psa-1", longestEncodedText, context);

      expect(query(request().url).get("search")).toBe(
        longestEncodedText.slice(0, platformServiceAccountSearchMaxLength),
      );
      expect(urlBytes(request().url)).toBeLessThan(2048);
    });

    it("maps a directory outage to unavailable", async () => {
      const { adapter } = setup(apiError(503, "directory_unavailable"));

      const error = await failure(
        adapter.searchOwnerDirectory("psa-1", "ad", context),
      );

      expect(error).toMatchObject({
        code: "directory_unavailable",
        kind: "unavailable",
      });
    });

    // Verifies: WEB-PSA-21.01
    it("maps 201 to added and 200 to already-owner", async () => {
      const { adapter, request } = setup(
        json(201, apiOwner),
        json(200, apiOwner),
      );

      const added = await adapter.addOwner("psa-1", "ada", context);
      const existing = await adapter.addOwner("psa-1", "ada", context);

      expect(request()).toMatchObject({
        body: { username: "ada" },
        method: "POST",
        url: `${base}/psa-1/owners`,
      });
      expect(added).toStrictEqual({ outcome: "added", owner });
      expect(existing).toStrictEqual({ outcome: "already-owner", owner });
    });

    it.each([
      { code: "invalid_owner", kind: "invalid", status: 400 },
      { code: "forbidden", kind: "denied", status: 403 },
      { code: "user_not_found", kind: "not-found", status: 404 },
      { code: "service_account_owner_limit", kind: "conflicted", status: 409 },
      { code: "directory_unavailable", kind: "unavailable", status: 503 },
    ])(
      "maps an add-owner $status $code to $kind",
      async ({ code, kind, status }) => {
        const { adapter } = setup(apiError(status, code));

        const error = await failure(adapter.addOwner("psa-1", "ada", context));

        expect(error).toMatchObject({ code, kind, statusCode: status });
        expect(error.reason).toBe(
          kind === "invalid" ? `Reason for ${code}` : undefined,
        );
      },
    );

    // Verifies: WEB-PSA-19
    it("removes an owner and maps the last-owner refusal", async () => {
      const { adapter, request } = setup(
        noContent(),
        apiError(409, "service_account_last_owner"),
      );

      await expect(
        adapter.removeOwner("psa-1", "user/2", context),
      ).resolves.toBeUndefined();
      const error = await failure(adapter.removeOwner("psa-1", "u", context));

      expect(request()).toMatchObject({
        method: "DELETE",
        url: `${base}/psa-1/owners/user%2F2`,
      });
      expect(error).toMatchObject({
        code: "service_account_last_owner",
        kind: "conflicted",
      });
    });
  });
});

describe("policy transport", () => {
  it("returns the status with the body and keeps request backward compatible", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(json(202, { id: "psa-1" }))
      .mockResolvedValueOnce(noContent())
      .mockResolvedValueOnce(json(200, { id: "psa-2" }));
    const transport = createPolicyTransport(fetchImplementation);

    const created = await transport.requestWithStatus("POST", "/a", {
      body: { x: 1 },
    });
    const deleted = await transport.requestWithStatus("DELETE", "/b");
    const read = await transport.request("GET", "/c");

    expect(created).toEqual({ body: { id: "psa-1" }, status: 202 });
    expect(deleted).toEqual({ body: undefined, status: 204 });
    expect(read).toEqual({ id: "psa-2" });
    const headers = (index: number) =>
      new Headers(fetchImplementation.mock.calls[index]?.[1]?.headers);
    expect(headers(0).get("content-type")).toBe("application/json");
    expect(headers(1).get("content-type")).toBeNull();
  });

  it("raises the SDK error type with the parsed error body", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(
        apiError(409, "service_account_sole_gateway_owner", {
          gateway_ids: ["gw-1"],
          hidden_count: 0,
        }),
      )
      .mockResolvedValueOnce(new Response("<html>", { status: 502 }));
    const transport = createPolicyTransport(fetchImplementation);

    const conflict: unknown = await transport
      .request("DELETE", "/a")
      .catch((reason: unknown) => reason);
    const gatewayError: unknown = await transport
      .request("GET", "/b")
      .catch((reason: unknown) => reason);

    expect(conflict).toBeInstanceOf(PolicyTransportError);
    expect(conflict).toMatchObject({
      body: { gateway_ids: ["gw-1"], hidden_count: 0 },
      code: "service_account_sole_gateway_owner",
      statusCode: 409,
    });
    expect(gatewayError).toMatchObject({
      body: {},
      code: "unknown_error",
      reason: "HTTP 502",
      statusCode: 502,
    });
  });
});

describe("repository-managed platform service accounts", () => {
  const apiRepositoryAccount = {
    ...apiAccount,
    federated_credentials: [
      {
        name: "fullsend-main",
        provider: "github-actions",
        subject: {
          environment: "production",
          events: ["push", "", "workflow_dispatch"],
          job_kind: "deploy",
          repository: "openshift-online/hypershell",
          workflow_ref: [],
        },
      },
      {
        name: "gl-main",
        provider: "gitlab-ci",
        subject: { project_path: "acme/app", ref_protected: true },
      },
    ],
    repository_id: "repo-1",
    repository_url: "https://github.com/openshift-online/hypershell",
    secret_generated_at: null,
  };

  // Verifies: WEB-PSA-25, WEB-PSA-25.08, WEB-PSA-25.10
  it("maps the repository and the federated credentials", async () => {
    const { adapter } = setup(json(200, apiRepositoryAccount));

    const detail = await adapter.getAccount("psa-1", context);

    expect(detail.repositoryId).toBe("repo-1");
    expect(detail.repositoryUrl).toBe(
      "https://github.com/openshift-online/hypershell",
    );
    expect(detail.federatedCredentials).toStrictEqual([
      {
        name: "fullsend-main",
        provider: "github-actions",
        subject: [
          { key: "environment", value: "production" },
          { key: "events", value: ["push", "workflow_dispatch"] },
          { key: "job_kind", value: "deploy" },
          { key: "repository", value: "openshift-online/hypershell" },
        ],
      },
      {
        name: "gl-main",
        provider: "gitlab-ci",
        subject: [
          { key: "project_path", value: "acme/app" },
          { key: "ref_protected", value: true },
        ],
      },
    ]);
  });

  // Verifies: WEB-PSA-25.04
  it("keeps a repository-managed account without a repository URL", async () => {
    const { adapter } = setup(
      json(200, { ...apiRepositoryAccount, repository_url: null }),
    );

    const detail = await adapter.getAccount("psa-1", context);

    expect(detail.repositoryId).toBe("repo-1");
    expect("repositoryUrl" in detail).toBe(false);
  });

  // Verifies: WEB-PSA-25.06
  it("maps a REST-created account without repository fields", async () => {
    const { adapter } = setup(
      json(200, {
        ...apiAccount,
        federated_credentials: [],
        repository_id: null,
        repository_url: null,
      }),
    );

    const detail = await adapter.getAccount("psa-1", context);

    expect("repositoryId" in detail).toBe(false);
    expect("repositoryUrl" in detail).toBe(false);
    expect(detail.federatedCredentials).toStrictEqual([]);
  });

  // Verifies: WEB-PSA-25, PLAT-DATA-11
  it("maps the source path and the source commit", async () => {
    const { adapter } = setup(
      json(200, {
        ...apiRepositoryAccount,
        source_commit_sha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
        source_path: ".hypershell/platform/fleet-bot.yaml",
      }),
      json(200, {
        ...apiRepositoryAccount,
        source_commit_sha: null,
        source_path: null,
      }),
    );

    const declared = await adapter.getAccount("psa-1", context);
    const undeclared = await adapter.getAccount("psa-1", context);

    expect(declared.sourcePath).toBe(".hypershell/platform/fleet-bot.yaml");
    expect(declared.sourceCommitSha).toBe(
      "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
    );
    expect("sourcePath" in undeclared).toBe(false);
    expect("sourceCommitSha" in undeclared).toBe(false);
  });

  // Verifies: WEB-PSA-25
  it("reads the repository link context with the signal", async () => {
    const controller = new AbortController();
    const { adapter, request } = setup(
      json(200, {
        forge_default_branch: "main",
        forge_full_name: "openshift-online/hypershell",
        id: "repo/1",
        import_path: "",
        import_source: "verified_commit",
        owners: ["ada"],
        provider: "github",
        url: "https://github.com/openshift-online/hypershell",
        verified_commit_sha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      }),
    );

    const linkContext = await adapter.getRepositoryLinkContext("repo/1", {
      ...context,
      signal: controller.signal,
    });

    expect(request().method).toBe("GET");
    expect(request().url).toBe("/api/hypershell/ext/repositories/repo%2F1");
    expect(request().signal).toBe(controller.signal);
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

  // Verifies: WEB-PSA-25
  it.each([
    { kind: "denied", status: 403 },
    { kind: "not-found", status: 404 },
  ])("maps a $status repository read to $kind", async ({ kind, status }) => {
    const { adapter } = setup(apiError(status, "error"));

    const error = await failure(
      adapter.getRepositoryLinkContext("repo-1", context),
    );

    expect(error).toMatchObject({ kind, statusCode: status });
  });

  // Verifies: WEB-PSA-25
  it("never sends federated credentials on create or update", async () => {
    const { adapter, request } = setup(
      json(201, {
        ...apiAccount,
        credential: { ...apiConnection, client_secret: "pss_value" },
      }),
      json(200, apiAccount),
    );

    await adapter.createAccount(
      { costCenter: "", description: "", name: "fleet-bot" },
      context,
    );
    await adapter.updateAccount("psa-1", { description: "x" }, context);

    expect(request(0).body).not.toHaveProperty("federated_credentials");
    expect(request(1).body).toEqual({ description: "x" });
  });

  // Verifies: WEB-PSA-25.05
  it("maps the repository refusals to conflicted with their codes", async () => {
    const { adapter } = setup(
      apiError(409, "service_account_managed_by_repository"),
      apiError(409, "service_account_federation_only"),
    );

    const managed = await failure(
      adapter.updateAccount("psa-1", { name: "other" }, context),
    );
    const federationOnly = await failure(
      adapter.regenerateSecret("psa-1", context),
    );

    expect(managed).toMatchObject({
      code: "service_account_managed_by_repository",
      kind: "conflicted",
    });
    expect(federationOnly).toMatchObject({
      code: "service_account_federation_only",
      kind: "conflicted",
    });
  });
});
