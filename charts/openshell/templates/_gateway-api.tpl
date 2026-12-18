{{/* SPDX-License-Identifier: Apache-2.0 */}}

{{- define "openshell.tlsRouteApiVersion" -}}
{{- if or (.Capabilities.APIVersions.Has "gateway.networking.k8s.io/v1/TLSRoute") (not (.Capabilities.APIVersions.Has "gateway.networking.k8s.io/v1alpha2/TLSRoute")) -}}
gateway.networking.k8s.io/v1
{{- else -}}
gateway.networking.k8s.io/v1alpha2
{{- end -}}
{{- end -}}

{{- define "openshell.validateApiTlsPassthrough" -}}
{{- if and .Values.grpcRoute.enabled (eq .Values.grpcRoute.gateway.listener.protocol "TLS") -}}
{{- if .Values.server.disableTls -}}
{{- fail "API TLS passthrough requires server.disableTls=false; the OpenShell gateway terminates client TLS" -}}
{{- end -}}
{{- if .Values.grpcRoute.backendTLSPolicy.enabled -}}
{{- fail "API TLS passthrough cannot use grpcRoute.backendTLSPolicy; TLS passes directly to the OpenShell gateway" -}}
{{- end -}}
{{- if (dig "replicaRouting" "enabled" false .Values.grpcRoute) -}}
{{- fail "API TLS passthrough cannot use grpcRoute.replicaRouting; encrypted request headers are unavailable to the Gateway" -}}
{{- end -}}
{{- if not .Values.grpcRoute.hostnames -}}
{{- fail "API TLS passthrough requires grpcRoute.hostnames matching the OpenShell gateway server certificate" -}}
{{- end -}}
{{- end -}}
{{- end -}}
