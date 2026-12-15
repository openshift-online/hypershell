import type {
  DomainProbe,
  DomainProbePublisher,
} from "@openshift-online/hypershell-domain-probes";

/*
 * Closed, versioned domain facts for a gateway's sandbox services
 * (UIS-OBS-01/02/07). Fields are bounded enums only: no gateway ID, service
 * ID, host, sandbox name, review version, access value, URL, or API reason
 * text enters a probe payload.
 */

/** The action catalog; the probe schema's `action` field takes these values. */
export const sandboxServiceActions = [
  "list",
  "restart",
  "cutover",
  "change-access",
  "set-enabled",
] as const;

export type SandboxServiceAction = (typeof sandboxServiceActions)[number];

export type SandboxServiceFailureKind =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "invalid"
  | "not-found"
  | "unavailable"
  | "unknown";

export type SandboxServiceOutcome =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "failed"
  | "started"
  | "succeeded";

type Context = DomainProbe["context"];

export type SandboxServiceProbe = DomainProbe<
  | "sandbox-service.workflow.started"
  | "sandbox-service.workflow.completed"
  | "sandbox-service.dependency.attempted"
  | "sandbox-service.dependency.completed",
  1,
  {
    readonly action: SandboxServiceAction;
    readonly failureKind: SandboxServiceFailureKind | null;
    readonly outcome: SandboxServiceOutcome;
  }
>;

export type SandboxServiceProbePublisher =
  DomainProbePublisher<SandboxServiceProbe>;

export function freezeSandboxServiceProbe(
  name: SandboxServiceProbe["name"],
  context: Context,
  occurredAt: string,
  fields: SandboxServiceProbe["fields"],
): SandboxServiceProbe {
  return Object.freeze({
    context: Object.freeze({ ...context }),
    fields: Object.freeze({ ...fields }),
    name,
    occurredAt,
    schemaVersion: 1,
  }) as SandboxServiceProbe;
}

const consumers = [
  "structured-log",
  "performance",
  "product-health",
  "trace",
] as const;

export const sandboxServiceProbeCatalog = Object.freeze(
  (
    [
      [
        "sandbox-service.workflow.started",
        "A sandbox service use case starts",
      ],
      [
        "sandbox-service.workflow.completed",
        "A sandbox service use case reaches one terminal outcome",
      ],
      [
        "sandbox-service.dependency.attempted",
        "A sandbox service API dependency attempt starts",
      ],
      [
        "sandbox-service.dependency.completed",
        "A sandbox service API dependency attempt completes",
      ],
    ] as const
  ).map(([name, trigger]) => ({
    allowedConsumers: consumers,
    deliveryClass: "best-effort",
    fields: {
      action:
        "bounded operational enum (list, restart, cutover, change-access, set-enabled)",
      failureKind: "bounded operational enum; no raw error content",
      outcome: "bounded operational enum",
    },
    name,
    owner: "sandbox-service",
    schemaVersion: 1,
    trigger,
  })),
);
