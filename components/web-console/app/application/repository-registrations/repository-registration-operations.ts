import {
  freezeRepositoryRegistrationProbe,
  type RepositoryRegistrationAction,
  type RepositoryRegistrationLoadedProbe,
  type RepositoryRegistrationOutcome,
  type RepositoryRegistrationProbePublisher,
  type RepositoryRegistrationWorkflowProbe,
} from "./repository-registration-probes";
import {
  RepositoryRegistrationOperationError,
  type RepositoryRegistrationControlPlane,
  type RepositoryRegistrationFailureKind,
  type RepositoryRegistrationInvocationContext,
  type RepositoryRegistrationOperations,
  type RepositoryRegistrationRefusal,
  type RepositoryRegistrationRuntime,
} from "./repository-registration-types";

export interface RepositoryRegistrationOperationDependencies {
  controlPlane: RepositoryRegistrationControlPlane;
  probes: RepositoryRegistrationProbePublisher;
  runtime: RepositoryRegistrationRuntime;
}

function isCancelled(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "AbortError"
  );
}

export function repositoryRegistrationFailureKind(
  error: unknown,
): RepositoryRegistrationFailureKind {
  if (isCancelled(error)) {
    return "cancelled";
  }
  return error instanceof RepositoryRegistrationOperationError
    ? error.kind
    : "unknown";
}

function failureOutcome(
  kind: RepositoryRegistrationFailureKind,
): RepositoryRegistrationOutcome {
  if (kind === "cancelled" || kind === "conflicted" || kind === "denied") {
    return kind;
  }
  if (kind === "rate-limited") {
    return "refused";
  }
  return "failed";
}

function refusalOf(
  kind: RepositoryRegistrationFailureKind,
): RepositoryRegistrationRefusal | null {
  return kind === "rate-limited" ? "rate_limited" : null;
}

/**
 * Creates the repository registrations driving port (WEB-REPO-09). Every use
 * case runs through one executor that publishes one started and exactly one
 * terminal workflow fact and a dependency attempt/outcome pair (UIS-OBS-01),
 * with the invocation's correlation ID on the outbound request (UIS-OBS-08).
 * A `429` ends with the outcome `refused` and the refusal `rate_limited`.
 * Results, including the challenge and the pull request, never enter a probe.
 */
export function createRepositoryRegistrationOperations(
  dependencies: RepositoryRegistrationOperationDependencies,
): RepositoryRegistrationOperations {
  const { controlPlane, probes, runtime } = dependencies;

  async function execute<T>(
    action: RepositoryRegistrationAction,
    signal: AbortSignal | undefined,
    task: (context: RepositoryRegistrationInvocationContext) => Promise<T>,
    loadedCount?: (result: T) => number,
  ): Promise<T> {
    const correlationId = runtime.createCorrelationId();
    const traceId = runtime.createTraceId();
    const base = { correlationId, traceId };
    const workflow = (
      name: RepositoryRegistrationWorkflowProbe["name"],
      outcome: RepositoryRegistrationOutcome,
      failureKind: RepositoryRegistrationFailureKind | null,
      operationId?: string,
    ) => {
      const dependency =
        name === "repository-registration.dependency.attempted" ||
        name === "repository-registration.dependency.completed";
      probes.publish(
        freezeRepositoryRegistrationProbe<RepositoryRegistrationWorkflowProbe>(
          name,
          {
            ...base,
            ...(operationId === undefined ? {} : { operationId }),
            ...(dependency ? { parentInvocationId: correlationId } : {}),
          },
          runtime.now(),
          {
            action,
            failureKind,
            outcome,
            refusal: failureKind === null ? null : refusalOf(failureKind),
          },
        ),
      );
    };
    workflow("repository-registration.workflow.started", "started", null);
    workflow("repository-registration.dependency.attempted", "started", null);
    try {
      const result = await task({
        correlationId,
        ...(signal === undefined ? {} : { signal }),
      });
      workflow(
        "repository-registration.dependency.completed",
        "succeeded",
        null,
      );
      if (loadedCount !== undefined) {
        probes.publish(
          freezeRepositoryRegistrationProbe<RepositoryRegistrationLoadedProbe>(
            "repository-registration.loaded",
            base,
            runtime.now(),
            { action, itemCount: loadedCount(result) },
          ),
        );
      }
      workflow(
        "repository-registration.workflow.completed",
        "succeeded",
        null,
      );
      return result;
    } catch (error) {
      const kind = repositoryRegistrationFailureKind(error);
      const outcome = failureOutcome(kind);
      const operationId =
        error instanceof RepositoryRegistrationOperationError
          ? error.operationId
          : undefined;
      workflow(
        "repository-registration.dependency.completed",
        outcome,
        kind,
        operationId,
      );
      workflow(
        "repository-registration.workflow.completed",
        outcome,
        kind,
        operationId,
      );
      throw error;
    }
  }

  return {
    getRepositoryRegistration: (repositoryId, signal) =>
      execute(
        "get",
        signal,
        (context) => controlPlane.getRepository(repositoryId, context),
        () => 1,
      ),
    listRepositoryRegistrations: (request, signal) =>
      execute(
        "list",
        signal,
        (context) => controlPlane.listRepositories(request, context),
        (page) => page.items.length,
      ),
    requestRepositoryVerification: (repositoryId, signal) =>
      execute("request-verification", signal, (context) =>
        controlPlane.requestVerification(repositoryId, context),
      ),
  };
}
