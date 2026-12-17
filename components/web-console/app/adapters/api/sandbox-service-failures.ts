import { SDKAPIError } from "@openshift-online/hypershell-sdk";

import type { SandboxServiceFailureKind } from "../../application/sandbox-services/sandbox-service-probes";
import type { SandboxServiceFailure } from "../../application/sandbox-services/sandbox-service-workflow";

function kindForStatus(statusCode: number): SandboxServiceFailureKind {
  if (statusCode === 400 || statusCode === 422) {
    return "invalid";
  }
  if (statusCode === 401 || statusCode === 403) {
    return "denied";
  }
  if (statusCode === 404) {
    return "not-found";
  }
  if (statusCode === 409) {
    return "conflicted";
  }
  if (statusCode === 408 || statusCode === 429 || statusCode >= 500) {
    return "unavailable";
  }
  return "unknown";
}

function isNoResponse(error: unknown): boolean {
  if (error instanceof TypeError) {
    return true;
  }
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "TimeoutError"
  );
}

/**
 * Classifies a sandbox service API failure for its domain facts. Only the
 * status and the operation ID are read; the reason text and body never leave
 * the error (UIS-OBS-07).
 */
export function classifySandboxServiceFailure(
  error: unknown,
): SandboxServiceFailure {
  if (error instanceof SDKAPIError) {
    return {
      kind: kindForStatus(error.statusCode),
      ...(error.operationId ? { operationId: error.operationId } : {}),
    };
  }
  return { kind: isNoResponse(error) ? "unavailable" : "unknown" };
}
