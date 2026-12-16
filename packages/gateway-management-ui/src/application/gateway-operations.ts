import type {
  GatewayAction,
  GatewayProbe,
  GatewayProbeOutcome,
  GatewayProbePublisher,
} from "./gateway-probes";
import {
  GatewayOperationError,
  type GatewayControlPlane,
  type GatewayInvocationContext,
  type GatewayOperations,
  type GatewayWorkflowRuntime,
} from "./gateway-types";

export interface GatewayOperationDependencies {
  controlPlane: GatewayControlPlane;
  probes: GatewayProbePublisher;
  runtime: GatewayWorkflowRuntime;
}

function isCancelled(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "AbortError"
  );
}

function failureKind(error: unknown) {
  if (isCancelled(error)) {
    return "cancelled" as const;
  }
  return error instanceof GatewayOperationError ? error.kind : "unknown";
}

function failureOutcome(error: unknown): GatewayProbeOutcome {
  const kind = failureKind(error);
  if (kind === "cancelled") {
    return "cancelled";
  }
  if (kind === "conflict") {
    return "conflicted";
  }
  if (kind === "denied") {
    return "denied";
  }
  return "failed";
}

function probe(
  action: GatewayAction,
  correlationId: string,
  traceId: string,
  failure: ReturnType<typeof failureKind> | null,
  name: GatewayProbe["name"],
  occurredAt: string,
  outcome: GatewayProbeOutcome,
  operationId?: string,
  parentInvocationId?: string,
): GatewayProbe {
  return Object.freeze({
    context: Object.freeze({
      correlationId,
      traceId,
      ...(operationId === undefined ? {} : { operationId }),
      ...(parentInvocationId === undefined ? {} : { parentInvocationId }),
    }),
    fields: Object.freeze({ action, failureKind: failure, outcome }),
    name,
    occurredAt,
    schemaVersion: 1,
  });
}

function ciTrustsUnavailable(): never {
  throw new GatewayOperationError("unknown", {
    cause: new Error("CI trusts are unavailable"),
  });
}

