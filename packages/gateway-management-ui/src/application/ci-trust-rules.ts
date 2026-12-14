/**
 * Application-core rules of the CI trusts tab: the forge field rules
 * (WEB-CIT-08), the event checks (WEB-CIT-09), the status mapping
 * (WEB-CIT-04, WEB-CIT-05), and the refusal mapping (WEB-CIT-08, WEB-CIT-10).
 * No React, query client, or transport code belongs here.
 */
import type {
  CiForge,
  CiTrustCreateInput,
  CiTrustOptions,
  CiTrustRecord,
  CiTrustSubjectInput,
} from "./ci-trust-types";
import { GatewayOperationError } from "./gateway-types";

/** A field of the create form that sends a subject key. */
export type CiTrustSubjectField =
  | "environment"
  | "events"
  | "project_path"
  | "ref"
  | "ref_protected"
  | "repository"
  | "workflow_ref";

/** The subject fields that each forge accepts, in form order (PLAT-DATA-25). */
export const ciForgeSubjectFields: Readonly<
  Record<CiForge, readonly CiTrustSubjectField[]>
> = Object.freeze({
  forgejo: ["repository", "ref"],
  github: [
    "repository",
    "ref",
    "ref_protected",
    "workflow_ref",
    "environment",
    "events",
  ],
  gitlab: ["project_path", "ref", "ref_protected", "environment"],
});

export function ciForgeHasField(
  forge: CiForge | undefined,
  field: CiTrustSubjectField,
): boolean {
  return forge === undefined
    ? false
    : ciForgeSubjectFields[forge].includes(field);
}

/** The events that a GitHub trust without an `events` list accepts. */
export const ciDefaultEvents = Object.freeze([
  "push",
  "schedule",
  "workflow_dispatch",
]);

/** The event whose runs never get a token (PLAT-DATA-25, PLAT-CITR-17). */
export const ciRefusedEvent = "pull_request_target";

export const ciMaximumEvents = 20;

const eventNamePattern = /^[a-z][a-z0-9_]{0,63}$/u;

export function isCiEventName(value: string): boolean {
  return eventNamePattern.test(value);
}

export type CiEventError =
  | { kind: "duplicate"; name: string }
  | { kind: "empty" }
  | { kind: "invalid-name"; name: string }
  | { kind: "pull-request-target" }
  | { kind: "too-many" };

/** Checks a chosen event list against PLAT-DATA-25 before a request. */
export function validateCiEvents(
  events: readonly string[],
): CiEventError | undefined {
  if (events.length === 0) {
    return { kind: "empty" };
  }
  if (events.includes(ciRefusedEvent)) {
    return { kind: "pull-request-target" };
  }
  const invalid = events.find((name) => !isCiEventName(name));
  if (invalid !== undefined) {
    return { kind: "invalid-name", name: invalid };
  }
  const duplicate = events.find(
    (name, index) => events.indexOf(name) !== index,
  );
  if (duplicate !== undefined) {
    return { kind: "duplicate", name: duplicate };
  }
  if (events.length > ciMaximumEvents) {
    return { kind: "too-many" };
  }
  return undefined;
}

/** The values of the create form, as the user entered them. */
export interface CiTrustFormValues {
  environment: string;
  events: readonly string[];
  eventsMode: "choose" | "default";
  name: string;
  projectPath: string;
  providerId: string;
  ref: string;
  refProtected: boolean;
  repository: string;
  role: string;
  workflowRef: string;
}

export function emptyCiTrustFormValues(
  options: Pick<CiTrustOptions, "allowedRoles">,
): CiTrustFormValues {
  return {
    environment: "",
    events: [],
    eventsMode: "default",
    name: "",
    projectPath: "",
    providerId: "",
    ref: "",
    refProtected: false,
    repository: "",
    role: options.allowedRoles.includes("openshell-user")
      ? "openshell-user"
      : (options.allowedRoles[0] ?? "openshell-user"),
    workflowRef: "",
  };
}

/**
 * Clears the values of the fields that the selected forge does not show, so a
 * change of provider never sends a hidden value (WEB-CIT-08.02).
 */
export function clearHiddenCiTrustFields(
  values: CiTrustFormValues,
  forge: CiForge | undefined,
): CiTrustFormValues {
  const has = (field: CiTrustSubjectField) => ciForgeHasField(forge, field);
  return {
    ...values,
    environment: has("environment") ? values.environment : "",
    events: has("events") ? values.events : [],
    eventsMode: has("events") ? values.eventsMode : "default",
    projectPath: has("project_path") ? values.projectPath : "",
    refProtected: has("ref_protected") ? values.refProtected : false,
    repository: has("repository") ? values.repository : "",
    workflowRef: has("workflow_ref") ? values.workflowRef : "",
  };
}

export type CiTrustFormField =
  "events" | "projectPath" | "providerId" | "repository" | "role";

export type CiTrustFormError =
  | { field: "events"; error: CiEventError }
  | { field: "projectPath" | "providerId" | "repository" | "role" };

/** Checks the form before a request, in form order (WEB-CIT-08, WEB-CIT-09). */
export function validateCiTrustForm(
  values: CiTrustFormValues,
  forge: CiForge | undefined,
): CiTrustFormError[] {
  const errors: CiTrustFormError[] = [];
  // A provider whose forge the console does not know has no subject fields to
  // offer, so it cannot be submitted (WEB-CIT-08).
  if (values.providerId === "" || forge === undefined) {
    errors.push({ field: "providerId" });
  }
  if (ciForgeHasField(forge, "repository") && values.repository.trim() === "") {
    errors.push({ field: "repository" });
  }
  if (
    ciForgeHasField(forge, "project_path") &&
    values.projectPath.trim() === ""
  ) {
    errors.push({ field: "projectPath" });
  }
  if (ciForgeHasField(forge, "events") && values.eventsMode === "choose") {
    const error = validateCiEvents(values.events);
    if (error) {
      errors.push({ error, field: "events" });
    }
  }
  if (values.role === "") {
    errors.push({ field: "role" });
  }
  return errors;
}

