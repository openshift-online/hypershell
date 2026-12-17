import type { PolicyRolloutCondition } from "@openshift-online/hypershell-gateway-management-ui";
import { SDKAPIError } from "@openshift-online/hypershell-sdk";

import {
  PlatformPolicyOperationError,
  platformPolicyGatewaySearchMaxLength,
  type PlatformPolicy,
  type PlatformPolicyControlPlane,
  type PlatformPolicyDiagnostic,
  type PlatformPolicyDraft,
  type PlatformPolicyEnforcementImpact,
  type PlatformPolicyEvaluation,
  type PlatformPolicyFailureKind,
  type PlatformPolicyFinding,
  type PlatformPolicyGatewaysRequest,
  type PlatformPolicyGatewayStatus,
  type PlatformPolicyImpactGateway,
  type PlatformPolicyInvocationContext,
  type PlatformPolicySettings,
  type PlatformPolicyTarget,
  type PlatformPolicyTestRequest,
  type PlatformPolicyUpdate,
} from "../../application/platform-policies/platform-policy-types";
import {
  asArray,
  asBoolean,
  asNumber,
  asOptionalString,
  asRecord,
  asString,
  toFinding,
  toFindingCounts,
  toFleetDefaults,
  toPolicyMode,
  toRenderedRules,
  toRolloutCondition,
} from "./policy-mapping";
import type { PolicyTransportFactory } from "./policy-transport";

/*
 * API adapter for the platform policy admin panel (WEB-PADM-10). It maps the
 * policy endpoints to application-owned types and maps transport failures to
 * typed operation errors: 403 to denied (never retried), 409 to conflicted,
 * 400 to invalid with the server's validation reason.
 */

const policiesPath = "/api/hypershell/ext/platform_gateway_policies";
const settingsPath = "/api/hypershell/ext/platform_policy_settings";
/** Declared page size of the policy list reads (UIS-PERF-02 rule 2). */
const listPageSize = 100;

export function platformPolicyFailureKindForStatus(
  statusCode: number,
): PlatformPolicyFailureKind {
  if (statusCode === 400 || statusCode === 422) {
    return "invalid";
  }
  if (statusCode === 401 || statusCode === 403) {
    return "denied";
  }
  if (statusCode === 404) {
    return "not-found";
  }
  if (statusCode === 409) {
    return "conflicted";
  }
  if (statusCode === 408 || statusCode === 429 || statusCode >= 500) {
    return "unavailable";
  }
  return "unknown";
}

async function mapFailure<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError) {
      const kind = platformPolicyFailureKindForStatus(error.statusCode);
      throw new PlatformPolicyOperationError(kind, {
        cause: error,
        operationId: error.operationId || undefined,
        ...(kind === "invalid" && error.reason ? { reason: error.reason } : {}),
      });
    }
    throw error;
  }
}

function toTarget(value: unknown): PlatformPolicyTarget {
  const record = asRecord(value);
  const gatewayIds = asArray(record.gateway_ids).map(asString).filter(Boolean);
  return {
    all:
      record.all === true || (record.all === undefined && !gatewayIds.length),
    exclude: asArray(record.exclude).map(asString).filter(Boolean),
    gatewayIds,
  };
}

export function toGatewayStatus(value: unknown): PlatformPolicyGatewayStatus {
  const record = asRecord(value);
  const appliedRevision = asOptionalString(record.applied_revision);
  const gatewayName = asOptionalString(record.gateway_name);
  const message = asOptionalString(record.message);
  const revision = asOptionalString(record.revision);
  return {
    ...(appliedRevision ? { appliedRevision } : {}),
    condition: toRolloutCondition(record.condition),
    effectiveMode: toPolicyMode(record.effective_mode),
    gatewayId: asString(record.gateway_id),
    ...(gatewayName ? { gatewayName } : {}),
    ...(message ? { message } : {}),
    nonCompliantSandboxCount: asNumber(record.non_compliant_sandbox_count),
    ...(revision ? { revision } : {}),
    wouldReject24h: asNumber(record.would_reject_24h),
  };
}

