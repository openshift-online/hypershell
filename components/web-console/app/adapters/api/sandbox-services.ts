import { z } from "zod";

import {
  cutoverPhases,
  exposureStates,
  restartStates,
  serviceAccessValues,
  serviceListMaxPageSize,
  type AccessChangeResult,
  type CutoverResult,
  type SandboxServiceControlPlane,
  type SandboxServiceInventory,
} from "../../application/sandbox-services/sandbox-service-types";
import type { PolicyTransportFactory } from "./policy-transport";
import { serviceSearchExpression } from "./sandbox-service-search";

/*
 * API adapter for a gateway's sandbox services (OSG-SVCX, OSG-SVXT,
 * WEB-GLIS-33). It builds the requests, validates every response, and rejects
 * an inventory that names a service of another gateway. API failures
 * propagate unchanged, so the feature reads their status and refusal code and
 * the workflow classifies them (classifySandboxServiceFailure).
 */

const gatewaysPath = "/api/hypershell/v1/gateways/";

const target = z.object({
  sandbox: z.string().min(1),
  restart_allowed: z.boolean().optional(),
  // Stable reason code, for example listener_certificate_renewed
  // (OSG-SVCX-17, OSG-SVCX-26).
  reason: z.string().optional(),
  version: z.string().min(1),
});
const restartStatus = target.extend({ state: z.enum(restartStates) });
const reasonCode = z.string().regex(/^[a-z][a-z0-9_]{0,63}$/);
// A gateway address is rendered as a link, so only absolute HTTP(S) URLs
// without credentials are accepted.
function isGatewayAddress(value: string) {
  try {
    const url = new URL(value);
    return (
      (url.protocol === "https:" || url.protocol === "http:") &&
      url.host !== "" &&
      url.username === "" &&
      url.password === ""
    );
  } catch {
    return false;
  }
}
// Cutover review of a gateway with legacy routing (OSG-SVXT-02).
const cutoverReview = z.object({
  allowed: z.boolean(),
  reason: reasonCode.optional(),
  version: z.string().min(1),
  affected_services: z.number().int().min(0),
  phase: z.enum(cutoverPhases).optional(),
  // The controller's reason for a blocked or stalled cutover.
  cutover_reason: reasonCode.optional(),
  // At most the first 100 names; the total is set when the list is cut.
  restart_required: z.array(z.string()).max(100).optional(),
  restart_required_total: z.number().int().min(0).optional(),
});
const cutoverResult = z.object({
  accepted: z.boolean(),
  phase: z.enum(cutoverPhases),
});
const snapshot = z.object({
  // At most the first 100 sandboxes; the total is set when the list is cut.
  missing_listeners: z.array(target).max(100).optional(),
  missing_listeners_total: z.number().int().min(0).optional(),
  restart: restartStatus.optional(),
  exposure_enabled: z.boolean().nullable().optional(),
  state: z.enum(exposureStates),
  reason: reasonCode.optional(),
  pending: z.boolean().optional(),
  cutover: cutoverReview.optional(),
  page: z.number().int().min(1).optional(),
  size: z.number().int().min(0).optional(),
  total: z.number().int().min(0),
  items: z.array(
    z.object({
      id: z.string().regex(/^[a-z2-7]{16}$/),
      gateway_id: z.string(),
      gateway: z.string(),
      host: z.string().regex(/^[a-z2-7]{16}(\.[a-z0-9-]+)+$/),
      sandbox: z.string(),
      workspace: z.string(),
      name: z.string(),
      protocol: z.string().optional(),
      access: z.enum(serviceAccessValues),
      version: z.string(),
      applied: z.boolean(),
      // The current gateway address while routing is legacy (OSG-SVXT-02).
      legacy_url: z.string().max(2048).refine(isGatewayAddress).optional(),
    }),
  ),
});
const accessResult = z.object({
  access: z.enum(serviceAccessValues),
  applied: z.boolean(),
});

function gatewayPath(gatewayId: string): string {
  return gatewaysPath + encodeURIComponent(gatewayId);
}

/** Thrown when the inventory names a service of another gateway. */
export class MismatchedSandboxServiceError extends Error {
  constructor() {
    super("Mismatched service");
    this.name = "MismatchedSandboxServiceError";
  }
}

export function createSandboxServiceControlPlaneAdapter(
  transportFor: PolicyTransportFactory,
): SandboxServiceControlPlane {
  return {
    async listServices(
      gatewayId,
      request,
      context,
    ): Promise<SandboxServiceInventory> {
      const query = new URLSearchParams({
        page: String(request.page),
        size: String(
          Math.min(serviceListMaxPageSize, Math.max(1, request.size)),
        ),
        orderBy: request.orderBy + " " + request.direction,
      });
      const search = serviceSearchExpression(request.search);
      if (search) query.set("search", search);
      const parsed = snapshot.parse(
        await transportFor(context.correlationId).request(
          "GET",
          gatewayPath(gatewayId) + "/services?" + query.toString(),
          { signal: context.signal },
        ),
      );
      if (
        parsed.items.some(
          (r) => r.gateway_id !== gatewayId || !r.host.startsWith(r.id + "."),
        )
      )
        throw new MismatchedSandboxServiceError();
      return parsed;
    },
    restartSandbox: (gatewayId, item, context) =>
      transportFor(context.correlationId).request(
        "POST",
        gatewayPath(gatewayId) + "/services/restart",
        {
          body: {
            sandbox: item.sandbox,
            version: item.version,
            confirm: true,
          },
        },
      ),
    // The reviewed cutover version with the explicit confirmation
    // (OSG-SVXT-02).
    async cutover(gatewayId, version, context): Promise<CutoverResult> {
      return cutoverResult.parse(
        await transportFor(context.correlationId).request(
          "POST",
          gatewayPath(gatewayId) + "/services/cutover",
          { body: { version, confirm: true } },
        ),
      );
    },
    setExposureEnabled: (gatewayId, enabled, context) =>
      transportFor(context.correlationId).request(
        "PATCH",
        gatewayPath(gatewayId),
        { body: { service_discovery_enabled: enabled } },
      ),
    // Making a service public needs the explicit confirmation (OSG-SVCX-14).
    async changeAccess(
      gatewayId,
      change,
      context,
    ): Promise<AccessChangeResult> {
      const id = change.host.split(".")[0];
      return accessResult.parse(
        await transportFor(context.correlationId).request(
          "PATCH",
          gatewayPath(gatewayId) + "/services/" + encodeURIComponent(id ?? ""),
          {
            body: {
              access: change.access,
              version: change.version,
              confirm: change.access === "public",
            },
          },
        ),
      );
    },
  };
}
