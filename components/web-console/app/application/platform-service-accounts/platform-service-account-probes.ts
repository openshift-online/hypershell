import type {
  DomainProbe,
  DomainProbePublisher,
} from "@openshift-online/hypershell-domain-probes";

import type { PlatformServiceAccountFailureKind } from "./platform-service-account-types";

/*
 * Closed, versioned domain facts for the platform service accounts area
 * (WEB-PSA-22, UIS-OBS-01/02/07). Fields are bounded enums and counts only:
 * no account name, description, cost center, client secret, username, ID, or
 * message ever enters a probe payload.
 */

/** The action catalog; the probe schema's `action` field takes these values. */
export const platformServiceAccountActions = [
  "list",
  "get",
  "create",
  "update",
  "regenerate-secret",
  "disable",
  "enable",
  "delete",
  "list-gateways",
  "list-owners",
  "search-owner-directory",
  "add-owner",
  "remove-owner",
  "get-repository-link-context",
] as const;

export type PlatformServiceAccountAction =
  (typeof platformServiceAccountActions)[number];

export type PlatformServiceAccountOutcome =
  "cancelled" | "conflicted" | "denied" | "failed" | "started" | "succeeded";

type Context = DomainProbe["context"];

export type PlatformServiceAccountWorkflowProbe = DomainProbe<
  | "platform-service-account.workflow.started"
  | "platform-service-account.workflow.completed"
  | "platform-service-account.dependency.attempted"
  | "platform-service-account.dependency.completed",
  1,
  {
    readonly action: PlatformServiceAccountAction;
    readonly failureKind: PlatformServiceAccountFailureKind | null;
    readonly outcome: PlatformServiceAccountOutcome;
  }
>;

/** An account list, an account, or a sub-collection loaded for display. */
export type PlatformServiceAccountLoadedProbe = DomainProbe<
  "platform-service-account.loaded",
  1,
  {
    readonly action: PlatformServiceAccountAction;
    readonly itemCount: number;
  }
>;

export type PlatformServiceAccountProbe =
  PlatformServiceAccountLoadedProbe | PlatformServiceAccountWorkflowProbe;

export type PlatformServiceAccountProbeName =
  PlatformServiceAccountProbe["name"];

export type PlatformServiceAccountProbePublisher =
  DomainProbePublisher<PlatformServiceAccountProbe>;

export function freezePlatformServiceAccountProbe<
  TProbe extends PlatformServiceAccountProbe,
>(
  name: TProbe["name"],
  context: Context,
  occurredAt: string,
  fields: TProbe["fields"],
): TProbe {
  return Object.freeze({
    context: Object.freeze({ ...context }),
    fields: Object.freeze({ ...fields }),
    name,
    occurredAt,
    schemaVersion: 1,
  }) as TProbe;
}

const consumers = [
  "structured-log",
  "performance",
  "product-health",
  "trace",
] as const;

export const platformServiceAccountProbeCatalog = Object.freeze([
  ...(
    [
      [
        "platform-service-account.workflow.started",
        "A platform service account use case starts",
      ],
      [
        "platform-service-account.workflow.completed",
        "A platform service account use case reaches one terminal outcome",
      ],
      [
        "platform-service-account.dependency.attempted",
        "A platform service account API dependency attempt starts",
      ],
      [
        "platform-service-account.dependency.completed",
        "A platform service account API dependency attempt completes",
      ],
    ] as const
  ).map(([name, trigger]) => ({
    allowedConsumers: consumers,
    deliveryClass: "best-effort",
    fields: {
      action: "bounded operational enum",
      failureKind: "bounded operational enum; no raw error content",
      outcome: "bounded operational enum",
    },
    name,
    owner: "platform-service-account",
    schemaVersion: 1,
    trigger,
  })),
  {
    allowedConsumers: consumers,
    deliveryClass: "best-effort",
    fields: {
      action: "bounded operational enum",
      itemCount: "non-negative count",
    },
    name: "platform-service-account.loaded",
    owner: "platform-service-account",
    schemaVersion: 1,
    trigger: "Accounts, owners, gateways, or directory users load for display",
  },
] as const);
