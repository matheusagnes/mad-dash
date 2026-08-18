{{/*
Shared naming, labels and — most importantly — the ONE environment block that
every role uses.

Why one block: web, worker and scheduler are the same image doing different
things, and the single worst failure mode in a split deployment is a worker
that reads different configuration than the web tier (a different cache store,
a different queue connection, a different APP_KEY). Templating it once makes
that impossible by construction.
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

{{/*
Environment shared by every role. Secrets come from the Secret by REFERENCE,
never templated into a Deployment: a `kubectl get deploy -o yaml` is readable
by far more people than a Secret is.
*/}}
{{- define "mad-dash.env" -}}
- name: APP_ENV
  value: production
- name: APP_DEBUG
  value: "false"
- name: APP_URL
  value: {{ .Values.app.url | quote }}
- name: LOG_CHANNEL
  value: {{ .Values.app.logChannel | quote }}
- name: LOG_LEVEL
  value: {{ .Values.app.logLevel | quote }}
- name: CACHE_STORE
  value: {{ .Values.app.cacheStore | quote }}
- name: SESSION_DRIVER
  value: {{ .Values.app.sessionDriver | quote }}
- name: QUEUE_CONNECTION
  value: {{ .Values.app.queueConnection | quote }}
{{- /*
  DB_URL over DB_HOST/DB_PORT/…: one secret value instead of five, so there is
  exactly one thing to rotate and nothing to get half-right.
*/}}
- name: DB_URL
  valueFrom:
    secretKeyRef:
      name: {{ include "mad-dash.secretName" . }}
      key: DB_URL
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
- name: MD_SQLITE_ROOT
  value: /data/sqlite
- name: MD_METRICS_ENABLED
  value: {{ .Values.observability.metrics.enabled | quote }}
{{- if .Values.observability.metrics.store }}
- name: MD_METRICS_STORE
  value: {{ .Values.observability.metrics.store | quote }}
{{- end }}
- name: MD_OBSERVABILITY_TRUSTED_IPS
  value: {{ .Values.observability.trustedIps | quote }}
- name: MD_TRACING_ENABLED
  value: {{ .Values.observability.tracing.enabled | quote }}
{{- if .Values.observability.tracing.endpoint }}
- name: MD_OTLP_ENDPOINT
  value: {{ .Values.observability.tracing.endpoint | quote }}
- name: MD_TRACE_SAMPLE_RATIO
  value: {{ .Values.observability.tracing.sampleRatio | quote }}
{{- end }}
{{- /*
  Never true in the chart: migrations are a pre-upgrade Job, so N replicas
  cannot race the same migration on rollout.
*/}}
- name: MD_AUTO_MIGRATE
  value: "false"
- name: MD_FRANKENPHP_WORKERS
  value: {{ .Values.app.frankenphpWorkers | quote }}
{{- with .Values.app.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/*
Writable paths. The image runs with a read-only root filesystem, so every
directory the app writes to has to be mounted explicitly — and the split
between PERSISTENT and EPHEMERAL is the part worth getting right:

 PERSISTENT (one PVC, two subPaths — never one mount over /app/storage, which
 would shadow the framework directories the image ships):
  - /data            CSV uploads and materialized datasets, as per-organization
                     SQLite files. This is DATA: without the volume every
                     upload disappears on the next rollout.
  - /app/storage/app anything else the application writes to disk.

 EPHEMERAL (emptyDir — recreated by the entrypoint on every boot):
  - /app/storage/framework  compiled views and the file cache/session drivers,
                            neither of which is the configured default.
  - /app/storage/logs       nothing lands here: LOG_CHANNEL=json writes stderr.
  - /app/bootstrap/cache    config/route/event caches, rebuilt at boot.
  - /config, /tmp           Caddy's config dir and PHP temp files.
*/}}
{{- define "mad-dash.volumeMounts" -}}
- name: data
  mountPath: /data
  subPath: data
- name: data
  mountPath: /app/storage/app
  subPath: storage-app
- name: storage-framework
  mountPath: /app/storage/framework
- name: storage-logs
  mountPath: /app/storage/logs
- name: bootstrap-cache
  mountPath: /app/bootstrap/cache
- name: caddy-config
  mountPath: /config
- name: tmp
  mountPath: /tmp
{{- end }}

{{- define "mad-dash.volumes" -}}
- name: data
  {{- if .Values.persistence.enabled }}
  persistentVolumeClaim:
    claimName: {{ include "mad-dash.pvcName" . }}
  {{- else }}
  {{- /* Uploads and materialization are lost on every restart in this mode.
         Fine for an evaluation, never for an install people rely on. */}}
  emptyDir: {}
  {{- end }}
- name: storage-framework
  emptyDir: {}
- name: storage-logs
  emptyDir: {}
- name: bootstrap-cache
  emptyDir: {}
- name: caddy-config
  emptyDir: {}
- name: tmp
  emptyDir: {}
{{- end }}
