import type { MetricsSource } from "./metrics-source.js";
import {
  queryPrometheusInstantNumber,
  queryPrometheusInstantNumberAllowAbsent,
} from "./prometheus-instant-query.js";
import {
  controlPlanePerClusterMin,
  controlPlanePerClusterTotal,
} from "./promql-aggregation.js";

export const validCertificatesPromql = controlPlanePerClusterTotal(
  "gateway_certificate_valid",
);
export const expiredCertificatesPromql = controlPlanePerClusterTotal(
  "gateway_certificate_expired",
);
export const unavailableCertificatesPromql = controlPlanePerClusterTotal(
  "gateway_certificate_unavailable",
);
export const soonestCertificateExpiryPromql = controlPlanePerClusterMin(
  "gateway_certificate_days_to_expiry_min",
);
export const certificateSourceAvailablePromql = controlPlanePerClusterMin(
  "gateway_certificate_source_available",
);

export interface CertificateHealthMetrics {
  valid_certificates: number;
  total_certificates: number;
  expired_certificates: number;
  status_unavailable: number;
  soonest_days_to_expiry: number | null;
}

export async function queryCertificateHealth(
  source: MetricsSource,
  timeoutMs: number,
): Promise<CertificateHealthMetrics> {
  const [valid, expired, unavailable, soonest, sourceAvailable] =
    await Promise.all([
      queryPrometheusInstantNumber(source, validCertificatesPromql, timeoutMs),
      queryPrometheusInstantNumber(
        source,
        expiredCertificatesPromql,
        timeoutMs,
      ),
      queryPrometheusInstantNumber(
        source,
        unavailableCertificatesPromql,
        timeoutMs,
      ),
      queryPrometheusInstantNumberAllowAbsent(
        source,
        soonestCertificateExpiryPromql,
        timeoutMs,
      ).catch(() => undefined),
      queryPrometheusInstantNumber(
        source,
        certificateSourceAvailablePromql,
        timeoutMs,
      ),
    ]);

  const total = Math.round(valid + expired + unavailable);
  if (sourceAvailable !== 1 || total <= 0) {
    throw new Error("Certificate health source is unavailable");
  }

  return {
    valid_certificates: Math.round(valid),
    total_certificates: total,
    expired_certificates: Math.round(expired),
    status_unavailable: Math.round(unavailable),
    soonest_days_to_expiry: soonest ?? null,
  };
}