export function createGatewayOperations({
  controlPlane,
  probes,
  runtime,
}: GatewayOperationDependencies): GatewayOperations {
  async function execute<T>(
    action: GatewayAction,
    signal: AbortSignal | undefined,
    task: (context: GatewayInvocationContext) => Promise<T>,
  ): Promise<T> {
    const correlationId = runtime.createCorrelationId();
    const traceId = runtime.createTraceId();
    const context: GatewayInvocationContext = {
      correlationId,
      ...(signal === undefined ? {} : { signal }),
    };
    probes.publish(
      probe(
        action,
        correlationId,
        traceId,
        null,
        "gateway.workflow.started",
        runtime.now(),
        "started",
      ),
    );
    probes.publish(
      probe(
        action,
        correlationId,
        traceId,
        null,
        "gateway.dependency.attempted",
        runtime.now(),
        "started",
        undefined,
        correlationId,
      ),
    );

    try {
      const result = await task(context);
      probes.publish(
        probe(
          action,
          correlationId,
          traceId,
          null,
          "gateway.dependency.completed",
          runtime.now(),
          "succeeded",
          undefined,
          correlationId,
        ),
      );
      probes.publish(
        probe(
          action,
          correlationId,
          traceId,
          null,
          "gateway.workflow.completed",
          runtime.now(),
          "succeeded",
        ),
      );
      return result;
    } catch (error) {
      const kind = failureKind(error);
      const outcome = failureOutcome(error);
      const operationId =
        error instanceof GatewayOperationError ? error.operationId : undefined;
      probes.publish(
        probe(
          action,
          correlationId,
          traceId,
          kind,
          "gateway.dependency.completed",
          runtime.now(),
          outcome,
          operationId,
          correlationId,
        ),
      );
      probes.publish(
        probe(
          action,
          correlationId,
          traceId,
          kind,
          "gateway.workflow.completed",
          runtime.now(),
          outcome,
          operationId,
        ),
      );
      throw error;
    }
  }

  return {
    changeGatewayAccessRole: (gatewayId, userId, role, signal) =>
      execute("change-access-role", signal, (context) =>
        controlPlane.changeGatewayAccessRole(gatewayId, userId, role, context),
      ),
    createOpenShellGatewayServiceAccount: (gatewayId, input, signal) =>
      execute("create-service-account", signal, (context) =>
        controlPlane.createOpenShellGatewayServiceAccount(
          gatewayId,
          input,
          context,
        ),
      ),
    deleteOpenShellGatewayServiceAccount: (
      gatewayId,
      serviceAccountId,
      signal,
    ) =>
      execute("delete-service-account", signal, (context) =>
        controlPlane.deleteOpenShellGatewayServiceAccount(
          gatewayId,
          serviceAccountId,
          context,
        ),
      ),
    findGatewayPlacements: (search, signal) =>
      execute("find-placements", signal, (context) =>
        controlPlane.findGatewayPlacements(search.trim(), context),
      ),
    getGatewayPlacementAvailability: (selectors, signal) =>
      execute("placement-availability", signal, (context) => {
        if (!controlPlane.getGatewayPlacementAvailability) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("placement availability is unavailable"),
          });
        }
        return controlPlane.getGatewayPlacementAvailability(selectors, context);
      }),
    findGrantablePlatformServiceAccounts: (search, signal) =>
      execute("find-platform-service-accounts", signal, (context) => {
        if (!controlPlane.findGrantablePlatformServiceAccounts) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("platform service accounts are unavailable"),
          });
        }
        return controlPlane.findGrantablePlatformServiceAccounts(
          search.trim(),
          context,
        );
      }),
    getPlatformServiceAccountSubject: (serviceAccountId, signal) =>
      execute("get-platform-service-account-subject", signal, (context) => {
        if (!controlPlane.getPlatformServiceAccountSubject) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("platform service accounts are unavailable"),
          });
        }
        return controlPlane.getPlatformServiceAccountSubject(
          serviceAccountId,
          context,
        );
      }),
    getGatewayPlacement: (clusterId, signal) =>
      execute("get-placement", signal, (context) =>
        controlPlane.getGatewayPlacement(clusterId, context),
      ),
    getGatewayPlacements: (clusterIds, signal) =>
      execute("get-placements", signal, (context) =>
        controlPlane.getGatewayPlacements(clusterIds, context),
      ),
    getGateway: (gatewayId, signal) =>
      execute("get", signal, (context) =>
        controlPlane.getGateway(gatewayId, context),
      ),
    getGatewayEffectivePolicies: (gatewayId, signal) =>
      execute("get-effective-policies", signal, (context) => {
        if (!controlPlane.getGatewayEffectivePolicies) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("effective policies are unavailable"),
          });
        }
        return controlPlane.getGatewayEffectivePolicies(gatewayId, context);
      }),
    listCiTrusts: (gatewayId, request, signal) =>
      execute("list-ci-trusts", signal, (context) =>
        controlPlane.listCiTrusts
          ? controlPlane.listCiTrusts(gatewayId, request, context)
          : ciTrustsUnavailable(),
      ),
    getCiTrustOptions: (gatewayId, signal) =>
      execute("get-ci-trust-options", signal, (context) =>
        controlPlane.getCiTrustOptions
          ? controlPlane.getCiTrustOptions(gatewayId, context)
          : ciTrustsUnavailable(),
      ),
    createCiTrust: (input, signal) =>
      execute("create-ci-trust", signal, (context) =>
        controlPlane.createCiTrust
          ? controlPlane.createCiTrust(input, context)
          : ciTrustsUnavailable(),
      ),
    deleteCiTrust: (ciTrustId, signal) =>
      execute("delete-ci-trust", signal, (context) =>
        controlPlane.deleteCiTrust
          ? controlPlane.deleteCiTrust(ciTrustId, context)
          : ciTrustsUnavailable(),
      ),
    getRepositoryLinkContext: (repositoryId, signal) =>
      execute("get-repository-link-context", signal, (context) => {
        if (!controlPlane.getRepositoryLinkContext) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("repository link context is unavailable"),
          });
        }
        return controlPlane.getRepositoryLinkContext(repositoryId, context);
      }),
    grantGatewayAccess: (gatewayId, input, signal) =>
      execute("grant-access", signal, (context) =>
        controlPlane.grantGatewayAccess(gatewayId, input, context),
      ),
    listGatewayAccess: (gatewayId, request, signal) =>
      execute("list-access", signal, (context) =>
        controlPlane.listGatewayAccess(gatewayId, request, context),
      ),
    lookupGatewayAccessServiceAccount: (gatewayId, clientId, signal) =>
      execute("lookup-access-service-account", signal, (context) => {
        if (!controlPlane.lookupGatewayAccessServiceAccount) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("platform service account lookup is unavailable"),
          });
        }
        return controlPlane.lookupGatewayAccessServiceAccount(
          gatewayId,
          clientId.trim(),
          context,
        );
      }),
    getOpenShellGatewayServiceAccount: (gatewayId, serviceAccountId, signal) =>
      execute("get-service-account", signal, (context) =>
        controlPlane.getOpenShellGatewayServiceAccount(
          gatewayId,
          serviceAccountId,
          context,
        ),
      ),
    listGateways: (request, signal) =>
      execute("list", signal, (context) =>
        controlPlane.listGateways(request, context),
      ),
    listOpenShellGatewayServiceAccounts: (gatewayId, request, signal) =>
      execute("list-service-accounts", signal, (context) =>
        controlPlane.listOpenShellGatewayServiceAccounts(
          gatewayId,
          request,
          context,
        ),
      ),
    provisionGateway: (input, signal) =>
      execute("provision", signal, (context) =>
        controlPlane.provisionGateway(input, context),
      ),
    removeGateway: (gatewayId, signal) =>
      execute("remove", signal, (context) =>
        controlPlane.removeGateway(gatewayId, context),
      ),
    renameGateway: (gatewayId, name, signal) =>
      execute("rename", signal, (context) =>
        controlPlane.renameGateway(gatewayId, name, context),
      ),
    revokeGatewayAccess: (gatewayId, userId, signal) =>
      execute("revoke-access", signal, (context) =>
        controlPlane.revokeGatewayAccess(gatewayId, userId, context),
      ),
    searchGatewayDirectory: (gatewayId, search, signal) =>
      execute("search-directory", signal, (context) =>
        controlPlane.searchGatewayDirectory(gatewayId, search.trim(), context),
      ),
    revokeOpenShellGatewayServiceAccount: (
      gatewayId,
      serviceAccountId,
      signal,
    ) =>
      execute("revoke-service-account", signal, (context) =>
        controlPlane.revokeOpenShellGatewayServiceAccount(
          gatewayId,
          serviceAccountId,
          context,
        ),
      ),
    updateOpenShellGatewayServiceAccountRole: (
      gatewayId,
      serviceAccountId,
      input,
      signal,
    ) =>
      execute("update-service-account-role", signal, (context) =>
        controlPlane.updateOpenShellGatewayServiceAccountRole(
          gatewayId,
          serviceAccountId,
          input,
          context,
        ),
      ),
  };
}
