import {
  freezePlatformServiceAccountProbe,
  type PlatformServiceAccountAction,
  type PlatformServiceAccountLoadedProbe,
  type PlatformServiceAccountOutcome,
  type PlatformServiceAccountProbePublisher,
  type PlatformServiceAccountWorkflowProbe,
} from "./platform-service-account-probes";
import {
  PlatformServiceAccountOperationError,
  type PlatformServiceAccountControlPlane,
  type PlatformServiceAccountFailureKind,
  type PlatformServiceAccountInvocationContext,
  type PlatformServiceAccountOperations,
  type PlatformServiceAccountRuntime,
} from "./platform-service-account-types";

export interface PlatformServiceAccountOperationDependencies {
  controlPlane: PlatformServiceAccountControlPlane;
  probes: PlatformServiceAccountProbePublisher;
  runtime: PlatformServiceAccountRuntime;
}

function isCancelled(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "AbortError"
  );
}

export function platformServiceAccountFailureKind(
  error: unknown,
): PlatformServiceAccountFailureKind {
  if (isCancelled(error)) {
    return "cancelled";
  }
  return error instanceof PlatformServiceAccountOperationError
    ? error.kind
    : "unknown";
}

function failureOutcome(
  kind: PlatformServiceAccountFailureKind,
): PlatformServiceAccountOutcome {
  if (kind === "cancelled" || kind === "conflicted" || kind === "denied") {
    return kind;
  }
  return "failed";
}

interface Invocation {
  emitLoaded(itemCount: number): void;
}

/**
 * Creates the platform service accounts driving port (WEB-PSA-22). Every use
 * case runs through one executor that publishes one started and exactly one
 * terminal workflow fact and a dependency attempt/outcome pair (UIS-OBS-01),
 * with the invocation's correlation id on the outbound request (UIS-OBS-08).
 * Results, including the one-time client secret, never enter a probe.
 */
export function createPlatformServiceAccountOperations(
  dependencies: PlatformServiceAccountOperationDependencies,
): PlatformServiceAccountOperations {
  const { controlPlane, probes, runtime } = dependencies;

  async function execute<T>(
    action: PlatformServiceAccountAction,
    signal: AbortSignal | undefined,
    task: (context: PlatformServiceAccountInvocationContext) => Promise<T>,
    onSuccess?: (result: T, invocation: Invocation) => void,
  ): Promise<T> {
    const correlationId = runtime.createCorrelationId();
    const traceId = runtime.createTraceId();
    const base = { correlationId, traceId };
    const workflow = (
      name: PlatformServiceAccountWorkflowProbe["name"],
      outcome: PlatformServiceAccountOutcome,
      failureKind: PlatformServiceAccountFailureKind | null,
      operationId?: string,
    ) => {
      const dependency =
        name === "platform-service-account.dependency.attempted" ||
        name === "platform-service-account.dependency.completed";
      probes.publish(
        freezePlatformServiceAccountProbe<PlatformServiceAccountWorkflowProbe>(
          name,
          {
            ...base,
            ...(operationId === undefined ? {} : { operationId }),
            ...(dependency ? { parentInvocationId: correlationId } : {}),
          },
          runtime.now(),
          { action, failureKind, outcome },
        ),
      );
    };
    const invocation: Invocation = {
      emitLoaded(itemCount) {
        probes.publish(
          freezePlatformServiceAccountProbe<PlatformServiceAccountLoadedProbe>(
            "platform-service-account.loaded",
            base,
            runtime.now(),
            { action, itemCount },
          ),
        );
      },
    };
    workflow("platform-service-account.workflow.started", "started", null);
    workflow("platform-service-account.dependency.attempted", "started", null);
    try {
      const result = await task({
        correlationId,
        ...(signal === undefined ? {} : { signal }),
      });
      workflow(
        "platform-service-account.dependency.completed",
        "succeeded",
        null,
      );
      onSuccess?.(result, invocation);
      workflow(
        "platform-service-account.workflow.completed",
        "succeeded",
        null,
      );
      return result;
    } catch (error) {
      const kind = platformServiceAccountFailureKind(error);
      const outcome = failureOutcome(kind);
      const operationId =
        error instanceof PlatformServiceAccountOperationError
          ? error.operationId
          : undefined;
      workflow(
        "platform-service-account.dependency.completed",
        outcome,
        kind,
        operationId,
      );
      workflow(
        "platform-service-account.workflow.completed",
        outcome,
        kind,
        operationId,
      );
      throw error;
    }
  }

  const loadedItems = (
    result: { readonly items: readonly unknown[] },
    invocation: Invocation,
  ) => {
    invocation.emitLoaded(result.items.length);
  };
  const loadedList = (result: readonly unknown[], invocation: Invocation) => {
    invocation.emitLoaded(result.length);
  };

  return {
    addPlatformServiceAccountOwner: (accountId, username, signal) =>
      execute("add-owner", signal, (context) =>
        controlPlane.addOwner(accountId, username, context),
      ),
    createPlatformServiceAccount: (input, signal) =>
      execute("create", signal, (context) =>
        controlPlane.createAccount(input, context),
      ),
    deletePlatformServiceAccount: (accountId, signal) =>
      execute("delete", signal, (context) =>
        controlPlane.deleteAccount(accountId, context),
      ),
    disablePlatformServiceAccount: (accountId, signal) =>
      execute("disable", signal, (context) =>
        controlPlane.disableAccount(accountId, context),
      ),
    enablePlatformServiceAccount: (accountId, signal) =>
      execute("enable", signal, (context) =>
        controlPlane.enableAccount(accountId, context),
      ),
    getPlatformServiceAccount: (accountId, signal) =>
      execute(
        "get",
        signal,
        (context) => controlPlane.getAccount(accountId, context),
        (_result, invocation) => {
          invocation.emitLoaded(1);
        },
      ),
    getPlatformServiceAccountRepositoryLinkContext: (repositoryId, signal) =>
      execute("get-repository-link-context", signal, (context) =>
        controlPlane.getRepositoryLinkContext(repositoryId, context),
      ),
    listPlatformServiceAccountGateways: (accountId, request, signal) =>
      execute(
        "list-gateways",
        signal,
        (context) => controlPlane.listGateways(accountId, request, context),
        loadedItems,
      ),
    listPlatformServiceAccountOwners: (accountId, signal) =>
      execute(
        "list-owners",
        signal,
        (context) => controlPlane.listOwners(accountId, context),
        loadedList,
      ),
    listPlatformServiceAccounts: (request, signal) =>
      execute(
        "list",
        signal,
        (context) => controlPlane.listAccounts(request, context),
        loadedItems,
      ),
    regeneratePlatformServiceAccountSecret: (accountId, signal) =>
      execute("regenerate-secret", signal, (context) =>
        controlPlane.regenerateSecret(accountId, context),
      ),
    removePlatformServiceAccountOwner: (accountId, userId, signal) =>
      execute("remove-owner", signal, (context) =>
        controlPlane.removeOwner(accountId, userId, context),
      ),
    searchPlatformServiceAccountOwnerDirectory: (accountId, search, signal) =>
      execute(
        "search-owner-directory",
        signal,
        (context) =>
          controlPlane.searchOwnerDirectory(accountId, search, context),
        loadedList,
      ),
    updatePlatformServiceAccount: (accountId, input, signal) =>
      execute("update", signal, (context) =>
        controlPlane.updateAccount(accountId, input, context),
      ),
  };
}
