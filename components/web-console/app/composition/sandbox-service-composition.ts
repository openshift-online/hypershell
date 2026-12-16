import { z } from "zod";
import { createSandboxServiceWorkflow } from "../application/sandbox-services/sandbox-service-workflow";
import { classifySandboxServiceFailure } from "../adapters/api/sandbox-service-failures";
import { createSandboxServiceObservability } from "../adapters/observability/sandbox-service-observability";
import {
  createPolicyTransportFor,
  gatewayObservability,
} from "./gateway-composition";
import { serviceSearchExpression } from "./service-search";

export const sandboxServiceObservability = createSandboxServiceObservability();

// Every request runs as one use case invocation that publishes its domain
// facts and carries that invocation's correlation ID (UIS-OBS-01/08).
const workflow = createSandboxServiceWorkflow({
  classifyFailure: classifySandboxServiceFailure,
  probes: sandboxServiceObservability.probes,
  runtime: gatewayObservability.runtime,
});

const httpsScheme = "https:";

const target = z.object({
  sandbox: z.string().min(1),
  restart_allowed: z.boolean().optional(),
  // Stable reason code, for example listener_certificate_renewed
  // (OSG-SVCX-17, OSG-SVCX-26).
  reason: z.string().optional(),
  version: z.string().min(1),
});
export type RestartTarget = z.infer<typeof target>;
const restartStatus = target.extend({
  state: z.enum([
    "queued",
    "restarting",
    "starting",
    "verifying",
    "failed",
    "ready",
  ]),
});
export type RestartStatus = z.infer<typeof restartStatus>;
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
export const cutoverPhases = [
  "requested",
  "blocked",
  "switching",
  "completed",
] as const;
export type CutoverPhase = (typeof cutoverPhases)[number];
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
export type CutoverReview = z.infer<typeof cutoverReview>;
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
      access: z.enum(["authenticated", "public"]),
      version: z.string(),
      applied: z.boolean(),
      // The current gateway address while routing is legacy (OSG-SVXT-02).
      legacy_url: z.string().max(2048).refine(isGatewayAddress).optional(),
    }),
  ),
});
const accessResult = z.object({
  access: z.enum(["authenticated", "public"]),
  applied: z.boolean(),
});
// Server-side collection request (OSG-SVCX-16, WEB-GLIS-33): the API pages,
// searches and orders the inventory; the console never loads it all.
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
export function serviceOperations(gatewayId: string) {
  const path = "/api/hypershell/v1/gateways/" + encodeURIComponent(gatewayId);
  async function list(
    request: ServiceListRequest = defaultServiceListRequest,
    signal?: AbortSignal,
  ) {
    const query = new URLSearchParams({
      page: String(request.page),
      size: String(Math.min(100, Math.max(1, request.size))),
      orderBy: request.orderBy + " " + request.direction,
    });
    const search = serviceSearchExpression(request.search);
    if (search) query.set("search", search);
    const result = await workflow.run(
      "list",
      async (context) => {
        const parsed = snapshot.parse(
          await createPolicyTransportFor(context.correlationId).request(
            "GET",
            path + "/services?" + query.toString(),
            { signal: context.signal },
          ),
        );
        if (
          parsed.items.some(
            (r) => r.gateway_id !== gatewayId || !r.host.startsWith(r.id + "."),
          )
        )
          throw new Error("Mismatched service");
        return parsed;
      },
      signal,
    );
    return {
      ...result,
      items: result.items.map((r) => ({
        ...r,
        url: `${httpsScheme}//${r.host}/`,
      })),
    };
  }
  return {
    list,
    restart: (item: RestartTarget) =>
      workflow.run("restart", (context) =>
        createPolicyTransportFor(context.correlationId).request(
          "POST",
          path + "/services/restart",
          {
            body: {
              sandbox: item.sandbox,
              version: item.version,
              confirm: true,
            },
          },
        ),
      ),
    // The reviewed cutover version with the explicit confirmation
    // (OSG-SVXT-02); the inventory query shows progress.
    cutover: (version: string) =>
      workflow.run("cutover", async (context) =>
        cutoverResult.parse(
          await createPolicyTransportFor(context.correlationId).request(
            "POST",
            path + "/services/cutover",
            { body: { version, confirm: true } },
          ),
        ),
      ),
    setEnabled: (enabled: boolean) =>
      workflow.run("set-enabled", (context) =>
        createPolicyTransportFor(context.correlationId).request("PATCH", path, {
          body: { service_discovery_enabled: enabled },
        }),
      ),
    // The API accepts the reviewed version with 202 and reports whether the
    // controller has applied it; the inventory query shows progress.
    change: (item: { host: string; version: string; access: string }) => {
      const access = item.access === "public" ? "authenticated" : "public";
      const id = item.host.split(".")[0];
      return workflow.run("change-access", async (context) =>
        accessResult.parse(
          await createPolicyTransportFor(context.correlationId).request(
            "PATCH",
            path + "/services/" + encodeURIComponent(id ?? ""),
            {
              body: {
                access,
                version: item.version,
                confirm: access === "public",
              },
            },
          ),
        ),
      );
    },
  };
}
