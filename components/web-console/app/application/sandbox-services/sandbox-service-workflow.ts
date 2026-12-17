import {
  freezeSandboxServiceProbe,
  type SandboxServiceAction,
  type SandboxServiceFailureKind,
  type SandboxServiceOutcome,
  type SandboxServiceProbe,
  type SandboxServiceProbePublisher,
} from "./sandbox-service-probes";

/** The invocation context that travels to the API request (UIS-OBS-08). */
export interface SandboxServiceInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

/** The bounded classification of a failed API request. */
export interface SandboxServiceFailure {
  kind: SandboxServiceFailureKind;
  operationId?: string;
}

export interface SandboxServiceRuntime {
  createCorrelationId(): string;
  createTraceId(): string;
  now(): string;
}

export interface SandboxServiceWorkflowDependencies {
  /** Driven port: classifies an API failure without exposing its type. */
  classifyFailure: (error: unknown) => SandboxServiceFailure;
  probes: SandboxServiceProbePublisher;
  runtime: SandboxServiceRuntime;
}

/** Driving port: runs one sandbox service use case invocation. */
export interface SandboxServiceWorkflow {
  run<T>(
    action: SandboxServiceAction,
    task: (context: SandboxServiceInvocationContext) => Promise<T>,
    signal?: AbortSignal,
  ): Promise<T>;
}

function isCancelled(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "AbortError"
  );
}

function failureOutcome(
  kind: SandboxServiceFailureKind,
): SandboxServiceOutcome {
  if (kind === "cancelled" || kind === "conflicted" || kind === "denied") {
    return kind;
  }
  return "failed";
}

/**
 * Creates the sandbox services use case executor (UIS-OBS-01). Every
 * invocation publishes one started and exactly one terminal workflow fact
 * and a dependency attempt and outcome pair, with the invocation's
 * correlation ID passed to the API request (UIS-OBS-08) and the API
 * operation ID kept on failure facts. The API error propagates unchanged, so
 * the feature still reads its status and refusal code.
 */
export function createSandboxServiceWorkflow({
  classifyFailure,
  probes,
  runtime,
}: SandboxServiceWorkflowDependencies): SandboxServiceWorkflow {
  return {
    async run<T>(
      action: SandboxServiceAction,
      task: (context: SandboxServiceInvocationContext) => Promise<T>,
      signal?: AbortSignal,
    ): Promise<T> {
      const correlationId = runtime.createCorrelationId();
      const traceId = runtime.createTraceId();
      const publish = (
        name: SandboxServiceProbe["name"],
        outcome: SandboxServiceOutcome,
        failureKind: SandboxServiceFailureKind | null,
        operationId?: string,
      ) => {
        const dependency =
          name === "sandbox-service.dependency.attempted" ||
          name === "sandbox-service.dependency.completed";
        probes.publish(
          freezeSandboxServiceProbe(
            name,
            {
              correlationId,
              traceId,
              ...(operationId === undefined ? {} : { operationId }),
              ...(dependency ? { parentInvocationId: correlationId } : {}),
            },
            runtime.now(),
            { action, failureKind, outcome },
          ),
        );
      };
      publish("sandbox-service.workflow.started", "started", null);
      publish("sandbox-service.dependency.attempted", "started", null);
      try {
        const result = await task({
          correlationId,
          ...(signal === undefined ? {} : { signal }),
        });
        publish("sandbox-service.dependency.completed", "succeeded", null);
        publish("sandbox-service.workflow.completed", "succeeded", null);
        return result;
      } catch (error) {
        const failure: SandboxServiceFailure = isCancelled(error)
          ? { kind: "cancelled" }
          : classifyFailure(error);
        const outcome = failureOutcome(failure.kind);
        publish(
          "sandbox-service.dependency.completed",
          outcome,
          failure.kind,
          failure.operationId,
        );
        publish(
          "sandbox-service.workflow.completed",
          outcome,
          failure.kind,
          failure.operationId,
        );
        throw error;
      }
    },
  };
}
