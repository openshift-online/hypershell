import {
  freezeRepositoryRegistrationProbe,
  type RepositoryRegistrationAction,
  type RepositoryRegistrationDeleteRequestedProbe,
  type RepositoryRegistrationLoadedProbe,
  type RepositoryRegistrationOutcome,
  type RepositoryRegistrationProbePublisher,
  type RepositoryRegistrationWorkflowProbe,
} from "./repository-registration-probes";
import {
  repositoryDeleteIncompleteCode,
  repositoryInUseCode,
  RepositoryRegistrationOperationError,
  repositoryRegistrationLookupUrlMaxLength,
  repositoryRegistrationRegisterRefusals,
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
  action: RepositoryRegistrationAction,
  kind: RepositoryRegistrationFailureKind,
): RepositoryRegistrationOutcome {
  if (kind === "cancelled" || kind === "conflicted" || kind === "denied") {
    return kind;
  }
  if (
    kind === "rate-limited" ||
    (action === "register" && kind === "invalid")
  ) {
    return "refused";
  }
  return "failed";
}

/**
 * The typed refusal of a failure (WEB-REPO-09). A register request that the
 * API answered with an error carries its API error code from the bounded
 * list, or `other`; it carries no URL, name, or reason text. A register
 * request with no response or a cancelled one carries none. For the other
 * actions, a `429` carries `rate_limited`, and a delete carries `in_use`
 * (`409` `repository_in_use`), `denied` (`403`), `already_deleted` (`404`),
 * or `delete_incomplete` (`503` `repository_delete_incomplete`). Only the
 * bounded code is read, never the reason text.
 */
export function repositoryRegistrationRefusal(
  action: RepositoryRegistrationAction,
  error: unknown,
): RepositoryRegistrationRefusal | null {
  const kind = repositoryRegistrationFailureKind(error);
  const typed =
    error instanceof RepositoryRegistrationOperationError ? error : undefined;
  if (action === "register") {
    if (typed === undefined || typed.statusCode === undefined) {
      return null;
    }
    const code = typed.code ?? "";
    const refusals: readonly string[] = repositoryRegistrationRegisterRefusals;
    return refusals.includes(code)
      ? (code as RepositoryRegistrationRefusal)
      : "other";
  }
  if (kind === "rate-limited") {
    return "rate_limited";
  }
  if (action !== "delete") {
    return null;
  }
  if (kind === "conflicted" && typed?.code === repositoryInUseCode) {
    return "in_use";
  }
  if (kind === "denied") {
    return "denied";
  }
  if (kind === "not-found") {
    return "already_deleted";
  }
  if (
    kind === "unavailable" &&
    typed?.code === repositoryDeleteIncompleteCode
  ) {
    return "delete_incomplete";
  }
  return null;
}

/**
 * Creates the repository registrations driving port (WEB-REPO-09). Every use
 * case runs through one executor that publishes one started and exactly one
 * terminal workflow fact and a dependency attempt/outcome pair (UIS-OBS-01),
 * with the invocation's correlation ID on the outbound request (UIS-OBS-08).
 * A `429` ends with the outcome `refused` and the refusal `rate_limited`; a
 * refused register request carries its API error code from a bounded list;
 * a delete refusal of WEB-REPO-09 ends with the outcome `refused` and its
 * typed refusal. Results, including the challenge and the pull request, never
 * enter a probe.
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
      refusal: RepositoryRegistrationRefusal | null = null,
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
            refusal,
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
      workflow("repository-registration.workflow.completed", "succeeded", null);
      return result;
    } catch (error) {
      const kind = repositoryRegistrationFailureKind(error);
      const refusal = repositoryRegistrationRefusal(action, error);
      const outcome =
        action === "delete" && refusal !== null
          ? "refused"
          : failureOutcome(action, kind);
      const operationId =
        error instanceof RepositoryRegistrationOperationError
          ? error.operationId
          : undefined;
      workflow(
        "repository-registration.dependency.completed",
        outcome,
        kind,
        operationId,
        refusal,
      );
      workflow(
        "repository-registration.workflow.completed",
        outcome,
        kind,
        operationId,
        refusal,
      );
      throw error;
    }
  }

  return {
    deleteRepositoryRegistration: (repositoryId, signal) =>
      execute("delete", signal, (context) =>
        controlPlane.deleteRepository(repositoryId, context),
      ),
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
    recordRepositoryDeleteRequested: (entryPoint, confirmation) => {
      probes.publish(
        freezeRepositoryRegistrationProbe<RepositoryRegistrationDeleteRequestedProbe>(
          "repository-registration.delete-requested",
          {
            correlationId: runtime.createCorrelationId(),
            traceId: runtime.createTraceId(),
          },
          runtime.now(),
          { confirmation, entryPoint },
        ),
      );
    },
    requestRepositoryVerification: (repositoryId, signal) =>
      execute("request-verification", signal, (context) =>
        controlPlane.requestVerification(repositoryId, context),
      ),
    registerRepository: (request, signal) =>
      execute("register", signal, (context) =>
        controlPlane.createRepository(request, context),
      ),
    findVerifiedRepositoryRegistration: (url, signal) => {
      // No request for a long URL: the request URL stays shorter than 2 KiB
      // (UIS-PERF-02 rule 1), and WEB-REPO-13 links to the filtered list.
      if (url === "" || url.length > repositoryRegistrationLookupUrlMaxLength) {
        return Promise.resolve(null);
      }
      return execute(
        "find-verified",
        signal,
        (context) => controlPlane.findVerifiedRepository(url, context),
        (reference) => (reference === null ? 0 : 1),
      );
    },
  };
}
