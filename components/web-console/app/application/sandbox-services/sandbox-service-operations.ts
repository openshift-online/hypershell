import {
  defaultServiceListRequest,
  type SandboxServiceControlPlane,
  type SandboxServiceOperations,
} from "./sandbox-service-types";
import {
  createSandboxServiceWorkflow,
  type SandboxServiceWorkflowDependencies,
} from "./sandbox-service-workflow";

export interface SandboxServiceOperationDependencies
  extends SandboxServiceWorkflowDependencies {
  controlPlane: SandboxServiceControlPlane;
}

const httpsScheme = "https:";

/**
 * Creates the sandbox services driving port (WEB-GLIS-33). Every request runs
 * as one use case invocation that publishes its domain facts and carries that
 * invocation's correlation ID (UIS-OBS-01/08).
 */
export function createSandboxServiceOperations({
  controlPlane,
  ...workflowDependencies
}: SandboxServiceOperationDependencies): SandboxServiceOperations {
  const workflow = createSandboxServiceWorkflow(workflowDependencies);
  return (gatewayId) => ({
    list: async (request = defaultServiceListRequest, signal) => {
      const result = await workflow.run(
        "list",
        (context) => controlPlane.listServices(gatewayId, request, context),
        signal,
      );
      return {
        ...result,
        items: result.items.map((r) => ({
          ...r,
          url: `${httpsScheme}//${r.host}/`,
        })),
      };
    },
    restart: (target) =>
      workflow.run("restart", (context) =>
        controlPlane.restartSandbox(gatewayId, target, context),
      ),
    cutover: (version) =>
      workflow.run("cutover", (context) =>
        controlPlane.cutover(gatewayId, version, context),
      ),
    setEnabled: (enabled) =>
      workflow.run("set-enabled", (context) =>
        controlPlane.setExposureEnabled(gatewayId, enabled, context),
      ),
    change: (service) =>
      workflow.run("change-access", (context) =>
        controlPlane.changeAccess(
          gatewayId,
          {
            host: service.host,
            version: service.version,
            access: service.access === "public" ? "authenticated" : "public",
          },
          context,
        ),
      ),
  });
}
