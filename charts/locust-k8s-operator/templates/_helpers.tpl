{{/*
Expand the name of the chart.
*/}}
{{- define "locust-k8s-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "locust-k8s-operator.fullname" -}}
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

{{- define "locust-k8s-operator.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "locust-k8s-operator.labels" -}}
helm.sh/chart: {{ include "locust-k8s-operator.chart" . }}
{{ include "locust-k8s-operator.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Must not change: the selector of a Deployment is immutable, so an upgrade would fail.
*/}}
{{- define "locust-k8s-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "locust-k8s-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "locust-k8s-operator.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "locust-k8s-operator.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
The helpers below map old v1.x chart value paths (config.*) to the new v2.x
paths, so that a values.yaml written for a v1.x chart still takes effect.

Priority order, for each value:
  1. New path differs from the chart default -> use it
  2. Old path is set                         -> use it (deprecated)
  3. Neither                                 -> use the chart default

values.yaml always fills the new paths, so a new path that was set to its
default can't be told apart from one that was not set. An old key set to null
or "" counts as not set.

The defaults below must match values.yaml. hack/manifests_test.sh checks
that.
*/}}

{{/*
Value at a path as a string, or "" if it is not set. false and 0 come back as
"false" and "0", which are true in an "if". Numbers from a values file are
floats, which would print as 2.592e+06 without toJson.
Usage: include "locust.valueAt" (list . "locustPods.resources.requests.cpu")
*/}}
{{- define "locust.valueAt" -}}
{{- $node := (index . 0).Values }}
{{- range splitList "." (index . 1) }}
{{- if and (kindIs "map" $node) (hasKey $node .) }}
{{- $node = index $node . }}
{{- else }}
{{- $node = "" }}
{{- end }}
{{- end }}
{{- if kindIs "float64" $node }}
{{- toJson $node }}
{{- else if not (kindIs "invalid" $node) }}
{{- $node }}
{{- end }}
{{- end }}

{{/*
Every legacy key the chart still reads: [new key, default].
*/}}
{{- define "locust.legacyKeys" -}}
config.loadGenerationPods.resource.cpuRequest: [locustPods.resources.requests.cpu, "250m"]
config.loadGenerationPods.resource.memRequest: [locustPods.resources.requests.memory, "128Mi"]
config.loadGenerationPods.resource.ephemeralRequest: [locustPods.resources.requests.ephemeralStorage, "30M"]
config.loadGenerationPods.resource.cpuLimit: [locustPods.resources.limits.cpu, "1000m"]
config.loadGenerationPods.resource.memLimit: [locustPods.resources.limits.memory, "1024Mi"]
config.loadGenerationPods.resource.ephemeralLimit: [locustPods.resources.limits.ephemeralStorage, "50M"]
config.loadGenerationPods.affinity.enableCrInjection: [locustPods.affinityInjection, "true"]
config.loadGenerationPods.taintTolerations.enableCrInjection: [locustPods.tolerationsInjection, "true"]
config.loadGenerationJobs.ttlSecondsAfterFinished: [locustPods.ttlSecondsAfterFinished, ""]
config.loadGenerationPods.metricsExporter.image: [locustPods.metricsExporter.image, "containersol/locust_exporter:v0.5.2"]
config.loadGenerationPods.metricsExporter.port: [locustPods.metricsExporter.port, "9646"]
config.loadGenerationPods.metricsExporter.pullPolicy: [locustPods.metricsExporter.pullPolicy, "IfNotPresent"]
config.loadGenerationPods.metricsExporter.resource.cpuRequest: [locustPods.metricsExporter.resources.requests.cpu, "100m"]
config.loadGenerationPods.metricsExporter.resource.memRequest: [locustPods.metricsExporter.resources.requests.memory, "64Mi"]
config.loadGenerationPods.metricsExporter.resource.ephemeralRequest: [locustPods.metricsExporter.resources.requests.ephemeralStorage, "30M"]
config.loadGenerationPods.metricsExporter.resource.cpuLimit: [locustPods.metricsExporter.resources.limits.cpu, "250m"]
config.loadGenerationPods.metricsExporter.resource.memLimit: [locustPods.metricsExporter.resources.limits.memory, "128Mi"]
config.loadGenerationPods.metricsExporter.resource.ephemeralLimit: [locustPods.metricsExporter.resources.limits.ephemeralStorage, "50M"]
config.loadGenerationPods.kafka.bootstrapServers: [kafka.bootstrapServers, "localhost:9092"]
config.loadGenerationPods.kafka.acl.enabled: [kafka.security.enabled, "false"]
config.loadGenerationPods.kafka.acl.protocol: [kafka.security.protocol, "SASL_PLAINTEXT"]
config.loadGenerationPods.kafka.sasl.mechanism: [kafka.security.saslMechanism, "SCRAM-SHA-512"]
config.loadGenerationPods.kafka.sasl.jaas.config: [kafka.security.jaasConfig, ""]
config.loadGenerationPods.kafka.locustK8sKafkaUser.userName: [kafka.credentials.secretName, ""]
config.loadGenerationPods.kafka.acl.secret.userKey: [kafka.credentials.usernameKey, "username"]
config.loadGenerationPods.kafka.acl.secret.passwordKey: [kafka.credentials.passwordKey, "password"]
{{- end }}

{{/*
Value of a setting that has a legacy key, in the priority order above.
Usage: include "locust.value" (list . "<legacy path>")
*/}}
{{- define "locust.value" -}}
{{- $row := index (include "locust.legacyKeys" . | fromYaml) (last .) }}
{{- $legacy := include "locust.valueAt" . }}
{{- $new := include "locust.valueAt" (list (first .) (first $row)) }}
{{- if and $new (ne $new (last $row)) }}
{{- $new }}
{{- else }}
{{- $legacy | default (last $row) }}
{{- end }}
{{- end }}

{{/*
Whether to set the Kafka env vars: "true" or "". The v1.x chart had no switch
for them, so legacy bootstrap servers or ACL settings turn them on.
*/}}
{{- define "locust.kafkaEnabled" -}}
{{- if or .Values.kafka.enabled (include "locust.valueAt" (list . "config.loadGenerationPods.kafka.bootstrapServers")) (include "locust.valueAt" (list . "config.loadGenerationPods.kafka.acl.enabled")) }}
{{- true }}
{{- end }}
{{- end }}

{{/*
Env vars of the operator: the defaults for the Jobs it creates for a LocustTest.
*/}}
{{- define "locust-k8s-operator.envVars" -}}
- name: MAX_CONCURRENT_RECONCILES
  value: {{ .Values.maxConcurrentReconciles | quote }}
- name: POD_CPU_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.cpuRequest") | quote }}
- name: POD_MEM_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.memRequest") | quote }}
- name: POD_EPHEMERAL_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.ephemeralRequest") | quote }}
- name: POD_CPU_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.cpuLimit") | quote }}
- name: POD_MEM_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.memLimit") | quote }}
- name: POD_EPHEMERAL_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.resource.ephemeralLimit") | quote }}
{{- /* Only set for the values that are given: without them the operator uses the ones above. */}}
{{- range $role := list "master" "worker" }}
{{- $resources := get ($.Values.locustPods | default dict) (printf "%sResources" $role) | default dict }}
{{- range $kind := list "requests" "limits" }}
{{- $amounts := get $resources $kind | default dict }}
{{- range $res := list (list "CPU" "cpu") (list "MEM" "memory") (list "EPHEMERAL" "ephemeralStorage") }}
{{- with get $amounts (last $res) }}
- name: {{ upper $role }}_POD_{{ first $res }}_{{ trimSuffix "S" (upper $kind) }}
  value: {{ . | quote }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
- name: ENABLE_AFFINITY_CR_INJECTION
  value: {{ include "locust.value" (list . "config.loadGenerationPods.affinity.enableCrInjection") | quote }}
- name: ENABLE_TAINT_TOLERATIONS_CR_INJECTION
  value: {{ include "locust.value" (list . "config.loadGenerationPods.taintTolerations.enableCrInjection") | quote }}
{{- with (.Values.locustPods).runtimeClassName }}
- name: DEFAULT_RUNTIME_CLASS_NAME
  value: {{ . | quote }}
{{- end }}
- name: METRICS_EXPORTER_IMAGE
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.image") | quote }}
- name: METRICS_EXPORTER_PORT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.port") | quote }}
- name: METRICS_EXPORTER_IMAGE_PULL_POLICY
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.pullPolicy") | quote }}
- name: METRICS_EXPORTER_CPU_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.cpuRequest") | quote }}
- name: METRICS_EXPORTER_MEM_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.memRequest") | quote }}
- name: METRICS_EXPORTER_EPHEMERAL_REQUEST
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.ephemeralRequest") | quote }}
- name: METRICS_EXPORTER_CPU_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.cpuLimit") | quote }}
- name: METRICS_EXPORTER_MEM_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.memLimit") | quote }}
- name: METRICS_EXPORTER_EPHEMERAL_LIMIT
  value: {{ include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.ephemeralLimit") | quote }}
{{- $ttl := include "locust.value" (list . "config.loadGenerationJobs.ttlSecondsAfterFinished") }}
{{- if $ttl }}
- name: JOB_TTL_SECONDS_AFTER_FINISHED
  value: {{ $ttl | quote }}
{{- end }}
{{- $kafkaSecret := include "locust.value" (list . "config.loadGenerationPods.kafka.locustK8sKafkaUser.userName") }}
{{- $useTestNamespaceSecret := (.Values.kafka.credentials).useTestNamespaceSecret }}
{{- if and $useTestNamespaceSecret (not $kafkaSecret) }}
{{- fail "kafka.credentials.useTestNamespaceSecret=true needs kafka.credentials.secretName: without it the test pods have no Secret to refer to" }}
{{- end }}
{{- if include "locust.kafkaEnabled" . }}
- name: KAFKA_BOOTSTRAP_SERVERS
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.bootstrapServers") | quote }}
- name: KAFKA_SECURITY_ENABLED
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.enabled") | quote }}
{{- if eq (include "locust.value" (list . "config.loadGenerationPods.kafka.acl.enabled")) "true" }}
- name: KAFKA_SECURITY_PROTOCOL_CONFIG
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.protocol") | quote }}
- name: KAFKA_SASL_MECHANISM
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.sasl.mechanism") | quote }}
{{- $jaasConfig := include "locust.value" (list . "config.loadGenerationPods.kafka.sasl.jaas.config") }}
{{- if $jaasConfig }}
- name: KAFKA_SASL_JAAS_CONFIG
  value: {{ $jaasConfig | quote }}
{{- end }}
{{- if $useTestNamespaceSecret }}
- name: KAFKA_CREDENTIALS_SECRET
  value: {{ $kafkaSecret | quote }}
- name: KAFKA_USERNAME_KEY
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.userKey") | quote }}
- name: KAFKA_PASSWORD_KEY
  value: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.passwordKey") | quote }}
{{- else if $kafkaSecret }}
- name: KAFKA_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ $kafkaSecret }}
      key: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.userKey") }}
- name: KAFKA_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ $kafkaSecret }}
      key: {{ include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.passwordKey") }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Labels of a monitor: the common labels with the user's labels on top. If both
have a key, the user's value wins. Takes a list of the root context and one
monitor block. Uses set because merge would ignore an empty value of the user.
*/}}
{{- define "locust-k8s-operator.monitorLabels" -}}
{{- $labels := include "locust-k8s-operator.labels" (first .) | fromYaml }}
{{- range $key, $value := (last .).labels }}
{{- $_ := set $labels $key $value }}
{{- end }}
{{- toYaml $labels }}
{{- end }}

{{/*
Scrape settings shared by all monitor endpoints. Takes one monitor block, for
example .Values.metrics.serviceMonitor. Empty settings are left out, so
Prometheus uses its own defaults.
*/}}
{{- define "locust-k8s-operator.monitorScrapeSettings" -}}
{{- with .interval }}
interval: {{ . | quote }}
{{- end }}
{{- with .scrapeTimeout }}
scrapeTimeout: {{ . | quote }}
{{- end }}
{{- with .relabelings }}
relabelings:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .metricRelabelings }}
metricRelabelings:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{/*
Namespaces in which a monitor looks for Locust tests. Follows the operator's
RBAC: all namespaces with a ClusterRole, the release namespace with a Role.
*/}}
{{- define "locust-k8s-operator.testsNamespaceSelector" -}}
namespaceSelector:
  {{- if .Values.k8s.clusterRole.enabled }}
  any: true
  {{- else }}
  matchNames:
    - {{ .Release.Namespace }}
  {{- end }}
{{- end }}