function toImpactGateway(value: unknown): PlatformPolicyImpactGateway {
  const record = asRecord(value);
  const gatewayName = asOptionalString(record.gateway_name);
  const message = asOptionalString(record.message);
  return {
    condition: toRolloutCondition(record.condition),
    gatewayId: asString(record.gateway_id),
    ...(gatewayName ? { gatewayName } : {}),
    ...(message ? { message } : {}),
    wouldReject24h: asNumber(record.would_reject_24h),
  };
}

export function toPlatformPolicyEnforcementImpact(
  value: unknown,
): PlatformPolicyEnforcementImpact {
  const record = asRecord(value);
  return {
    affectedGateways: asNumber(record.affected_gateways),
    gateways: asNumber(record.gateways),
    pendingGateways: asNumber(record.pending_gateways),
    // The contract caps top_gateways at 10; the slice keeps the view bounded
    // even when a server returns more.
    topGateways: asArray(record.top_gateways).slice(0, 10).map(toImpactGateway),
    unsupportedGateways: asNumber(record.unsupported_gateways),
    wouldAddDefaults24h: asNumber(record.would_add_defaults_24h),
    wouldReject24h: asNumber(record.would_reject_24h),
  };
}

function toPlatformPolicyFinding(value: unknown): PlatformPolicyFinding {
  const gatewayName = asOptionalString(asRecord(value).gateway_name);
  return { ...toFinding(value), ...(gatewayName ? { gatewayName } : {}) };
}

export function toPlatformPolicy(value: unknown): PlatformPolicy {
  const record = asRecord(value);
  const status = asRecord(record.status);
  const rollout = asRecord(status.rollout);
  const createdAt = asOptionalString(record.created_at);
  const description = asOptionalString(record.description);
  const documentationUrl = asOptionalString(record.documentation_url);
  const updatedAt = asOptionalString(record.updated_at);
  return {
    builtIn: asBoolean(record.built_in),
    cedar: asString(record.cedar),
    ...(createdAt ? { createdAt } : {}),
    ...(description ? { description } : {}),
    ...(documentationUrl ? { documentationUrl } : {}),
    effectiveMode: toPolicyMode(record.effective_mode),
    enforcementMode: toPolicyMode(record.enforcement_mode),
    findingsLast24h: toFindingCounts(status.findings_last_24h),
    id: asString(record.id),
    name: asString(record.name),
    rendered: toRenderedRules(record.rendered),
    rollout: {
      applied: asNumber(rollout.applied),
      pending: asNumber(rollout.pending),
      total: asNumber(rollout.total),
      unsupported: asNumber(rollout.unsupported),
    },
    target: toTarget(record.target),
    ...(updatedAt ? { updatedAt } : {}),
    userMessage: asString(record.user_message),
  };
}

export function toPlatformPolicySettings(
  value: unknown,
): PlatformPolicySettings {
  const record = asRecord(value);
  const updatedAt = asOptionalString(record.updated_at);
  const updatedBy = asOptionalString(record.updated_by);
  return {
    defaults: toFleetDefaults(record.defaults),
    mode: toPolicyMode(record.mode),
    schemaVersion: asString(record.schema_version),
    ...(updatedAt ? { updatedAt } : {}),
    ...(updatedBy ? { updatedBy } : {}),
  };
}

function toDiagnostic(value: unknown): PlatformPolicyDiagnostic {
  const record = asRecord(value);
  const suggestion = asOptionalString(record.suggestion);
  return {
    line: asNumber(record.line),
    message: asString(record.message),
    statement: asNumber(record.statement),
    ...(suggestion ? { suggestion } : {}),
  };
}

export function toPlatformPolicyEvaluation(
  value: unknown,
): PlatformPolicyEvaluation {
  const record = asRecord(value);
  return {
    defaults: toFleetDefaults(record.defaults),
    denialText: asString(record.denial_text),
    diagnostics: asArray(record.diagnostics).map(toDiagnostic),
    forbidsDefaults: asBoolean(record.forbids_defaults),
    rejectingStatements: asArray(record.rejecting_statements).map(asNumber),
    rendered: toRenderedRules(record.rendered),
    requestAllowed: asBoolean(record.sample_allowed),
    valid: asBoolean(record.valid),
  };
}

