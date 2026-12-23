{{/*
Expand the name of the chart.
*/}}
{{- define "chart.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Resolve a sidecar image with legacy overrides taking precedence.
*/}}
{{- define "chart.sidecarImage" -}}
{{- $image := .image -}}
{{- $repository := "" -}}
{{- $tag := "" -}}
{{- if $image.image -}}
{{- $repository = $image.image.repository -}}
{{- $tag = $image.image.tag -}}
{{- end -}}
{{- if hasKey $image "tag" -}}
{{- $tag = $image.tag -}}
{{- end -}}
{{- if hasKey $image "repository" -}}
{{- $repository = $image.repository -}}
{{- if $image.registry -}}
{{- $repository = printf "%v/%v" $image.registry (trimPrefix "/" $repository) -}}
{{- else if hasPrefix "/" $repository -}}
{{- $repository = printf "%v%v" .baseRepo $repository -}}
{{- end -}}
{{- else if $image.registry -}}
{{- $repository = printf "%v/%v" $image.registry (join "/" (rest (splitList "/" $repository))) -}}
{{- else if hasPrefix "mcr.microsoft.com/" $repository -}}
{{- $repository = printf "%v%v" .baseRepo (trimPrefix "mcr.microsoft.com" $repository) -}}
{{- end -}}
{{- printf "%v:%v" $repository $tag -}}
{{- end -}}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "chart.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "chart.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "chart.labels" -}}
helm.sh/chart: {{ include "chart.chart" . }}
{{ include "chart.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- range $key, $value := omit (.Values.commonLabels | default dict)
    "app" "app.kubernetes.io/component" "helm.sh/chart"
    "app.kubernetes.io/name" "app.kubernetes.io/instance"
    "app.kubernetes.io/version" "app.kubernetes.io/managed-by" }}
{{ $key | quote }}: {{ $value | quote }}
{{- end }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "chart.selectorLabels" -}}
app.kubernetes.io/name: {{ include "chart.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "chart.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "chart.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Generate nodeAffinity with mandatory OS/arch constraints.
This ensures the CSI driver only runs on supported platforms while allowing
users to add their own node selection criteria.
*/}}
{{- define "chart.nodeAffinity" -}}
nodeAffinity:
  {{- if and .Values.daemonset.nodeAffinity .Values.daemonset.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution }}
  requiredDuringSchedulingIgnoredDuringExecution:
    nodeSelectorTerms:
    {{- range .Values.daemonset.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms }}
    - matchExpressions:
      {{- if .matchExpressions }}
      {{- range .matchExpressions }}
      - key: {{ .key }}
        operator: {{ .operator }}
        values: {{- toYaml .values | nindent 10 }}
      {{- end }}
      {{- end }}
      # Add mandatory OS/arch constraints to each term
      - key: kubernetes.io/os
        operator: In
        values:
        - linux
      - key: kubernetes.io/arch
        operator: In
        values:
        - amd64
        - arm64
      {{- if .matchFields }}
      matchFields:
      {{- range .matchFields }}
      - key: {{ .key }}
        operator: {{ .operator }}
        values: {{- toYaml .values | nindent 10 }}
      {{- end }}
      {{- end }}
    {{- end }}
  {{- else }}
  requiredDuringSchedulingIgnoredDuringExecution:
    nodeSelectorTerms:
    # Default mandatory constraints when no required nodeAffinity is provided
    - matchExpressions:
      - key: kubernetes.io/os
        operator: In
        values:
        - linux
      - key: kubernetes.io/arch
        operator: In
        values:
        - amd64
        - arm64
  {{- end }}
  {{- if and .Values.daemonset.nodeAffinity .Values.daemonset.nodeAffinity.preferredDuringSchedulingIgnoredDuringExecution }}
  preferredDuringSchedulingIgnoredDuringExecution:
  {{- toYaml .Values.daemonset.nodeAffinity.preferredDuringSchedulingIgnoredDuringExecution | nindent 4 }}
  {{- end }}
{{- end }}
