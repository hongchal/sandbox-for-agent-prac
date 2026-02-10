{{/*
Expand the name of the chart.
*/}}
{{- define "agent-sandbox.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "agent-sandbox.fullname" -}}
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
{{- define "agent-sandbox.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "agent-sandbox.labels" -}}
helm.sh/chart: {{ include "agent-sandbox.chart" . }}
{{ include "agent-sandbox.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "agent-sandbox.selectorLabels" -}}
app.kubernetes.io/name: {{ include "agent-sandbox.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
API selector labels
*/}}
{{- define "agent-sandbox.api.selectorLabels" -}}
{{ include "agent-sandbox.selectorLabels" . }}
app.kubernetes.io/component: api-server
{{- end }}

{{/*
Frontend selector labels
*/}}
{{- define "agent-sandbox.frontend.selectorLabels" -}}
{{ include "agent-sandbox.selectorLabels" . }}
app.kubernetes.io/component: frontend
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "agent-sandbox.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "agent-sandbox.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Build image reference with optional registry prefix.
Usage: {{ include "agent-sandbox.image" (dict "registry" .Values.global.registry "repository" .Values.apiServer.image.repository "tag" .Values.apiServer.image.tag) }}
Result: "ghcr.io/thakicloud/agent-sandbox-api:latest" or "agent-sandbox/api-server:latest"
*/}}
{{- define "agent-sandbox.image" -}}
{{- if .registry -}}
{{- printf "%s/%s:%s" .registry .repository .tag -}}
{{- else -}}
{{- printf "%s:%s" .repository .tag -}}
{{- end -}}
{{- end }}

{{/*
Build sandbox image reference (used by Go code, passed as env var).
*/}}
{{- define "agent-sandbox.sandboxImage" -}}
{{- if .Values.global.registry -}}
{{- printf "%s/%s:%s" .Values.global.registry .Values.sandbox.defaultImage .Values.sandbox.defaultImageTag -}}
{{- else -}}
{{- printf "%s:%s" .Values.sandbox.defaultImage .Values.sandbox.defaultImageTag -}}
{{- end -}}
{{- end }}

{{/*
Database DSN
*/}}
{{- define "agent-sandbox.databaseDSN" -}}
{{- if .Values.database.external }}
{{- printf "postgres://%s:$(DB_PASSWORD)@%s:%d/%s?sslmode=disable" .Values.database.user .Values.database.host (.Values.database.port | int) .Values.database.name }}
{{- else }}
{{- printf "postgres://%s:$(DB_PASSWORD)@%s-postgresql:%d/%s?sslmode=disable" .Values.database.user (include "agent-sandbox.fullname" .) 5432 .Values.database.name }}
{{- end }}
{{- end }}
