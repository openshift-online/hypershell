import { createSandboxServiceOperations } from "../application/sandbox-services/sandbox-service-operations";
import { classifySandboxServiceFailure } from "../adapters/api/sandbox-service-failures";
import { createSandboxServiceControlPlaneAdapter } from "../adapters/api/sandbox-services";
import { createSandboxServiceObservability } from "../adapters/observability/sandbox-service-observability";
import {
  createPolicyTransportFor,
  gatewayObservability,
} from "./gateway-composition";

export const sandboxServiceObservability = createSandboxServiceObservability();

/** The sandbox service use cases of one gateway (WEB-GLIS-33). */
export const serviceOperations = createSandboxServiceOperations({
  classifyFailure: classifySandboxServiceFailure,
  controlPlane: createSandboxServiceControlPlaneAdapter(
    createPolicyTransportFor,
  ),
  probes: sandboxServiceObservability.probes,
  runtime: gatewayObservability.runtime,
});
