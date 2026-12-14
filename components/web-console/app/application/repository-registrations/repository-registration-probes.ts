import type {
  DomainProbe,
  DomainProbePublisher,
} from "@openshift-online/hypershell-domain-probes";

import type {
  RepositoryRegistrationFailureKind,
  RepositoryRegistrationRefusal,
} from "./repository-registration-types";

/*
 * Closed, versioned domain facts for the repository registrations area
 * (WEB-REPO-09, UIS-OBS-01/02/07). Fields are bounded enums and counts only:
 * no registration name, URL, canonical URL, ID, username, challenge, file
 * content, entry, link, pull request title, or pull request author enters a
 * probe payload.
 */

/** The action catalog; the probe schema's `action` field takes these values. */
export const repositoryRegistrationActions = [
  "list",
  "get",
  "request-verification",
  "register",
  "find-verified",
] as const;

export type RepositoryRegistrationAction =
  (typeof repositoryRegistrationActions)[number];

export type RepositoryRegistrationOutcome =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "failed"
  | "refused"
  | "started"
  | "succeeded";

type Context = DomainProbe["context"];

export type RepositoryRegistrationWorkflowProbe = DomainProbe<
  | "repository-registration.workflow.started"
  | "repository-registration.workflow.completed"
  | "repository-registration.dependency.attempted"
  | "repository-registration.dependency.completed",
  1,
  {
    readonly action: RepositoryRegistrationAction;
    readonly failureKind: RepositoryRegistrationFailureKind | null;
    readonly outcome: RepositoryRegistrationOutcome;
    readonly refusal: RepositoryRegistrationRefusal | null;
  }
>;

/** A registration list or a registration loaded for display. */
export type RepositoryRegistrationLoadedProbe = DomainProbe<
  "repository-registration.loaded",
  1,
  {
    readonly action: RepositoryRegistrationAction;
    readonly itemCount: number;
  }
>;

export type RepositoryRegistrationProbe =
  RepositoryRegistrationLoadedProbe | RepositoryRegistrationWorkflowProbe;

export type RepositoryRegistrationProbePublisher =
  DomainProbePublisher<RepositoryRegistrationProbe>;

export function freezeRepositoryRegistrationProbe<
  TProbe extends RepositoryRegistrationProbe,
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

export const repositoryRegistrationProbeCatalog = Object.freeze([
  ...(
    [
      [
        "repository-registration.workflow.started",
        "A repository registration use case starts",
      ],
      [
        "repository-registration.workflow.completed",
        "A repository registration use case reaches one terminal outcome",
      ],
      [
        "repository-registration.dependency.attempted",
        "A repository registration API dependency attempt starts",
      ],
      [
        "repository-registration.dependency.completed",
        "A repository registration API dependency attempt completes",
      ],
    ] as const
  ).map(([name, trigger]) => ({
    allowedConsumers: consumers,
    deliveryClass: "best-effort",
    fields: {
      action: "bounded operational enum",
      failureKind: "bounded operational enum; no raw error content",
      outcome: "bounded operational enum",
      refusal:
        "bounded operational enum (rate_limited, other, invalid_url, repository_not_public, repository_url_not_canonical, repository_host_not_supported, repository_url_conflict, repository_pending_limit, forge_unavailable) or null",
    },
    name,
    owner: "repository-registration",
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
    name: "repository-registration.loaded",
    owner: "repository-registration",
    schemaVersion: 1,
    trigger: "Registrations or a registration load for display",
  },
] as const);
