import { createRepositoryRegistrationOperations } from "../application/repository-registrations/repository-registration-operations";
import { createRepositoryRegistrationControlPlaneAdapter } from "../adapters/api/repository-registrations";
import { createRepositoryRegistrationObservability } from "../adapters/observability/repository-registration-observability";
import {
  createPolicyTransportFor,
  gatewayObservability,
} from "./gateway-composition";

export const repositoryRegistrationObservability =
  createRepositoryRegistrationObservability();

export const repositoryRegistrationOperations =
  createRepositoryRegistrationOperations({
    controlPlane: createRepositoryRegistrationControlPlaneAdapter(
      createPolicyTransportFor,
    ),
    probes: repositoryRegistrationObservability.probes,
    runtime: gatewayObservability.runtime,
  });
