{{/* Chart name, truncated for label values. */}}
{{- define "platypus.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* Fully qualified name: the release name when it already contains the chart name. */}}
{{- define "platypus.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "platypus.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "platypus.selectorLabels" -}}
app.kubernetes.io/name: {{ include "platypus.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "platypus.labels" -}}
helm.sh/chart: {{ include "platypus.chart" . }}
{{ include "platypus.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | replace "+" "_" | trunc 63 | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: platypus
{{- end -}}

{{- define "platypus.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "platypus.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "platypus.image" -}}
{{- if .Values.image.digest -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) -}}
{{- end -}}
{{- end -}}

{{/* "true" when the server serves plain HTTP behind a TLS-terminating proxy. */}}
{{- define "platypus.listenPlain" -}}
{{- $v := toString .Values.server.listenPlain -}}
{{- if eq $v "auto" -}}
{{- ternary "true" "false" (or .Values.ingress.enabled .Values.httpRoute.enabled) -}}
{{- else -}}
{{- ternary "true" "false" (eq $v "true") -}}
{{- end -}}
{{- end -}}

{{/* --trusted-proxy, comma-separated; empty trusts no proxy. */}}
{{- define "platypus.trustedProxies" -}}
{{- $v := .Values.server.trustedProxies -}}
{{- if kindIs "string" $v -}}
{{- if and (eq $v "auto") (or .Values.ingress.enabled .Values.httpRoute.enabled) -}}
10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,100.64.0.0/10,fc00::/7
{{- end -}}
{{- else -}}
{{- join "," $v -}}
{{- end -}}
{{- end -}}

{{/* host:port agents dial. */}}
{{- define "platypus.externalAddr" -}}
{{- if .Values.externalAddr -}}
{{- .Values.externalAddr -}}
{{- else if .Values.hostname -}}
{{- printf "%s:443" .Values.hostname -}}
{{- else -}}
{{- printf "%s.%s.svc.cluster.local:%d" (include "platypus.fullname" .) .Release.Namespace (int .Values.service.port) -}}
{{- end -}}
{{- end -}}

{{- define "platypus.kekSecretName" -}}
{{- default (printf "%s-kek" (include "platypus.fullname" .)) .Values.kek.existingSecret -}}
{{- end -}}

{{- define "platypus.secretsName" -}}
{{- default (printf "%s-secrets" (include "platypus.fullname" .)) .Values.secrets.existingSecret -}}
{{- end -}}

{{/*
"true" when the server runs as one replica of a cluster (--cluster):
replicaCount > 1 or cluster.enabled. It then needs PostgreSQL and s3,
which platypus.checkCluster enforces.
*/}}
{{- define "platypus.cluster" -}}
{{- if or (gt (int .Values.replicaCount) 1) .Values.cluster.enabled -}}true{{- end -}}
{{- end -}}

{{- define "platypus.replicaSecretName" -}}
{{- default (printf "%s-replica" (include "platypus.fullname" .)) .Values.cluster.existingSecret -}}
{{- end -}}

{{/*
Refuses a multi-replica deployment on storage that is not shared: the
replicas share one PostgreSQL database and one S3 bucket. A database URL
in secrets.existingSecret cannot be checked here; the server itself
refuses to start without one.
*/}}
{{- define "platypus.checkCluster" -}}
{{- if eq (include "platypus.cluster" .) "true" -}}
{{- if not (or .Values.secrets.databaseUrl .Values.secrets.existingSecret) -}}
{{- fail "replicaCount > 1 (or cluster.enabled) needs PostgreSQL: set secrets.databaseUrl, or database-url in secrets.existingSecret. SQLite is a single-server database." -}}
{{- end -}}
{{- if and .Values.secrets.databaseUrl (not (regexMatch "^postgres(ql)?://" .Values.secrets.databaseUrl)) -}}
{{- fail "replicaCount > 1 (or cluster.enabled) needs secrets.databaseUrl to be a postgres:// URL" -}}
{{- end -}}
{{- if ne .Values.objectStorage.backend "s3" -}}
{{- fail "replicaCount > 1 (or cluster.enabled) needs objectStorage.backend s3: local object storage is not shared between replicas" -}}
{{- end -}}
{{- if .Values.persistence.existingClaim -}}
{{- fail "replicaCount > 1 (or cluster.enabled) cannot use persistence.existingClaim: every replica needs a volume of its own (leave it empty for the StatefulSet's volume claim template)" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Refuses a terminationGracePeriodSeconds that would cut the graceful
shutdown short: the preStop sleep, the drain grace, and 15 s for the
agent hand-over spread and the final cleanup (docs/upgrading.md).
*/}}
{{- define "platypus.checkShutdown" -}}
{{- $need := add (int .Values.server.preStopDelaySeconds) (int .Values.server.shutdownGraceSeconds) 15 -}}
{{- if lt (int .Values.terminationGracePeriodSeconds) (int $need) -}}
{{- fail (printf "terminationGracePeriodSeconds (%d) must be at least server.preStopDelaySeconds + server.shutdownGraceSeconds + 15 = %d" (int .Values.terminationGracePeriodSeconds) (int $need)) -}}
{{- end -}}
{{- end -}}

{{- define "platypus.tlsSecretName" -}}
{{- default (printf "%s-tls" (include "platypus.fullname" .)) .Values.ingress.tls.secretName -}}
{{- end -}}

{{/*
Whether an observability component is deployed, mirroring the
dependency conditions in Chart.yaml: observability.<name>.enabled when
set, else observability.enabled.
*/}}
{{- define "platypus.obs.enabled" -}}
{{- $root := index . 0 -}}
{{- $name := index . 1 -}}
{{- $c := index $root.Values.observability $name | default dict -}}
{{- if hasKey $c "enabled" -}}
{{- ternary "true" "" (eq (toString $c.enabled) "true") -}}
{{- else -}}
{{- ternary "true" "" (eq (toString $root.Values.observability.enabled) "true") -}}
{{- end -}}
{{- end -}}

{{/*
Full name of a dependency chart, as its own fullname helper computes
it (fullnameOverride, else the release name when it contains the chart
name, else <release>-<chart>).
*/}}
{{- define "platypus.subchartFullname" -}}
{{- $root := index . 0 -}}
{{- $chart := index . 1 -}}
{{- $v := index $root.Values $chart | default dict -}}
{{- if $v.fullnameOverride -}}
{{- $v.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default $chart $v.nameOverride -}}
{{- if contains $name $root.Release.Name -}}
{{- $root.Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" $root.Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* In-cluster base URLs of the bundled backends ("" when not deployed). */}}
{{- define "platypus.obs.prometheusURL" -}}
{{- if include "platypus.obs.enabled" (list . "prometheus") -}}
{{- $server := .Values.prometheus.server | default dict -}}
{{- $svc := printf "%s-server" (include "platypus.subchartFullname" (list . "prometheus")) -}}
{{- if $server.fullnameOverride }}{{ $svc = $server.fullnameOverride }}{{ end -}}
{{- printf "http://%s.%s.svc:80" $svc .Release.Namespace -}}
{{- else -}}
{{- .Values.observability.prometheus.url -}}
{{- end -}}
{{- end -}}

{{- define "platypus.obs.lokiURL" -}}
{{- if include "platypus.obs.enabled" (list . "loki") -}}
{{- printf "http://%s.%s.svc:3100" (include "platypus.subchartFullname" (list . "loki")) .Release.Namespace -}}
{{- else -}}
{{- .Values.observability.loki.url -}}
{{- end -}}
{{- end -}}

{{- define "platypus.obs.tempoURL" -}}
{{- if include "platypus.obs.enabled" (list . "tempo") -}}
{{- printf "http://%s.%s.svc:3200" (include "platypus.subchartFullname" (list . "tempo")) .Release.Namespace -}}
{{- else -}}
{{- .Values.observability.tempo.url -}}
{{- end -}}
{{- end -}}

{{- define "platypus.obs.pyroscopeURL" -}}
{{- if include "platypus.obs.enabled" (list . "pyroscope") -}}
{{- printf "http://%s.%s.svc:4040" (include "platypus.subchartFullname" (list . "pyroscope")) .Release.Namespace -}}
{{- else -}}
{{- .Values.observability.pyroscope.url -}}
{{- end -}}
{{- end -}}

{{/* Where the server exports traces, logs and profiles ("" = off). */}}
{{- define "platypus.obs.tracesEndpoint" -}}
{{- if include "platypus.obs.enabled" (list . "tempo") -}}
{{- printf "http://%s.%s.svc:4318/v1/traces" (include "platypus.subchartFullname" (list . "tempo")) .Release.Namespace -}}
{{- else -}}
{{- .Values.observability.tempo.otlpEndpoint -}}
{{- end -}}
{{- end -}}

{{- define "platypus.obs.logsEndpoint" -}}
{{- if .Values.observability.loki.otlpEndpoint -}}
{{- .Values.observability.loki.otlpEndpoint -}}
{{- else -}}
{{- with include "platypus.obs.lokiURL" . }}{{ printf "%s/otlp/v1/logs" (trimSuffix "/" .) }}{{ end -}}
{{- end -}}
{{- end -}}

{{/*
Object storage settings (docs/object-storage.md) as environment
variables. Static S3 credentials come from objectStorage.s3.existingSecret.
*/}}
{{- define "platypus.objectStorageEnv" -}}
{{- $o := .Values.objectStorage -}}
{{- if eq $o.backend "s3" -}}
{{- if not $o.s3.bucket -}}
{{- fail "objectStorage.backend is s3 but objectStorage.s3.bucket is empty" -}}
{{- end -}}
- name: PLATYPUS_OBJECTS_BACKEND
  value: s3
- name: PLATYPUS_OBJECTS_S3_BUCKET
  value: {{ $o.s3.bucket | quote }}
{{- with $o.s3.endpoint }}
- name: PLATYPUS_OBJECTS_S3_ENDPOINT
  value: {{ . | quote }}
{{- end }}
{{- with $o.s3.region }}
- name: PLATYPUS_OBJECTS_S3_REGION
  value: {{ . | quote }}
{{- end }}
{{- with $o.s3.prefix }}
- name: PLATYPUS_OBJECTS_S3_PREFIX
  value: {{ . | quote }}
{{- end }}
{{- if $o.s3.pathStyle }}
- name: PLATYPUS_OBJECTS_S3_PATH_STYLE
  value: "true"
{{- end }}
{{- with $o.s3.existingSecret }}
- name: PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ $o.s3.accessKeyIdKey }}
- name: PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ $o.s3.secretAccessKeyKey }}
{{- end }}
{{- with $o.presignTTL }}
- name: PLATYPUS_OBJECTS_PRESIGN_TTL
  value: {{ . | quote }}
{{- end }}
{{- end -}}
{{- end -}}
