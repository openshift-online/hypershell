# SPDX-FileCopyrightText: Copyright (c) 2025-2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

{{/*
Whether the chart renders a HorizontalPodAutoscaler for the gateway workload.
A missing autoscaling map (for example `helm upgrade --reuse-values` from a
release that predates these values) means disabled.
*/}}
{{- define "openshell.autoscalingEnabled" -}}
{{- $autoscaling := .Values.autoscaling | default dict -}}
{{- if and (kindIs "map" $autoscaling) (get $autoscaling "enabled") -}}true{{- end -}}
{{- end }}

{{/*
Largest replica count the chart can run: autoscaling.maxReplicas when the
HPA is enabled, otherwise replicaCount.
*/}}
{{- define "openshell.maxReplicas" -}}
{{- if eq (include "openshell.autoscalingEnabled" .) "true" -}}
{{- int (get .Values.autoscaling "maxReplicas" | default 1) -}}
{{- else -}}
{{- int (default 1 .Values.replicaCount) -}}
{{- end -}}
{{- end }}

{{/*
Fewest gateway replicas the chart runs: autoscaling.minReplicas when the HPA
is enabled, otherwise replicaCount.
*/}}
{{- define "openshell.minReplicas" -}}
{{- if eq (include "openshell.autoscalingEnabled" .) "true" -}}
{{- int (get .Values.autoscaling "minReplicas" | default 1) -}}
{{- else -}}
{{- int (default 1 .Values.replicaCount) -}}
{{- end -}}
{{- end }}

{{/*
Name of the value that sets the fewest replicas, for error messages.
*/}}
{{- define "openshell.minReplicasSource" -}}
{{- ternary "autoscaling.minReplicas" "replicaCount" (eq (include "openshell.autoscalingEnabled" .) "true") -}}
{{- end }}

{{/*
Name of the value that sets the largest replica count, for error messages.
*/}}
{{- define "openshell.maxReplicasSource" -}}
{{- ternary "autoscaling.maxReplicas" "replicaCount" (eq (include "openshell.autoscalingEnabled" .) "true") -}}
{{- end }}

{{/* The provider is shared by validation, rendering, and pool bounds. */}}
{{- define "openshell.autoscalingProvider" -}}
{{- if kindIs "map" . -}}{{- get . "provider" | default "hpa" -}}{{- else -}}hpa{{- end -}}
{{- end }}

{{/* Capacity targets apply only when a shared supervisor pool exists. */}}
{{- define "openshell.capacityScalingEnabled" -}}
{{- $settings := .settings | default dict -}}
{{- if and (include "openshell.supervisorEnabled" .root) (hasKey $settings "targetCapacityUtilizationPercentage") (ne (get $settings "targetCapacityUtilizationPercentage") nil) -}}true{{- end -}}
{{- end }}

{{/* Component data keeps gateway/supervisor choices out of the renderers. */}}
{{- define "openshell.autoscalingComponents" -}}
{{- $gateway := .Values.autoscaling | default dict -}}
{{- $supervisor := get (.Values.supervisor | default dict) "autoscaling" | default dict -}}
{{- toYaml (list
  (dict "component" "gateway" "name" (include "openshell.fullname" .)
    "scope" "autoscaling" "resourceScope" "resources" "settings" $gateway
    "resources" (.Values.resources | default dict) "containerName" "openshell-gateway"
    "enabled" (eq (include "openshell.autoscalingEnabled" .) "true")
    "provider" (include "openshell.autoscalingProvider" $gateway)
    "sharedSupervisor" false
    "kind" (ternary "Deployment" "StatefulSet" (eq (include "openshell.workloadKind" .) "deployment")))
  (dict "component" "supervisor" "name" (include "openshell.supervisorName" .)
    "scope" "supervisor.autoscaling" "resourceScope" "supervisor.resources" "settings" $supervisor
    "resources" (.Values.supervisor.resources | default dict) "containerName" "supervisor"
    "enabled" (eq (include "openshell.supervisorAutoscalingEnabled" .) "true")
    "provider" (include "openshell.autoscalingProvider" $supervisor)
    "sharedSupervisor" true "kind" "Deployment")) -}}
{{- end }}

{{- define "openshell.isPositiveMemoryQuantity" -}}
{{- $value := toString . -}}
{{- if and (regexMatch "^[+]?([0-9]+([.][0-9]*)?|[.][0-9]+)([KMGTPE]i|[numkMGTPE]|[eE][+-]?[0-9]+)?$" $value) (regexMatch "[1-9]" (regexFind "^[+]?[0-9.]*" $value)) -}}true{{- end -}}
{{- end }}

