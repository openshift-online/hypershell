import type { SandboxServiceInvocationContext } from "./sandbox-service-workflow";

/*
 * Application-owned types and ports for a gateway's sandbox services
 * (OSG-SVCX, OSG-SVXT, WEB-GLIS-33). React, TanStack Query, the generated SDK,
 * the transport, and response validation stay outside these types. Field
 * names follow the API representation, which the feature renders directly.
 */

export const exposureStates = [
  "not_evaluated",
  "enabling",
  "enabled",
  "disabling",
  "disabled",
  "unavailable",
  "unsupported",
  "ineligible",
  // Transitional (OSG-SVXT-01): a gateway that still serves its services
  // through its gateway addresses from before service exposure.
  "legacy_routing",
] as const;

export type ExposureState = (typeof exposureStates)[number];

export const cutoverPhases = [
  "requested",
  "blocked",
  "switching",
  "completed",
] as const;

export type CutoverPhase = (typeof cutoverPhases)[number];

export const restartStates = [
  "queued",
  "restarting",
  "starting",
  "verifying",
  "failed",
  "ready",
] as const;

export type RestartState = (typeof restartStates)[number];

export const serviceAccessValues = ["authenticated", "public"] as const;

export type ServiceAccess = (typeof serviceAccessValues)[number];

/** A sandbox whose supervisor needs a restart (OSG-SVCX-17). */
export interface RestartTarget {
  sandbox: string;
  restart_allowed?: boolean;
  /**
   * Stable reason code, for example listener_certificate_renewed
   * (OSG-SVCX-17, OSG-SVCX-26).
   */
  reason?: string;
  version: string;
}

export interface RestartStatus extends RestartTarget {
  state: RestartState;
}

/** Cutover review of a gateway with legacy routing (OSG-SVXT-02). */
export interface CutoverReview {
  allowed: boolean;
  reason?: string;
  version: string;
  affected_services: number;
  phase?: CutoverPhase;
  /** The controller's reason for a blocked or stalled cutover. */
  cutover_reason?: string;
  /** At most the first 100 names; the total is set when the list is cut. */
  restart_required?: string[];
  restart_required_total?: number;
}

export interface CutoverResult {
  accepted: boolean;
  phase: CutoverPhase;
}

/** One exposed service as the API reports it. */
export interface SandboxServiceRecord {
  id: string;
  gateway_id: string;
  gateway: string;
  host: string;
  sandbox: string;
  workspace: string;
  name: string;
  protocol?: string;
  access: ServiceAccess;
  version: string;
  applied: boolean;
  /** The current gateway address while routing is legacy (OSG-SVXT-02). */
  legacy_url?: string;
}

/** A service with the HTTPS address the console links to. */
export interface AddressedSandboxService extends SandboxServiceRecord {
  url: string;
}

/** One page of a gateway's services with its exposure state. */
export interface SandboxServiceInventory<Item = SandboxServiceRecord> {
  /** At most the first 100 sandboxes; the total is set when the list is cut. */
  missing_listeners?: RestartTarget[];
  missing_listeners_total?: number;
  restart?: RestartStatus;
  exposure_enabled?: boolean | null;
  state: ExposureState;
  reason?: string;
  pending?: boolean;
  cutover?: CutoverReview;
  page?: number;
  size?: number;
  total: number;
  items: Item[];
}

export interface AccessChangeResult {
  access: ServiceAccess;
  applied: boolean;
}

/** The reviewed service to switch; `access` is its current policy. */
export interface AccessChangeTarget {
  host: string;
  version: string;
  access: string;
}

/** The access policy requested for the reviewed version of a service. */
export interface AccessChangeRequest {
  host: string;
  version: string;
  access: ServiceAccess;
}

/** The largest page the console requests (OSG-SVCX-16, UIS-PERF-02). */
export const serviceListMaxPageSize = 100;

/**
 * Server-side collection request (OSG-SVCX-16, WEB-GLIS-33): the API pages,
 * searches and orders the inventory; the console never loads it all.
 */
export interface ServiceListRequest {
  page: number;
  size: number;
  search: string;
  orderBy: "name" | "access" | "host";
  direction: "asc" | "desc";
}

export const defaultServiceListRequest: ServiceListRequest = {
  page: 1,
  size: 20,
  search: "",
  orderBy: "name",
  direction: "asc",
};

/**
 * Driven port: the sandbox service API of one gateway. An implementation
 * validates every response, rejects a service of another gateway, and lets
 * API failures propagate unchanged so the feature can read their status and
 * refusal code.
 */
export interface SandboxServiceControlPlane {
  listServices(
    gatewayId: string,
    request: ServiceListRequest,
    context: SandboxServiceInvocationContext,
  ): Promise<SandboxServiceInventory>;
  restartSandbox(
    gatewayId: string,
    target: RestartTarget,
    context: SandboxServiceInvocationContext,
  ): Promise<unknown>;
  cutover(
    gatewayId: string,
    version: string,
    context: SandboxServiceInvocationContext,
  ): Promise<CutoverResult>;
  setExposureEnabled(
    gatewayId: string,
    enabled: boolean,
    context: SandboxServiceInvocationContext,
  ): Promise<unknown>;
  changeAccess(
    gatewayId: string,
    change: AccessChangeRequest,
    context: SandboxServiceInvocationContext,
  ): Promise<AccessChangeResult>;
}

/**
 * Driving port: the sandbox service use cases of one gateway. Members are
 * function properties so the feature can pass them unbound.
 */
export interface GatewaySandboxServiceOperations {
  list: (
    request?: ServiceListRequest,
    signal?: AbortSignal,
  ) => Promise<SandboxServiceInventory<AddressedSandboxService>>;
  restart: (target: RestartTarget) => Promise<unknown>;
  /**
   * The reviewed cutover version with the explicit confirmation
   * (OSG-SVXT-02); the inventory query shows progress.
   */
  cutover: (version: string) => Promise<CutoverResult>;
  setEnabled: (enabled: boolean) => Promise<unknown>;
  /**
   * Switches the service to the other access policy. The API accepts the
   * reviewed version with 202 and reports whether the controller has applied
   * it; the inventory query shows progress.
   */
  change: (service: AccessChangeTarget) => Promise<AccessChangeResult>;
}

export type SandboxServiceOperations = (
  gatewayId: string,
) => GatewaySandboxServiceOperations;
