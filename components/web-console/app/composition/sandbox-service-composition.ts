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
const snapshot = z.object({
  missing_listeners: z.array(target).optional(),
  restart: restartStatus.optional(),
  exposure_enabled: z.boolean().optional(),
  state: z.enum(["enabled", "disabled", "enabling", "unavailable"]),
  items: z.array(
    z.object({
      id: z.string().regex(/^[a-z2-7]{16}$/),
      gateway_id: z.string(),
      gateway: z.string(),
      host: z.string().regex(/^[a-z2-7]{16}(\.[a-z0-9-]+)+$/),
      sandbox: z.string(),
      workspace: z.string(),
      name: z.string(),
      access: z.enum(["authenticated", "public"]),
      version: z.string(),
      applied: z.boolean(),
    }),
  ),
});
export function serviceOperations(gatewayId: string) {
  const path = "/api/hypershell/v1/gateways/" + encodeURIComponent(gatewayId);
  const transport = () => createPolicyTransportFor(crypto.randomUUID());
  async function list(signal?: AbortSignal) {
    const result = snapshot.parse(
      await transport().request("GET", path + "/services", { signal }),
    );
    if (
      result.items.some(
        (r) => r.gateway_id !== gatewayId || !r.host.startsWith(r.id + "."),
      )
    )
      throw new Error("Mismatched service");
    return {
      ...result,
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
    async change(item: { host: string; version: string; access: string }) {
      const access = item.access === "public" ? "authenticated" : "public";
      const id = item.host.split(".")[0];
      await transport().request(
        "PATCH",
        path + "/services/" + encodeURIComponent(id ?? ""),
        {
          body: { access, version: item.version, confirm: access === "public" },
        },
      );
      for (let i = 0; i < 15; i++) {
        await new Promise((resolve) => setTimeout(resolve, 600));
        const row = (await list()).items.find((v) => v.host === item.host);
        if (row?.version !== item.version) break;
        if (row.applied && row.access === access) return;
      }
      throw new Error("Access update not verified");
    },
  };
}