{{/* Validate both providers and components once per validateValues call. */}}
{{- define "openshell.validateAutoscalers" -}}
{{- $root := . -}}
{{- $usesKeda := false -}}
{{- range $c := include "openshell.autoscalingComponents" . | fromYamlArray -}}
{{- $a := $c.settings -}}
{{- if not (kindIs "map" $a) -}}
{{- fail (printf "%s must be a map" $c.scope) -}}
{{- end -}}
{{- if and (hasKey $a "enabled") (not (kindIs "invalid" $a.enabled)) (not (kindIs "bool" $a.enabled)) -}}
{{- fail (printf "%s.enabled must be a boolean" $c.scope) -}}
{{- end -}}
{{- if $c.enabled -}}
{{- if not (has $c.provider (list "hpa" "keda")) -}}
{{- fail (printf "%s.provider must be hpa or keda" $c.scope) -}}
{{- end -}}
{{- if and $c.sharedSupervisor (or (not (include "openshell.supervisorEnabled" $root)) (include "openshell.supervisorNodeTopology" $root)) -}}
{{- fail (printf "%s.enabled requires supervisor_topology = gateway" $c.scope) -}}
{{- end -}}
{{- if not (and (hasKey $a "minReplicas") (hasKey $a "maxReplicas")) -}}
{{- fail (printf "%s.minReplicas and %s.maxReplicas are not set; use --reset-then-reuse-values or set all %s values explicitly" $c.scope $c.scope $c.scope) -}}
{{- end -}}
{{- $min := include "openshell.wholeNumber" $a.minReplicas -}}
{{- $max := include "openshell.wholeNumber" $a.maxReplicas -}}
{{- if or (eq $min "") (lt (int64 $min) 1) -}}
{{- fail (printf "%s.minReplicas must be an integer of at least 1" $c.scope) -}}
{{- end -}}
{{- if or (eq $max "") (lt (int64 $max) (int64 $min)) -}}
{{- fail (printf "%s.maxReplicas must be an integer greater than or equal to minReplicas" $c.scope) -}}
{{- end -}}
{{- if and $a.targetMemoryAverageValue $a.targetMemoryUtilizationPercentage -}}
{{- fail "choose targetMemoryAverageValue or targetMemoryUtilizationPercentage, not both" -}}
{{- end -}}
{{- range $resource, $field := dict "cpu" "targetCPUUtilizationPercentage" "memory" "targetMemoryUtilizationPercentage" -}}
{{- $value := get $a $field -}}
{{- if and (hasKey $a $field) (not (kindIs "invalid" $value)) -}}
{{- $whole := include "openshell.wholeNumber" $value -}}
{{- if or (eq $whole "") (lt (int64 $whole) 1) -}}
{{- fail (printf "%s.%s must be a positive integer" $c.scope $field) -}}
{{- end -}}
{{- if ne (include "openshell.hasPositiveRequest" (dict "resources" $c.resources "name" $resource)) "true" -}}
{{- fail (printf "%s.%s requires a positive %s.requests.%s (or %s.limits.%s)" $c.scope $field $c.resourceScope $resource $c.resourceScope $resource) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (hasKey $a "targetMemoryAverageValue") (not (kindIs "invalid" $a.targetMemoryAverageValue)) -}}
{{- if ne (include "openshell.isPositiveMemoryQuantity" $a.targetMemoryAverageValue) "true" -}}
{{- fail (printf "%s.targetMemoryAverageValue must be a positive Kubernetes memory quantity, such as 512Mi" $c.scope) -}}
{{- end -}}
{{- end -}}
{{- if eq $c.provider "keda" -}}
{{- $usesKeda = true -}}
{{- if ne $c.kind "Deployment" -}}
{{- fail "KEDA autoscaling requires workload.kind = deployment" -}}
{{- end -}}
{{- if or $c.sharedSupervisor (include "openshell.capacityScalingEnabled" (dict "root" $root "settings" $a)) -}}
{{- $target := include "openshell.wholeNumber" (get $a "targetCapacityUtilizationPercentage") -}}
{{- if or (eq $target "") (lt (int64 $target) 1) (gt (int64 $target) 100) -}}
{{- fail (printf "%s.targetCapacityUtilizationPercentage must be an integer between 1 and 100" $c.scope) -}}
{{- end -}}
{{- else if not (or $a.targetCPUUtilizationPercentage $a.targetMemoryUtilizationPercentage $a.targetMemoryAverageValue) -}}
{{- fail (printf "%s requires at least one CPU, memory, or capacity target" $c.scope) -}}
{{- end -}}
{{- if $a.metrics -}}
{{- fail "autoscaling.metrics is supported only by the hpa provider" -}}
{{- end -}}
{{- else if not (or $a.targetCPUUtilizationPercentage $a.targetMemoryUtilizationPercentage $a.targetMemoryAverageValue $a.metrics) -}}
{{- fail (printf "%s.enabled requires at least one metric target" $c.scope) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $usesKeda -}}
{{- if not (include "openshell.metricsEnabled" .) -}}
{{- fail "KEDA autoscaling requires metrics.enabled = true" -}}
{{- end -}}
{{- $keda := .Values.keda -}}
{{- if not (regexMatch "^https?://[^[:space:]]+$" $keda.prometheus.serverAddress) -}}
{{- fail "keda.prometheus.serverAddress must be a Prometheus HTTP(S) URL" -}}
{{- end -}}
{{- range $name, $value := dict "keda.pollingInterval" $keda.pollingInterval "keda.prometheus.snapshotMaxAgeSeconds" $keda.prometheus.snapshotMaxAgeSeconds -}}
{{- $whole := include "openshell.wholeNumber" $value -}}
{{- if or (eq $whole "") (lt (int64 $whole) 1) -}}
{{- fail (printf "%s must be a positive integer" $name) -}}
{{- end -}}
{{- end -}}
{{/* A stale successful observation must expire before a second removal. */}}
{{- $gateway := get (.Values.gatewayConfig | default dict) "openshell.gateway" | default dict -}}
{{- $settle := 30 -}}
{{- if and (hasKey $gateway "membership_settle_secs") (ne (get $gateway "membership_settle_secs") nil) -}}
{{- $whole := include "openshell.wholeNumber" (get $gateway "membership_settle_secs") -}}
{{- if or (eq $whole "") (lt (int64 $whole) 0) (gt (int64 $whole) 4294967295) -}}
{{- fail "gatewayConfig.openshell.gateway.membership_settle_secs must be an integer between 0 and 4294967295" -}}
{{- end -}}
{{- $settle = int64 $whole -}}
{{- end -}}
{{- $minimumPeriod := add (max 30 $settle) (int64 $keda.prometheus.snapshotMaxAgeSeconds) (mul 2 (int64 $keda.pollingInterval)) -}}
{{- range $c := include "openshell.autoscalingComponents" . | fromYamlArray -}}
{{- if and $c.enabled (eq $c.provider "keda") -}}
{{- $down := get ($c.settings.behavior | default dict) "scaleDown" | default dict -}}
{{- if ne (get $down "selectPolicy" | default "Max") "Disabled" -}}
{{- $policies := get $down "policies" | default list -}}
{{- if or (not (kindIs "slice" $policies)) (ne (len $policies) 1) -}}
{{- fail (printf "%s.behavior.scaleDown requires exactly one Pods policy with value 1 for KEDA membership safety, or selectPolicy: Disabled" $c.scope) -}}
{{- end -}}
{{- $policy := first $policies -}}
{{- if or (ne $policy.type "Pods") (ne (include "openshell.wholeNumber" $policy.value) "1") -}}
{{- fail (printf "%s.behavior.scaleDown must remove at most one Pod per period for KEDA membership safety" $c.scope) -}}
{{- end -}}
{{- $period := include "openshell.wholeNumber" $policy.periodSeconds -}}
{{- if or (eq $period "") (lt (int64 $period) $minimumPeriod) -}}
{{- fail (printf "%s.behavior.scaleDown.policies[0].periodSeconds must be at least %d (max(30 seconds for membership expiry, membership_settle_secs) + snapshotMaxAgeSeconds + twice pollingInterval)" $c.scope $minimumPeriod) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $name, $value := $keda.prometheus.metricLabels -}}
{{- if or (not (regexMatch "^[a-zA-Z_][a-zA-Z0-9_]*$" $name)) (has $name (list "namespace" "openshell_release")) (not (kindIs "string" $value)) -}}
{{- fail "keda.prometheus.metricLabels requires string-valued Prometheus labels other than namespace or openshell_release" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end }}