/**
 * Builds the create request: only the subject keys of the forge that have a
 * value, trimmed, `ref_protected` only when checked, and no `name` when Name
 * is empty (WEB-CIT-08).
 */
export function buildCiTrustCreateInput(
  values: CiTrustFormValues,
  forge: CiForge,
  gatewayId: string,
): CiTrustCreateInput {
  const subject: CiTrustSubjectInput = {};
  const has = (field: CiTrustSubjectField) => ciForgeHasField(forge, field);
  const text = (value: string) => value.trim();
  if (has("repository") && text(values.repository)) {
    subject.repository = text(values.repository);
  }
  if (has("project_path") && text(values.projectPath)) {
    subject.project_path = text(values.projectPath);
  }
  if (has("ref") && text(values.ref)) {
    subject.ref = text(values.ref);
  }
  if (has("environment") && text(values.environment)) {
    subject.environment = text(values.environment);
  }
  if (has("workflow_ref") && text(values.workflowRef)) {
    subject.workflow_ref = text(values.workflowRef);
  }
  if (has("ref_protected") && values.refProtected) {
    subject.ref_protected = true;
  }
  if (has("events") && values.eventsMode === "choose") {
    subject.events = [...values.events];
  }
  const name = text(values.name);
  return {
    ciProviderId: values.providerId,
    gatewayId,
    ...(name ? { name } : {}),
    role: values.role,
    subject,
  };
}

export type CiTrustStatus =
  "provider-not-ready" | "ready" | "setting-up" | "unknown";

/** The one status mapping of WEB-CIT-04. */
export function ciTrustStatus(
  trust: Pick<CiTrustRecord, "ciProviderId" | "status">,
  options: Pick<CiTrustOptions, "providers"> | undefined,
): CiTrustStatus {
  if (!trust.status.exchangeEndpoint || !trust.status.workspace) {
    return "setting-up";
  }
  const provider = options?.providers.find(
    ({ id }) => id === trust.ciProviderId,
  );
  if (!provider) {
    return "unknown";
  }
  return provider.ready ? "ready" : "provider-not-ready";
}

/** A row that is Setting up keeps the list refetching (WEB-CIT-11). */
export function ciTrustNeedsPolling(
  trust: Pick<CiTrustRecord, "status">,
): boolean {
  return !trust.status.exchangeEndpoint || !trust.status.workspace;
}

export type CiTrustRegistrationState =
  | { kind: "repository-not-registered" }
  | { kind: "repository-not-verified" }
  | { kind: "unknown"; value: string }
  | { kind: "verified" };

/** The registration line of WEB-CIT-05; absent means nothing to show. */
export function ciTrustRegistrationState(
  value: string | undefined,
): CiTrustRegistrationState {
  if (value === undefined || value === "verified") {
    return { kind: "verified" };
  }
  if (value === "repository_not_verified") {
    return { kind: "repository-not-verified" };
  }
  if (value === "repository_not_registered") {
    return { kind: "repository-not-registered" };
  }
  return { kind: "unknown", value };
}

export type CiTrustRefusal =
  | { kind: "conflict" }
  | { kind: "denied" }
  | { kind: "event-not-allowed" }
  | { kind: "failed" }
  | { key: string; kind: "field-not-supported" }
  | { kind: "invalid"; reason: string }
  | { kind: "not-found" }
  | { kind: "repository-not-registered" };

const eventNotAllowed = "event_not_allowed:";
const fieldNotSupported = "field_not_supported_by_provider:";
const repositoryNotRegistered = "repository_not_registered:";

/**
 * The subject key of a field_not_supported_by_provider reason, which reads
 * `field_not_supported_by_provider: subject.events: ...`.
 */
function unsupportedKey(reason: string): string {
  const rest = reason.slice(
    reason.indexOf(fieldNotSupported) + fieldNotSupported.length,
  );
  const token = rest.trim().split(/\s+/u)[0] ?? "";
  return token.replace(/:$/u, "").replace(/^subject\./u, "");
}

/** Maps a create or delete failure to the form presentation (WEB-CIT-08). */
export function ciTrustRefusal(error: unknown): CiTrustRefusal {
  if (!(error instanceof GatewayOperationError)) {
    return { kind: "failed" };
  }
  if (error.kind === "invalid") {
    // The API reason starts with its reason code (PLAT-DATA-25, PLAT-DATA-42).
    const reason = error.detail ?? "";
    if (reason.includes(eventNotAllowed)) {
      return { kind: "event-not-allowed" };
    }
    if (reason.includes(fieldNotSupported)) {
      return { key: unsupportedKey(reason), kind: "field-not-supported" };
    }
    if (reason.includes(repositoryNotRegistered)) {
      return { kind: "repository-not-registered" };
    }
    return { kind: "invalid", reason };
  }
  if (error.kind === "denied") {
    return { kind: "denied" };
  }
  if (error.kind === "conflict") {
    return { kind: "conflict" };
  }
  if (error.kind === "not-found") {
    return { kind: "not-found" };
  }
  return { kind: "failed" };
}
