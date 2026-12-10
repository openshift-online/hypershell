import { createPlatformPolicyOperations } from "../application/platform-policies/platform-policy-operations";
import { createPlatformPolicyControlPlaneAdapter } from "../adapters/api/platform-policies";
import { createPlatformPolicyObservability } from "../adapters/observability/platform-policy-observability";
import {
  createInPagePolicyTransportFor,
  createPolicyTransportFor,
  gatewayObservability,
} from "./gateway-composition";

export const platformPolicyObservability = createPlatformPolicyObservability();

export const platformPolicyOperations = createPlatformPolicyOperations({
  // Gateway names arrive joined on the server in the gateways and findings
  // sub-collections (PLAT-PGP-21/23), so the adapter needs no gateway client.
  controlPlane: createPlatformPolicyControlPlaneAdapter(
    createPolicyTransportFor,
  ),
  probes: platformPolicyObservability.probes,
  runtime: gatewayObservability.runtime,
});

/**
 * The platform policy access check for public docs pages (WEB-UDOC-03). It
 * matches `platformPolicyOperations.checkAccess`, except that an expired
 * session answers `denied` and the page does not navigate to sign-in. The docs
 * page then offers its own sign-in link with the docs path as `return_to`.
 */
export const inPagePlatformPolicyAccess: Pick<
  typeof platformPolicyOperations,
  "checkAccess"
> = createPlatformPolicyOperations({
  controlPlane: createPlatformPolicyControlPlaneAdapter(
    createInPagePolicyTransportFor,
  ),
  probes: platformPolicyObservability.probes,
  runtime: gatewayObservability.runtime,
});