{{/* KEDA uses the HPA name as a label. Preserve short names and hash long ones. */}}
{{- define "openshell.kedaHpaName" -}}
{{- $name := printf "keda-hpa-%s" . -}}
{{- if gt (len $name) 63 -}}
{{- printf "%s-%s" ($name | trunc 54 | trimSuffix "-") ($name | sha256sum | trunc 8) -}}
{{- else -}}{{ $name }}{{- end -}}
{{- end }}

{{/*
"true" when the container request Kubernetes uses for one resource is positive.
That request is resources.requests.<name> when the key is present, even as
null, which the chart renders and Kubernetes stores as zero. Otherwise it is
resources.limits.<name>, which Kubernetes copies only into an absent request.
Helm cannot parse quantities, so the number before any suffix or exponent must
be unsigned or "+" and contain a nonzero digit: 0, 0m, 0Mi, 0.0 and 0e3 are
zero.
*/}}
{{- define "openshell.hasPositiveRequest" -}}
{{- $resources := .resources | default dict -}}
{{- $requests := $resources.requests | default dict -}}
{{- $limits := $resources.limits | default dict -}}
{{- $value := ternary (get $requests .name) (get $limits .name) (hasKey $requests .name) -}}
{{- if and (not (kindIs "invalid" $value)) (regexMatch "^[+]?[0-9.]*[1-9]" (toString $value)) -}}true{{- end -}}
{{- end }}
