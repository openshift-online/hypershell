{{/* SPDX-License-Identifier: Apache-2.0 */}}

{{- define "openshell.kedaMetricScope" -}}
{{- $extra := "" -}}
{{- range $name, $value := .Values.keda.prometheus.metricLabels -}}
{{- $extra = printf "%s,%s=%q" $extra $name $value -}}
{{- end -}}
{{- printf "namespace=%q,openshell_release=%q%s" .Release.Namespace .Release.Name $extra -}}
{{- end }}

{{- define "openshell.kedaFreshSnapshot" -}}
{{- $metric := printf "%s{%s}" .metric (include "openshell.kedaMetricScope" .root) -}}
{{- printf "((time() - %s < %v) and (%s > 0))" $metric .root.Values.keda.prometheus.snapshotMaxAgeSeconds $metric -}}
{{- end }}

{{- define "openshell.kedaCapacityQuery" -}}
{{- $scope := include "openshell.kedaMetricScope" .root -}}
{{- $fresh := include "openshell.kedaFreshSnapshot" (dict "root" .root "metric" "openshell_server_supervisor_pool_snapshot_timestamp_seconds") -}}
{{- $numerator := ternary "members" "allocated_slots" (eq .component "gateway") -}}
{{- $denominator := ternary "max_members_per_gateway" "max_instances_per_member" (eq .component "gateway") -}}
{{- printf "max((openshell_server_supervisor_pool_%s{%s} / (openshell_server_supervisor_pool_%s{%s} > 0)) and on(job, instance) %s)" $numerator $scope $denominator $scope $fresh -}}
{{- end }}

{{/*
A Value metric of one, with target one, tells the HPA to retain its current
replica count without asking Prometheus for Deployment state. Zero releases
that hold; the separate AverageValue capacity trigger still sets demand and
can request scale-up while this guard holds. Dedicated supervisors need only
gateway membership. Shared topologies always check that live membership can
spare one member, even without a capacity trigger. The HPA removes at most one
Pod per window.
Missing or stale observations return no series, blocking scale-in as an HPA
metric error while other triggers can still request scale-up.
*/}}
{{- define "openshell.kedaDownscaleGuardQuery" -}}
{{- $scope := include "openshell.kedaMetricScope" .root -}}
{{- $poolFresh := include "openshell.kedaFreshSnapshot" (dict "root" .root "metric" "openshell_server_supervisor_pool_snapshot_timestamp_seconds") -}}
{{- $gatewayFresh := include "openshell.kedaFreshSnapshot" (dict "root" .root "metric" "openshell_server_gateway_membership_snapshot_timestamp_seconds") -}}
{{- $gatewayStable := printf "min(openshell_server_gateway_membership_stable{%s} and on(job, instance) %s)" $scope $gatewayFresh -}}
{{- if and (eq .component "gateway") (not (include "openshell.supervisorEnabled" .root)) -}}
{{/* Dedicated supervisors have no shared pool observations. */}}
{{- $members := printf "min(openshell_server_gateway_members{%s} and on(job, instance) %s)" $scope $gatewayFresh -}}
{{- printf "1 - ((%s > bool 0) * (%s > bool 1))" $gatewayStable $members -}}
{{- else -}}
{{- $settled := printf "min(openshell_server_supervisor_pool_downscale_safe{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- $members := printf "min(openshell_server_supervisor_pool_members{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- $load := printf "max(openshell_server_supervisor_pool_allocated_slots{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- $limit := printf "min(openshell_server_supervisor_pool_max_instances_per_member{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- if eq .component "gateway" -}}
{{- $load = printf "max(openshell_server_supervisor_pool_members{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- $members = printf "min(openshell_server_gateway_members{%s} and on(job, instance) %s)" $scope $gatewayFresh -}}
{{- $limit = printf "min(openshell_server_supervisor_pool_max_members_per_gateway{%s} and on(job, instance) %s)" $scope $poolFresh -}}
{{- end -}}
{{- printf "1 - ((%s > bool 0) * (%s > bool 0) * (%s > bool 1) * (%s > bool 0) * (%s <= bool ((%s - 1) * %s)))" $settled $gatewayStable $members $limit $load $members $limit -}}
{{- end }}
{{- end }}