function targetBody(target: PlatformPolicyTarget) {
  return target.all
    ? { all: true, exclude: [...target.exclude] }
    : { all: false, exclude: [], gateway_ids: [...target.gatewayIds] };
}

function draftBody(draft: Partial<PlatformPolicyDraft>) {
  return {
    ...(draft.cedar === undefined ? {} : { cedar: draft.cedar }),
    ...(draft.description === undefined
      ? {}
      : { description: draft.description }),
    ...(draft.documentationUrl === undefined
      ? {}
      : { documentation_url: draft.documentationUrl }),
    ...(draft.target === undefined ? {} : { target: targetBody(draft.target) }),
    ...(draft.userMessage === undefined
      ? {}
      : { user_message: draft.userMessage }),
  };
}

function testRequestBody(request: PlatformPolicyTestRequest) {
  const quantity = (value: string | undefined) =>
    value === undefined || value.trim() === "" ? undefined : value.trim();
  const body: Record<string, unknown> = {};
  const assign = (key: string, value: unknown) => {
    if (value !== undefined) {
      body[key] = value;
    }
  };
  assign("cpu_request", quantity(request.cpuRequest));
  assign("cpu_limit", quantity(request.cpuLimit));
  assign("memory_request", quantity(request.memoryRequest));
  assign("memory_limit", quantity(request.memoryLimit));
  assign("gpu_count", request.gpuCount);
  assign("image", quantity(request.image));
  assign("sandbox_name", quantity(request.sandboxName));
  if (request.roles?.length) {
    body.roles = [...request.roles];
  }
  return body;
}

/** Longest gateway search text the adapter sends (UIS-PERF-02 rule 1). */
export const policyGatewaySearchMaxLength =
  platformPolicyGatewaySearchMaxLength;

const conditionSearchValue = {
  applied: "Applied",
  pending: "Pending",
  unsupported: "Unsupported",
} as const satisfies Record<PolicyRolloutCondition, string>;

function escapeIlikeLiteral(value: string): string {
  // Quote doubling first, then backslashes, so the escapes added for SQL
  // wildcards remain single escapes.
  return value
    .replaceAll("'", "''")
    .replaceAll("\\", "\\\\")
    .replaceAll("%", "\\%")
    .replaceAll("_", "\\_");
}

/**
 * The TSL search of one gateways sub-collection page (PLAT-PGP-23): gateway
 * name or id text, combined with the condition filter.
 */
export function policyGatewaysSearch(
  request: Pick<PlatformPolicyGatewaysRequest, "condition" | "search">,
): string | undefined {
  const clauses: string[] = [];
  const text = (request.search ?? "")
    .trim()
    .slice(0, policyGatewaySearchMaxLength);
  if (text) {
    const literal = escapeIlikeLiteral(text);
    clauses.push(
      `(gateway_name ilike '%${literal}%' or gateway_id ilike '%${literal}%')`,
    );
  }
  if (request.condition) {
    clauses.push(`condition = '${conditionSearchValue[request.condition]}'`);
  }
  return clauses.length ? clauses.join(" and ") : undefined;
}

