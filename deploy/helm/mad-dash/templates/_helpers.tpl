{{/*
The names, the labels and the environment. All the roles are one image with one environment:
a worker with another APP_KEY or another database than the server would be the worst failure.
*/}}

{{- define "mad-dash.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "mad-dash.fullname" -}}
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

{{- define "mad-dash.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "mad-dash.labels" -}}
helm.sh/chart: {{ include "mad-dash.chart" . }}
{{ include "mad-dash.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: mad-dash
{{- end }}

{{- define "mad-dash.selectorLabels" -}}
app.kubernetes.io/name: {{ include "mad-dash.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "mad-dash.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "mad-dash.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "mad-dash.image" -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) }}
{{- end }}

{{- define "mad-dash.secretName" -}}
{{- default (printf "%s-secrets" (include "mad-dash.fullname" .)) .Values.secrets.existingSecret }}
{{- end }}

{{- define "mad-dash.pvcName" -}}
{{- default (printf "%s-data" (include "mad-dash.fullname" .)) .Values.persistence.existingClaim }}
{{- end }}

{{- define "mad-dash.lakePvcName" -}}
{{- default (printf "%s-lake" (include "mad-dash.fullname" .)) .Values.lake.persistence.existingClaim }}
{{- end }}

{{/*
Secrets come from the Secret by reference: more people can read a Deployment than a Secret.
*/}}
{{- define "mad-dash.env" -}}
- name: APP_URL
  value: {{ .Values.app.url | quote }}
- name: LOG_FORMAT
  value: {{ .Values.app.logFormat | quote }}
- name: LOG_LEVEL
  value: {{ .Values.app.logLevel | quote }}
- name: DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: DATABASE_URL
- name: APP_KEY
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: APP_KEY
- name: MD_EMBED_SECRET
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: MD_EMBED_SECRET
      optional: true
- name: MD_EMBED_PREVIOUS_SECRET
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: MD_EMBED_PREVIOUS_SECRET
      optional: true
- name: MD_METRICS_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: MD_METRICS_TOKEN
      optional: true
- name: MD_PROBE_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: MD_PROBE_TOKEN
      optional: true
- name: MD_BLOCK_PRIVATE_NETWORKS
  value: {{ .Values.app.blockPrivateNetworks | quote }}
- name: MD_EXPOSE_DRIVER_ERRORS
  value: {{ .Values.app.exposeDriverErrors | quote }}
- name: MD_TRUSTED_PROXIES
  value: {{ .Values.app.trustedProxies | quote }}
- name: MD_METRICS_ENABLED
  value: {{ .Values.observability.metrics.enabled | quote }}
- name: MD_OBSERVABILITY_TRUSTED_IPS
  value: {{ .Values.observability.trustedIps | quote }}
{{- with .Values.observability.tracing.endpoint }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ . | quote }}
- name: OTEL_TRACES_SAMPLER
  value: parentbased_traceidratio
- name: OTEL_TRACES_SAMPLER_ARG
  value: {{ $.Values.observability.tracing.sampleRatio | quote }}
{{- end }}
{{- if .Values.lake.enabled }}
- name: MD_LAKE_SOCKET
  value: /data/lake/engine.sock
{{- end }}
{{- with .Values.app.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/*
The only paths that are written: /data has the spreadsheets that people sent and the copies of
the models, and SQLite needs a temporary directory.
*/}}
{{- define "mad-dash.volumeMounts" -}}
- name: data
  mountPath: /data
- name: tmp
  mountPath: /tmp
{{- if .Values.lake.enabled }}
- name: lake
  mountPath: /data/lake
{{- end }}
{{- end }}

{{/*
The server and the engine of the lake talk through a socket in a folder, which only works in one
node. So every pod goes to the one where the engine is.
*/}}
{{- define "mad-dash.affinity" -}}
{{- $affinity := deepCopy (default dict .affinity) }}
{{- if .root.Values.lake.enabled }}
{{- $labels := merge (dict "app.kubernetes.io/component" "lake") (include "mad-dash.selectorLabels" .root | fromYaml) }}
{{- $near := dict "topologyKey" "kubernetes.io/hostname" "labelSelector" (dict "matchLabels" $labels) }}
{{- $_ := set $affinity "podAffinity" (dict "requiredDuringSchedulingIgnoredDuringExecution" (list $near)) }}
{{- end }}
{{- with $affinity }}
{{- toYaml . }}
{{- end }}
{{- end }}

{{- define "mad-dash.volumes" -}}
- name: data
  {{- if .Values.persistence.enabled }}
  persistentVolumeClaim:
    claimName: {{ include "mad-dash.pvcName" . }}
  {{- else }}
  emptyDir: {}
  {{- end }}
- name: tmp
  emptyDir: {}
{{- if .Values.lake.enabled }}
- name: lake
  persistentVolumeClaim:
    claimName: {{ include "mad-dash.lakePvcName" . }}
{{- end }}
{{- end }}

{{/*
Every pod migrates before it starts, so none runs over an older schema. The command holds a
lock in the database: pods that start together do not migrate twice.
*/}}
{{- define "mad-dash.migrate" -}}
{{- if .Values.migrations.enabled -}}
initContainers:
  - name: migrate
    image: {{ include "mad-dash.image" . }}
    imagePullPolicy: {{ .Values.image.pullPolicy }}
    args: ["migrate", "--force"]
    securityContext:
      {{- toYaml .Values.securityContext | nindent 6 }}
    env:
      {{- include "mad-dash.env" . | nindent 6 }}
    {{- with .Values.app.extraEnvFrom }}
    envFrom:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    resources:
      {{- toYaml .Values.migrations.resources | nindent 6 }}
    volumeMounts:
      {{- include "mad-dash.volumeMounts" . | nindent 6 }}
{{- end }}
{{- end }}
