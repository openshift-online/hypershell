# SPDX-License-Identifier: Apache-2.0

{{- define "openshell.proxyEnabled" -}}
{{- $proxy := .Values.proxy | default dict -}}
{{- if and (hasKey $proxy "enabled") (not (kindIs "bool" $proxy.enabled)) -}}
{{- fail "proxy.enabled must be a boolean" -}}
{{- end -}}
{{- if $proxy.enabled -}}true{{- end -}}
{{- end -}}

{{- define "openshell.proxyName" -}}
{{- include "openshell.proxySuffixedName" (dict "base" (include "openshell.fullname" .) "suffix" "-proxy") -}}
{{- end -}}

{{- define "openshell.proxySuffixedName" -}}
{{- $base := .base -}}
{{- $room := sub 63 (len .suffix) | int -}}
{{- if gt (len $base) $room -}}
{{- $base = printf "%s-%s" ($base | trunc (sub $room 9 | int) | trimSuffix "-") ($base | sha256sum | trunc 8) -}}
{{- end -}}
{{- printf "%s%s" $base .suffix -}}
{{- end -}}

{{- define "openshell.proxySelectorLabels" -}}
app.kubernetes.io/name: {{ include "openshell.proxySuffixedName" (dict "base" (include "openshell.name" .) "suffix" "-proxy") }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: proxy
{{- end -}}

{{- define "openshell.proxyLabels" -}}
{{- $labels := include "openshell.labels" . | fromYaml -}}
{{- range $key, $value := (include "openshell.proxySelectorLabels" . | fromYaml) -}}
{{- $_ := set $labels $key $value -}}
{{- end -}}
{{- toYaml $labels -}}
{{- end -}}

{{- define "openshell.proxyCredentialSecret" -}}
{{- required "proxy.discovery.clientTlsSecretName is required when proxy.enabled=true" .Values.proxy.discovery.clientTlsSecretName -}}
{{- end -}}

{{- define "openshell.proxyGatewayCaSecret" -}}
{{- .Values.proxy.discovery.gatewayCaSecretName | default .Values.server.tls.certSecretName -}}
{{- end -}}

{{- define "openshell.proxyImage" -}}
{{- $image := .Values.proxy.image -}}
{{- $registry := $image.registry | default .Values.global.image.registry -}}
{{- $repository := ternary (printf "%s/%s" $registry $image.repository) $image.repository (ne $registry "") -}}
{{- if $image.digest -}}
{{- printf "%s@%s" $repository $image.digest -}}
{{- else -}}
{{- printf "%s:%s" $repository ($image.tag | default .Values.global.image.tag | default .Chart.AppVersion) -}}
{{- end -}}
{{- end -}}

{{- define "openshell.proxyGatewayName" -}}
{{- .Values.proxy.gateway.name | default (include "openshell.proxySuffixedName" (dict "base" (include "openshell.fullname" .) "suffix" "-apps")) -}}
{{- end -}}

{{- define "openshell.proxyDomain" -}}
{{- $app := include "openshell.appListenerConfig" . | fromYaml -}}
{{- $origin := urlParse (required "proxy.enabled requires supervisor app_listener.base_url" (get $app "base_url")) -}}
{{- if or (ne $origin.scheme "https") (not $origin.hostname) $origin.userinfo $origin.query $origin.fragment (not (has $origin.path (list "" "/"))) -}}
{{- fail "proxy.enabled requires an HTTPS app_listener.base_url origin" -}}
{{- end -}}
{{- lower $origin.hostname -}}
{{- end -}}

{{- define "openshell.proxyGatewayPort" -}}
{{- if ne .Values.proxy.gateway.port nil -}}
{{- .Values.proxy.gateway.port -}}
{{- else -}}
{{- $app := include "openshell.appListenerConfig" . | fromYaml -}}
{{- $origin := urlParse (get $app "base_url") -}}
{{- regexFind ":[0-9]+$" $origin.host | trimPrefix ":" | default "443" -}}
{{- end -}}
{{- end -}}

{{- define "openshell.proxySupervisorSelectorLabels" -}}
{{- if include "openshell.supervisorEnabled" . -}}
{{- include "openshell.supervisorSelectorLabels" . -}}
{{- else -}}
{{- $kubernetes := include "openshell.effectiveKubernetesConfig" . | fromYaml -}}
openshell.ai/component: supervisor
openshell.ai/gateway-id: {{ get $kubernetes "gateway_id" | quote }}
{{- end -}}
{{- end -}}

{{- define "openshell.proxySupervisorNamespaces" -}}
{{- if include "openshell.supervisorEnabled" . -}}
matchLabels:
  kubernetes.io/metadata.name: {{ .Release.Namespace | quote }}
{{- else -}}
{{- $kubernetes := include "openshell.effectiveKubernetesConfig" . | fromYaml -}}
{{- include "openshell.supervisorSandboxNamespaces" (dict "kubernetes" $kubernetes) -}}
{{- end -}}
{{- end -}}

{{- define "openshell.validateProxy" -}}
{{- if (include "openshell.proxyEnabled" .) -}}
{{- $app := include "openshell.appListenerConfig" . | fromYaml -}}
{{- if not (get $app "enabled") -}}
{{- fail "proxy.enabled requires supervisor app_listener.enabled=true" -}}
{{- end -}}
{{- if ne (include "openshell.gatewayClientCaEnabled" .) "true" -}}
{{- fail "proxy.enabled requires gateway TLS and client certificate verification" -}}
{{- end -}}
{{- $domain := include "openshell.proxyDomain" . -}}
{{- if not (regexMatch `^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$` $domain) -}}
{{- fail "proxy.enabled requires a DNS application base_url hostname" -}}
{{- end -}}
{{- $credential := include "openshell.proxyCredentialSecret" . -}}
{{- if has $credential (list .Values.server.tls.certSecretName .Values.server.tls.clientTlsSecretName) -}}
{{- fail "proxy must use a dedicated discovery identity, not the gateway server or shared client TLS Secret" -}}
{{- end -}}
{{- $discovery := .Values.proxy.discovery -}}
{{- if or (eq $discovery.allWorkspaces (not (empty $discovery.workspaces))) (gt (len $discovery.workspaces) 64) (ne (len (uniq $discovery.workspaces)) (len $discovery.workspaces)) -}}
{{- fail "proxy.discovery requires allWorkspaces=true with workspaces=[], or 1–64 distinct workspaces" -}}
{{- end -}}
{{- range $discovery.workspaces -}}
{{- if or (gt (len .) 63) (not (regexMatch `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$` .)) -}}
{{- fail "proxy.discovery.workspaces must contain valid workspace names" -}}
{{- end -}}
{{- end -}}
{{- if and $discovery.gatewayEndpoint (not (hasPrefix "https://" $discovery.gatewayEndpoint)) -}}{{- fail "proxy.discovery.gatewayEndpoint must use HTTPS" -}}{{- end -}}
{{- range $name, $value := dict "listenPort" .Values.proxy.listenPort "readinessPort" .Values.proxy.readinessPort "service.port" .Values.proxy.service.port "gateway.port" (include "openshell.proxyGatewayPort" .) -}}
{{- if or (not (regexMatch `^[0-9]+$` (toString $value))) (lt (int $value) 1) (gt (int $value) 65535) -}}{{- fail (printf "proxy.%s must be a port between 1 and 65535" $name) -}}{{- end -}}
{{- end -}}
{{- if or (lt (int .Values.proxy.listenPort) 1024) (lt (int .Values.proxy.readinessPort) 1024) (eq (int .Values.proxy.listenPort) (int .Values.proxy.readinessPort)) (eq (int .Values.proxy.listenPort) 19901) (eq (int .Values.proxy.readinessPort) 19901) -}}
{{- fail "proxy listen/readiness ports must be distinct unprivileged ports and differ from admin port 19901" -}}
{{- end -}}
{{- range $name, $value := dict "replicas" .Values.proxy.replicas "concurrency" .Values.proxy.concurrency "maxConnections" .Values.proxy.maxConnections "routing.maxRoutes" .Values.proxy.routing.maxRoutes "routing.maxConnectionsPerHost" .Values.proxy.routing.maxConnectionsPerHost "routing.maxLeaseSecs" .Values.proxy.routing.maxLeaseSecs -}}
{{- if or (not (regexMatch `^[0-9]+$` (toString $value))) (lt (int $value) 1) -}}{{- fail (printf "proxy.%s must be a positive integer" $name) -}}{{- end -}}
{{- end -}}
{{- if .Values.proxy.autoscaling.enabled -}}
{{- if or (lt (int .Values.proxy.autoscaling.minReplicas) 1) (lt (int .Values.proxy.autoscaling.maxReplicas) (int .Values.proxy.autoscaling.minReplicas)) (lt (int .Values.proxy.autoscaling.targetCPUUtilizationPercentage) 1) (not (dig "requests" "cpu" "" .Values.proxy.resources)) -}}
{{- fail "proxy autoscaling requires positive replica/CPU targets, maxReplicas >= minReplicas, and a CPU request" -}}
{{- end -}}
{{- end -}}
{{- if .Values.proxy.gateway.enabled -}}
{{- if and (not .Values.proxy.gateway.create) (not .Values.proxy.gateway.name) -}}{{- fail "proxy.gateway.name is required for an existing Gateway" -}}{{- end -}}
{{- if and .Values.proxy.gateway.create .Values.proxy.gateway.namespace (ne .Values.proxy.gateway.namespace .Release.Namespace) -}}{{- fail "a chart-created application Gateway must use the release namespace" -}}{{- end -}}
{{- if and .Values.proxy.gateway.create .Values.grpcRoute.enabled .Values.grpcRoute.gateway.create (eq (include "openshell.proxyGatewayName" .) (include "openshell.grpcRouteGatewayName" .)) -}}{{- fail "chart-created application and API Gateways must have different names" -}}{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
