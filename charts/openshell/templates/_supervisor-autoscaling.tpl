# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

{{/* A missing supervisor autoscaling map means disabled on older releases. */}}
{{- define "openshell.supervisorAutoscalingEnabled" -}}
{{- $a := get (.Values.supervisor | default dict) "autoscaling" | default dict -}}
{{- if and (kindIs "map" $a) (get $a "enabled") -}}true{{- end -}}
{{- end }}