export function createPlatformPolicyControlPlaneAdapter(
  transportFactory: PolicyTransportFactory,
): PlatformPolicyControlPlane {
  const transport = (context: PlatformPolicyInvocationContext) =>
    transportFactory(context.correlationId);

  const readImpact = (path: string, context: PlatformPolicyInvocationContext) =>
    mapFailure(async () =>
      toPlatformPolicyEnforcementImpact(
        await transport(context).request("GET", path, {
          signal: context.signal,
        }),
      ),
    );

  return {
    createPolicy: (draft, context) =>
      mapFailure(async () =>
        toPlatformPolicy(
          await transport(context).request("POST", policiesPath, {
            body: { ...draftBody(draft), name: draft.name },
            signal: context.signal,
          }),
        ),
      ),
    deletePolicy: (policyId, context) =>
      mapFailure(async () => {
        await transport(context).request(
          "DELETE",
          `${policiesPath}/${encodeURIComponent(policyId)}`,
          { signal: context.signal },
        );
      }),
    evaluatePolicy: (input, context) =>
      mapFailure(async () =>
        toPlatformPolicyEvaluation(
          await transport(context).request("POST", `${policiesPath}/evaluate`, {
            body: {
              cedar: input.cedar,
              ...(input.name ? { name: input.name } : {}),
              ...(input.userMessage ? { user_message: input.userMessage } : {}),
              ...(input.documentationUrl
                ? { documentation_url: input.documentationUrl }
                : {}),
              ...(input.request
                ? { sample: testRequestBody(input.request) }
                : {}),
            },
            signal: context.signal,
          }),
        ),
      ),
    getEnforcementImpact: (context) =>
      readImpact(`${policiesPath}/enforcement_impact`, context),
    getPolicy: (policyId, context) =>
      mapFailure(async () =>
        toPlatformPolicy(
          await transport(context).request(
            "GET",
            `${policiesPath}/${encodeURIComponent(policyId)}`,
            { signal: context.signal },
          ),
        ),
      ),
    getPolicyEnforcementImpact: (policyId, context) =>
      readImpact(
        `${policiesPath}/${encodeURIComponent(policyId)}/enforcement_impact`,
        context,
      ),
    getSettings: (context) =>
      mapFailure(async () =>
        toPlatformPolicySettings(
          await transport(context).request("GET", settingsPath, {
            signal: context.signal,
          }),
        ),
      ),
    listFindings: (policyId, request, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          page: String(request.page),
          size: String(request.size),
        });
        if (request.gatewayId) {
          query.set("gateway_id", request.gatewayId);
        }
        if (request.outcome) {
          query.set(
            "outcome",
            request.outcome === "would-reject"
              ? "would_reject"
              : "would_add_defaults",
          );
        }
        query.set("orderBy", `occurred_at ${request.order ?? "desc"}`);
        const record = asRecord(
          await transport(context).request(
            "GET",
            `${policiesPath}/${encodeURIComponent(policyId)}/findings?${query.toString()}`,
            { signal: context.signal },
          ),
        );
        return {
          items: asArray(record.items).map(toPlatformPolicyFinding),
          page: asNumber(record.page) || request.page,
          size: asNumber(record.size) || request.size,
          total: asNumber(record.total),
        };
      }),
    listPolicies: (context) =>
      mapFailure(async () => {
        const policies: PlatformPolicy[] = [];
        for (let page = 1; ; page += 1) {
          const record = asRecord(
            await transport(context).request(
              "GET",
              `${policiesPath}?page=${String(page)}&size=${String(listPageSize)}&orderBy=name%20asc`,
              { signal: context.signal },
            ),
          );
          const items = asArray(record.items).map(toPlatformPolicy);
          policies.push(...items);
          if (items.length === 0 || policies.length >= asNumber(record.total)) {
            break;
          }
        }
        return policies;
      }),
    listPolicyGateways: (policyId, request, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          page: String(request.page),
          size: String(request.size),
        });
        const search = policyGatewaysSearch(request);
        if (search) {
          query.set("search", search);
        }
        query.set(
          "orderBy",
          `${request.sortField ?? "gateway_name"} ${request.direction ?? "asc"}`,
        );
        const record = asRecord(
          await transport(context).request(
            "GET",
            `${policiesPath}/${encodeURIComponent(policyId)}/gateways?${query.toString()}`,
            { signal: context.signal },
          ),
        );
        return {
          items: asArray(record.items).map(toGatewayStatus),
          page: asNumber(record.page) || request.page,
          size: asNumber(record.size) || request.size,
          total: asNumber(record.total),
        };
      }),
    updatePolicy: (policyId, update: PlatformPolicyUpdate, context) =>
      mapFailure(async () =>
        toPlatformPolicy(
          await transport(context).request(
            "PATCH",
            `${policiesPath}/${encodeURIComponent(policyId)}`,
            {
              body: {
                ...draftBody(update),
                ...(update.enforcementMode
                  ? { enforcement_mode: update.enforcementMode }
                  : {}),
              },
              signal: context.signal,
            },
          ),
        ),
      ),
    updateSettings: (mode, context) =>
      mapFailure(async () =>
        toPlatformPolicySettings(
          await transport(context).request("PATCH", settingsPath, {
            body: { mode },
            signal: context.signal,
          }),
        ),
      ),
  };
}
