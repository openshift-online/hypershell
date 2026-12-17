/**
 * Application-owned domain types for the CI trusts of a gateway (WEB-CIT,
 * PLAT-DATA-25, PLAT-CITR-27). The API adapter maps transport records into
 * these types so presentation code never depends on the generated SDK or
 * snake_case fields.
 */

/** The forge of a CI provider (PLAT-DATA-24). */
export type CiForge = "forgejo" | "github" | "gitlab";

/**
 * Subject keys of a CI trust or a federated credential, in display order
 * (PLAT-DATA-25, WEB-CIT-03, WEB-PSA-25). The API may return other keys; they
 * are kept so the view can show every part of the matcher.
 */
export const ciSubjectKeys = [
  "repository",
  "project_path",
  "ref",
  "environment",
  "workflow_ref",
  "ref_protected",
  "events",
] as const;

export type CiSubjectKey = (typeof ciSubjectKeys)[number];

/** A subject value: text, a boolean, or a list of names (`events`). */
export type CiSubjectValue = boolean | string | readonly string[];

/** One subject matcher entry: the API key and its value. */
export interface CiSubjectEntry {
  key: string;
  value: CiSubjectValue;
}

/** The status fields that the control plane writes (PLAT-CITR-06). */
export interface CiTrustStatusFields {
  exchangeEndpoint?: string;
  workflowHint?: string;
  workspace?: string;
}

/** One CI trust of a gateway (PLAT-DATA-25). */
export interface CiTrustRecord {
  ciProviderId: string;
  createdAt: string;
  gatewayId: string;
  id: string;
  name: string;
  /** Set when the `.hypershell` import of a repository wrote the trust. */
  registeredRepositoryId?: string;
  repositoryId?: string;
  /** `verified`, `repository_not_verified`, `repository_not_registered`, or a value the console does not know (PLAT-DATA-42). */
  repositoryRegistration?: string;
  role: string;
  /** `source_commit_sha`: the commit of the last import write (PLAT-DATA-11). */
  sourceCommitSha?: string;
  /** `source_path`: the declaring file at that commit (PLAT-DATA-11). */
  sourcePath?: string;
  status: CiTrustStatusFields;
  /** The keys that `subject` sets, in API order. */
  subject: readonly CiSubjectEntry[];
  updatedAt: string;
}

export interface CiTrustListRequest {
  page: number;
  size: number;
}

export const ciTrustPageSizes = [10, 20, 50, 100] as const;

export const defaultCiTrustListRequest: Readonly<CiTrustListRequest> =
  Object.freeze({ page: 1, size: ciTrustPageSizes[1] });

export interface CiTrustPage {
  items: readonly CiTrustRecord[];
  page: number;
  size: number;
  total: number;
}

/** A CI provider as the CI trust options of a gateway show it. */
export interface CiTrustProvider {
  /** `undefined` when the API names a forge that the console does not know. */
  forge?: CiForge;
  id: string;
  name: string;
  ready: boolean;
}

/** The CI trust options of a gateway (PLAT-CITR-27). */
export interface CiTrustOptions {
  allowedRoles: readonly string[];
  brokerAvailable: boolean;
  canManage: boolean;
  gatewayId: string;
  providers: readonly CiTrustProvider[];
  providersTotal: number;
}

/** The subject keys that a create request may send (PLAT-DATA-25). */
export interface CiTrustSubjectInput {
  environment?: string;
  events?: readonly string[];
  project_path?: string;
  ref?: string;
  ref_protected?: true;
  repository?: string;
  workflow_ref?: string;
}

export interface CiTrustCreateInput {
  ciProviderId: string;
  gatewayId: string;
  /** Absent when the user leaves Name empty; the API derives one. */
  name?: string;
  role: string;
  subject: CiTrustSubjectInput;
}
