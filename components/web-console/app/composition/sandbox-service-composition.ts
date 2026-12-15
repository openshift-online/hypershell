import { z } from "zod";
import { createPolicyTransportFor } from "./gateway-composition";

const target = z.object({
  sandbox: z.string().min(1),
  restart_allowed: z.boolean().optional(),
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
] as const;
export type ExposureState = (typeof exposureStates)[number];
const snapshot = z.object({
  missing_listeners: z.array(target).optional(),
  restart: restartStatus.optional(),
  exposure_enabled: z.boolean().nullable().optional(),
  state: z.enum(exposureStates),
  reason: z
    .string()
    .regex(/^[a-z][a-z0-9_]{0,63}$/)
    .optional(),
  pending: z.boolean().optional(),
  page: z.number().int().min(1).optional(),
  size: z.number().int().min(0).optional(),
  total: z.number().int().min(0).optional(),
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
    }),
  ),
});
const accessResult = z.object({
  access: z.enum(["authenticated", "public"]),
  applied: z.boolean(),
});
// Server-side collection request (OSG-SVCX-16, WEB-GLIS-29): the API pages,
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
  const transport = () => createPolicyTransportFor(crypto.randomUUID());
  async function list(
    request: ServiceListRequest = defaultServiceListRequest,
    signal?: AbortSignal,
  ) {
    const query = new URLSearchParams({
      page: String(request.page),
      size: String(Math.min(100, Math.max(1, request.size))),
      orderBy: request.orderBy + " " + request.direction,
    });
    const search = request.search.trim().slice(0, 256);
    if (search) query.set("search", search);
    const result = snapshot.parse(
      await transport().request("GET", path + "/services?" + query.toString(), {
        signal,
      }),
    );
    if (
      result.items.some(
        (r) => r.gateway_id !== gatewayId || !r.host.startsWith(r.id + "."),
      )
    )
      throw new Error("Mismatched service");
    return {
      ...result,
      total: result.total ?? result.items.length,
      items: result.items.map((r) => ({
        ...r,
        url: "https://" + r.host + "/",
      })),
    };
  }
  return {
    list,
    restart: (item: RestartTarget) =>
      transport().request("POST", path + "/services/restart", {
        body: { sandbox: item.sandbox, version: item.version, confirm: true },
      }),
    setEnabled: (enabled: boolean) =>
      transport().request("PATCH", path, {
        body: { service_discovery_enabled: enabled },
      }),
    // The API accepts the reviewed version with 202 and reports whether the
    // controller has applied it; the inventory query shows progress.
    async change(item: { host: string; version: string; access: string }) {
      const access = item.access === "public" ? "authenticated" : "public";
      const id = item.host.split(".")[0];
      return accessResult.parse(
        await transport().request(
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
      );
    },
  };
}
