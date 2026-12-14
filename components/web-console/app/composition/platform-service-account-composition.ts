import { createPlatformServiceAccountOperations } from "../application/platform-service-accounts/platform-service-account-operations";
import { createPlatformServiceAccountControlPlaneAdapter } from "../adapters/api/platform-service-accounts";
import { createPlatformServiceAccountObservability } from "../adapters/observability/platform-service-account-observability";
import {
  createPolicyTransportFor,
  gatewayObservability,
} from "./gateway-composition";

export const platformServiceAccountObservability =
  createPlatformServiceAccountObservability();

export const platformServiceAccountOperations =
  createPlatformServiceAccountOperations({
    controlPlane: createPlatformServiceAccountControlPlaneAdapter(
      createPolicyTransportFor,
    ),
    probes: platformServiceAccountObservability.probes,
    runtime: gatewayObservability.runtime,
  });
