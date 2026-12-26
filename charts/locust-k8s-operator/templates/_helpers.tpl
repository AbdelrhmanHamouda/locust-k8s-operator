{{/*
=============================================================================
LOCUST K8S OPERATOR - HELM TEMPLATE HELPERS
=============================================================================
This file contains reusable template helpers for the Locust K8s Operator chart.

Sections:
  1. Standard Naming Helpers - Chart name, fullname, labels
  2. Backward Compatibility Helpers - Map old value paths to new paths
  3. Environment Variables Helper - Generate env vars for the operator
  4. Prometheus Operator Monitor Helpers - Shared parts of the monitors

For users upgrading from v1.x charts:
  The backward compatibility helpers allow you to continue using old value
  paths (e.g., config.loadGenerationPods.resource.cpuRequest) while the new one
  has its default value. They are deprecated: we recommend migrating to the new
  paths (e.g., locustPods.resources.requests.cpu).
=============================================================================
*/}}

{{/*
=============================================================================
SECTION 1: Standard Naming Helpers
=============================================================================
*/}}

{{/*
Expand the name of the chart.
Used for: container names, label values
Override with: .Values.nameOverride
*/}}
{{- define "locust-k8s-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
Used for: deployment name, service account name, RBAC resources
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

{{/*
Create chart name and version as used by the chart label.
Used for: helm.sh/chart label to track which chart version deployed the resources
*/}}
{{- define "locust-k8s-operator.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels applied to all resources.
Includes: chart info, selector labels, version, and managed-by
*/}}
{{- define "locust-k8s-operator.labels" -}}
helm.sh/chart: {{ include "locust-k8s-operator.chart" . }}
{{ include "locust-k8s-operator.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels used for pod selection.
These labels are used by Deployments to select their pods and by Services to route traffic.
Must remain consistent across upgrades to avoid orphaned pods.
*/}}
{{- define "locust-k8s-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "locust-k8s-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use.
If serviceAccount.create is true, uses fullname or custom name.
If serviceAccount.create is false, uses the specified name or "default".
*/}}
{{- define "locust-k8s-operator.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "locust-k8s-operator.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
=============================================================================
SECTION 2: Backward Compatibility Helpers
=============================================================================
These helpers map old v1.x chart value paths (config.*) to the new v2.x paths,
so that a values.yaml written for a v1.x chart still takes effect.

Priority order, for each value:
  1. New path differs from the chart default -> use it
  2. Old path is set                         -> use it (deprecated)
  3. Neither                                 -> use the chart default

values.yaml always fills the new paths, so a new path that was set to its
default can't be told apart from one that was not set. An old key set to null
or "" counts as not set.

The defaults below must match values.yaml. hack/chart-legacy-values_test.sh
checks that.

Example:
  # New (recommended)
  locustPods:
    resources:
      requests:
        cpu: 500m

  # Old (deprecated, ignored here because the new path is set)
  config:
    loadGenerationPods:
      resource:
        cpuRequest: 400m
=============================================================================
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
Value of a setting that has a legacy key, in the priority order above.
Usage: include "locust.value" (list . "<legacy path>" "<new path>" "<default>")
*/}}
{{- define "locust.value" -}}
{{- $legacy := include "locust.valueAt" (list (index . 0) (index . 1)) }}
{{- $new := include "locust.valueAt" (list (index . 0) (index . 2)) }}
{{- $default := index . 3 }}
{{- if and $new (ne $new $default) }}
{{- $new }}
{{- else }}
{{- $legacy | default $default }}
{{- end }}
{{- end }}

{{/*
Every legacy key the chart still reads: [replacement, helper that returns the
value in use]. NOTES.txt uses this to warn about the keys that are set.
*/}}
{{- define "locust.legacyKeys" -}}
config.loadGenerationJobs.ttlSecondsAfterFinished: [locustPods.ttlSecondsAfterFinished, ttlSecondsAfterFinished]
config.loadGenerationPods.resource.cpuRequest: [locustPods.resources.requests.cpu, podCpuRequest]
config.loadGenerationPods.resource.memRequest: [locustPods.resources.requests.memory, podMemRequest]
config.loadGenerationPods.resource.ephemeralRequest: [locustPods.resources.requests.ephemeralStorage, podEphemeralRequest]
config.loadGenerationPods.resource.cpuLimit: [locustPods.resources.limits.cpu, podCpuLimit]
config.loadGenerationPods.resource.memLimit: [locustPods.resources.limits.memory, podMemLimit]
config.loadGenerationPods.resource.ephemeralLimit: [locustPods.resources.limits.ephemeralStorage, podEphemeralLimit]
config.loadGenerationPods.affinity.enableCrInjection: [locustPods.affinityInjection, affinityInjection]
config.loadGenerationPods.taintTolerations.enableCrInjection: [locustPods.tolerationsInjection, tolerationsInjection]
config.loadGenerationPods.metricsExporter.image: [locustPods.metricsExporter.image, metricsExporterImage]
config.loadGenerationPods.metricsExporter.port: [locustPods.metricsExporter.port, metricsExporterPort]
config.loadGenerationPods.metricsExporter.pullPolicy: [locustPods.metricsExporter.pullPolicy, metricsExporterPullPolicy]
config.loadGenerationPods.metricsExporter.resource.cpuRequest: [locustPods.metricsExporter.resources.requests.cpu, metricsExporterCpuRequest]
config.loadGenerationPods.metricsExporter.resource.memRequest: [locustPods.metricsExporter.resources.requests.memory, metricsExporterMemRequest]
config.loadGenerationPods.metricsExporter.resource.ephemeralRequest: [locustPods.metricsExporter.resources.requests.ephemeralStorage, metricsExporterEphemeralRequest]
config.loadGenerationPods.metricsExporter.resource.cpuLimit: [locustPods.metricsExporter.resources.limits.cpu, metricsExporterCpuLimit]
config.loadGenerationPods.metricsExporter.resource.memLimit: [locustPods.metricsExporter.resources.limits.memory, metricsExporterMemLimit]
config.loadGenerationPods.metricsExporter.resource.ephemeralLimit: [locustPods.metricsExporter.resources.limits.ephemeralStorage, metricsExporterEphemeralLimit]
config.loadGenerationPods.kafka.bootstrapServers: [kafka.bootstrapServers, kafkaBootstrapServers]
config.loadGenerationPods.kafka.acl.enabled: [kafka.security.enabled, kafkaSecurityEnabled]
config.loadGenerationPods.kafka.acl.protocol: [kafka.security.protocol, kafkaSecurityProtocol]
config.loadGenerationPods.kafka.sasl.mechanism: [kafka.security.saslMechanism, kafkaSaslMechanism]
config.loadGenerationPods.kafka.sasl.jaas.config: [kafka.security.jaasConfig, kafkaSaslJaasConfig]
config.loadGenerationPods.kafka.locustK8sKafkaUser.userName: [kafka.credentials.secretName, kafkaSecretName]
config.loadGenerationPods.kafka.acl.secret.userKey: [kafka.credentials.usernameKey, kafkaUsernameKey]
config.loadGenerationPods.kafka.acl.secret.passwordKey: [kafka.credentials.passwordKey, kafkaPasswordKey]
{{- end }}

{{/* Pod CPU Request */}}
{{- define "locust.podCpuRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.cpuRequest" "locustPods.resources.requests.cpu" "250m") }}
{{- end }}

{{/* Pod Memory Request */}}
{{- define "locust.podMemRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.memRequest" "locustPods.resources.requests.memory" "128Mi") }}
{{- end }}

{{/* Pod Ephemeral Storage Request */}}
{{- define "locust.podEphemeralRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.ephemeralRequest" "locustPods.resources.requests.ephemeralStorage" "30M") }}
{{- end }}

{{/* Pod CPU Limit */}}
{{- define "locust.podCpuLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.cpuLimit" "locustPods.resources.limits.cpu" "1000m") }}
{{- end }}

{{/* Pod Memory Limit */}}
{{- define "locust.podMemLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.memLimit" "locustPods.resources.limits.memory" "1024Mi") }}
{{- end }}

{{/* Pod Ephemeral Storage Limit */}}
{{- define "locust.podEphemeralLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.resource.ephemeralLimit" "locustPods.resources.limits.ephemeralStorage" "50M") }}
{{- end }}

{{/* Affinity Injection */}}
{{- define "locust.affinityInjection" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.affinity.enableCrInjection" "locustPods.affinityInjection" "true") }}
{{- end }}

{{/* Tolerations Injection */}}
{{- define "locust.tolerationsInjection" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.taintTolerations.enableCrInjection" "locustPods.tolerationsInjection" "true") }}
{{- end }}

{{/*
Default RuntimeClassName for generated Locust pods - new path only (no legacy fallback)
*/}}
{{- define "locust.runtimeClassName" -}}
{{- if and .Values.locustPods .Values.locustPods.runtimeClassName }}
{{- .Values.locustPods.runtimeClassName }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/* TTL Seconds After Finished. 0 is valid: the Jobs are deleted as soon as they finish. */}}
{{- define "locust.ttlSecondsAfterFinished" -}}
{{- include "locust.value" (list . "config.loadGenerationJobs.ttlSecondsAfterFinished" "locustPods.ttlSecondsAfterFinished" "") }}
{{- end }}

{{/* Metrics Exporter Image */}}
{{- define "locust.metricsExporterImage" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.image" "locustPods.metricsExporter.image" "containersol/locust_exporter:v0.5.2") }}
{{- end }}

{{/* Metrics Exporter Port */}}
{{- define "locust.metricsExporterPort" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.port" "locustPods.metricsExporter.port" "9646") }}
{{- end }}

{{/* Metrics Exporter Pull Policy */}}
{{- define "locust.metricsExporterPullPolicy" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.pullPolicy" "locustPods.metricsExporter.pullPolicy" "IfNotPresent") }}
{{- end }}

{{/* Metrics Exporter CPU Request */}}
{{- define "locust.metricsExporterCpuRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.cpuRequest" "locustPods.metricsExporter.resources.requests.cpu" "100m") }}
{{- end }}

{{/* Metrics Exporter Memory Request */}}
{{- define "locust.metricsExporterMemRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.memRequest" "locustPods.metricsExporter.resources.requests.memory" "64Mi") }}
{{- end }}

{{/* Metrics Exporter Ephemeral Request */}}
{{- define "locust.metricsExporterEphemeralRequest" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.ephemeralRequest" "locustPods.metricsExporter.resources.requests.ephemeralStorage" "30M") }}
{{- end }}

{{/* Metrics Exporter CPU Limit */}}
{{- define "locust.metricsExporterCpuLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.cpuLimit" "locustPods.metricsExporter.resources.limits.cpu" "250m") }}
{{- end }}

{{/* Metrics Exporter Memory Limit */}}
{{- define "locust.metricsExporterMemLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.memLimit" "locustPods.metricsExporter.resources.limits.memory" "128Mi") }}
{{- end }}

{{/* Metrics Exporter Ephemeral Limit */}}
{{- define "locust.metricsExporterEphemeralLimit" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.metricsExporter.resource.ephemeralLimit" "locustPods.metricsExporter.resources.limits.ephemeralStorage" "50M") }}
{{- end }}

{{/* Kafka Bootstrap Servers */}}
{{- define "locust.kafkaBootstrapServers" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.bootstrapServers" "kafka.bootstrapServers" "localhost:9092") }}
{{- end }}

{{/* Kafka Security Enabled */}}
{{- define "locust.kafkaSecurityEnabled" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.acl.enabled" "kafka.security.enabled" "false") }}
{{- end }}

{{/* Kafka Security Protocol */}}
{{- define "locust.kafkaSecurityProtocol" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.acl.protocol" "kafka.security.protocol" "SASL_PLAINTEXT") }}
{{- end }}

{{/* Kafka SASL Mechanism */}}
{{- define "locust.kafkaSaslMechanism" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.sasl.mechanism" "kafka.security.saslMechanism" "SCRAM-SHA-512") }}
{{- end }}

{{/* Kafka SASL JAAS Config */}}
{{- define "locust.kafkaSaslJaasConfig" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.sasl.jaas.config" "kafka.security.jaasConfig" "") }}
{{- end }}

{{/* Kafka Credentials Secret */}}
{{- define "locust.kafkaSecretName" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.locustK8sKafkaUser.userName" "kafka.credentials.secretName" "") }}
{{- end }}

{{/* Kafka Username Key */}}
{{- define "locust.kafkaUsernameKey" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.userKey" "kafka.credentials.usernameKey" "username") }}
{{- end }}

{{/* Kafka Password Key */}}
{{- define "locust.kafkaPasswordKey" -}}
{{- include "locust.value" (list . "config.loadGenerationPods.kafka.acl.secret.passwordKey" "kafka.credentials.passwordKey" "password") }}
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
=============================================================================
SECTION 2.5: Role-Specific Resource Helpers
=============================================================================
These helpers return role-specific resources for master and worker pods.
If masterResources/workerResources are set, they override the unified resources.
If empty, the helper returns empty string, meaning "use unified resources".

This implements a three-level precedence:
  1. CR-level resources (highest precedence, in Go code)
  2. Helm role-specific resources (these helpers)
  3. Helm unified resources (fallback, in Section 2 helpers above)
=============================================================================
*/}}

{{/*
Master CPU Request - role-specific override
*/}}
{{- define "locust.masterCpuRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.requests }}
{{- .Values.locustPods.masterResources.requests.cpu | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Master Memory Request - role-specific override
*/}}
{{- define "locust.masterMemRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.requests }}
{{- .Values.locustPods.masterResources.requests.memory | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Master Ephemeral Storage Request - role-specific override
*/}}
{{- define "locust.masterEphemeralRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.requests }}
{{- .Values.locustPods.masterResources.requests.ephemeralStorage | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Master CPU Limit - role-specific override
*/}}
{{- define "locust.masterCpuLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.limits }}
{{- .Values.locustPods.masterResources.limits.cpu | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Master Memory Limit - role-specific override
*/}}
{{- define "locust.masterMemLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.limits }}
{{- .Values.locustPods.masterResources.limits.memory | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Master Ephemeral Storage Limit - role-specific override
*/}}
{{- define "locust.masterEphemeralLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.masterResources .Values.locustPods.masterResources.limits }}
{{- .Values.locustPods.masterResources.limits.ephemeralStorage | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker CPU Request - role-specific override
*/}}
{{- define "locust.workerCpuRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.requests }}
{{- .Values.locustPods.workerResources.requests.cpu | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker Memory Request - role-specific override
*/}}
{{- define "locust.workerMemRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.requests }}
{{- .Values.locustPods.workerResources.requests.memory | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker Ephemeral Storage Request - role-specific override
*/}}
{{- define "locust.workerEphemeralRequest" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.requests }}
{{- .Values.locustPods.workerResources.requests.ephemeralStorage | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker CPU Limit - role-specific override
*/}}
{{- define "locust.workerCpuLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.limits }}
{{- .Values.locustPods.workerResources.limits.cpu | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker Memory Limit - role-specific override
*/}}
{{- define "locust.workerMemLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.limits }}
{{- .Values.locustPods.workerResources.limits.memory | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
Worker Ephemeral Storage Limit - role-specific override
*/}}
{{- define "locust.workerEphemeralLimit" -}}
{{- if and .Values.locustPods .Values.locustPods.workerResources .Values.locustPods.workerResources.limits }}
{{- .Values.locustPods.workerResources.limits.ephemeralStorage | default "" }}
{{- else }}
{{- "" }}
{{- end }}
{{- end }}

{{/*
=============================================================================
SECTION 3: Environment Variables Helper
=============================================================================
Generates all environment variables for the operator container.
These env vars configure how the operator creates Locust test pods.

The operator reads these at startup and uses them as defaults when
creating master/worker Jobs for LocustTest CRs.

Categories:
  - Resource limits: CPU, memory, ephemeral storage for Locust pods
  - Feature flags: Affinity injection, tolerations injection
  - Metrics exporter: Sidecar container configuration
  - Kafka: Message queue configuration (deprecated)
=============================================================================
*/}}
{{- define "locust-k8s-operator.envVars" -}}
# Resource limits for Locust test pods (master and workers).
# These define the defaults when not specified in the LocustTest CR.
- name: POD_CPU_REQUEST
  value: {{ include "locust.podCpuRequest" . | quote }}
- name: POD_MEM_REQUEST
  value: {{ include "locust.podMemRequest" . | quote }}
- name: POD_EPHEMERAL_REQUEST
  value: {{ include "locust.podEphemeralRequest" . | quote }}
- name: POD_CPU_LIMIT
  value: {{ include "locust.podCpuLimit" . | quote }}
- name: POD_MEM_LIMIT
  value: {{ include "locust.podMemLimit" . | quote }}
- name: POD_EPHEMERAL_LIMIT
  value: {{ include "locust.podEphemeralLimit" . | quote }}
# Role-specific resources for master Locust containers
# Empty values mean "use unified resources" (backward compatible)
{{- $masterCpuReq := include "locust.masterCpuRequest" . }}
{{- if $masterCpuReq }}
- name: MASTER_POD_CPU_REQUEST
  value: {{ $masterCpuReq | quote }}
{{- end }}
{{- $masterMemReq := include "locust.masterMemRequest" . }}
{{- if $masterMemReq }}
- name: MASTER_POD_MEM_REQUEST
  value: {{ $masterMemReq | quote }}
{{- end }}
{{- $masterEphemeralReq := include "locust.masterEphemeralRequest" . }}
{{- if $masterEphemeralReq }}
- name: MASTER_POD_EPHEMERAL_REQUEST
  value: {{ $masterEphemeralReq | quote }}
{{- end }}
{{- $masterCpuLim := include "locust.masterCpuLimit" . }}
{{- if $masterCpuLim }}
- name: MASTER_POD_CPU_LIMIT
  value: {{ $masterCpuLim | quote }}
{{- end }}
{{- $masterMemLim := include "locust.masterMemLimit" . }}
{{- if $masterMemLim }}
- name: MASTER_POD_MEM_LIMIT
  value: {{ $masterMemLim | quote }}
{{- end }}
{{- $masterEphemeralLim := include "locust.masterEphemeralLimit" . }}
{{- if $masterEphemeralLim }}
- name: MASTER_POD_EPHEMERAL_LIMIT
  value: {{ $masterEphemeralLim | quote }}
{{- end }}
# Role-specific resources for worker Locust containers
# Empty values mean "use unified resources" (backward compatible)
{{- $workerCpuReq := include "locust.workerCpuRequest" . }}
{{- if $workerCpuReq }}
- name: WORKER_POD_CPU_REQUEST
  value: {{ $workerCpuReq | quote }}
{{- end }}
{{- $workerMemReq := include "locust.workerMemRequest" . }}
{{- if $workerMemReq }}
- name: WORKER_POD_MEM_REQUEST
  value: {{ $workerMemReq | quote }}
{{- end }}
{{- $workerEphemeralReq := include "locust.workerEphemeralRequest" . }}
{{- if $workerEphemeralReq }}
- name: WORKER_POD_EPHEMERAL_REQUEST
  value: {{ $workerEphemeralReq | quote }}
{{- end }}
{{- $workerCpuLim := include "locust.workerCpuLimit" . }}
{{- if $workerCpuLim }}
- name: WORKER_POD_CPU_LIMIT
  value: {{ $workerCpuLim | quote }}
{{- end }}
{{- $workerMemLim := include "locust.workerMemLimit" . }}
{{- if $workerMemLim }}
- name: WORKER_POD_MEM_LIMIT
  value: {{ $workerMemLim | quote }}
{{- end }}
{{- $workerEphemeralLim := include "locust.workerEphemeralLimit" . }}
{{- if $workerEphemeralLim }}
- name: WORKER_POD_EPHEMERAL_LIMIT
  value: {{ $workerEphemeralLim | quote }}
{{- end }}
# Feature flags for pod scheduling
# When enabled, the operator injects affinity/tolerations from the CR into pods
- name: ENABLE_AFFINITY_CR_INJECTION
  value: {{ include "locust.affinityInjection" . | quote }}
- name: ENABLE_TAINT_TOLERATIONS_CR_INJECTION
  value: {{ include "locust.tolerationsInjection" . | quote }}
# Operator-wide default runtimeClassName for generated Locust pods.
# Only emitted when set; empty means pods use the cluster default runtime.
{{- $runtimeClassName := include "locust.runtimeClassName" . }}
{{- if $runtimeClassName }}
- name: DEFAULT_RUNTIME_CLASS_NAME
  value: {{ $runtimeClassName | quote }}
{{- end }}
# Metrics exporter sidecar configuration
# This Prometheus exporter runs alongside the Locust master to expose metrics
# Note: Not used when OpenTelemetry is enabled (OTel replaces the sidecar)
- name: METRICS_EXPORTER_IMAGE
  value: {{ include "locust.metricsExporterImage" . | quote }}
- name: METRICS_EXPORTER_PORT
  value: {{ include "locust.metricsExporterPort" . | quote }}
- name: METRICS_EXPORTER_IMAGE_PULL_POLICY
  value: {{ include "locust.metricsExporterPullPolicy" . | quote }}
- name: METRICS_EXPORTER_CPU_REQUEST
  value: {{ include "locust.metricsExporterCpuRequest" . | quote }}
- name: METRICS_EXPORTER_MEM_REQUEST
  value: {{ include "locust.metricsExporterMemRequest" . | quote }}
- name: METRICS_EXPORTER_EPHEMERAL_REQUEST
  value: {{ include "locust.metricsExporterEphemeralRequest" . | quote }}
- name: METRICS_EXPORTER_CPU_LIMIT
  value: {{ include "locust.metricsExporterCpuLimit" . | quote }}
- name: METRICS_EXPORTER_MEM_LIMIT
  value: {{ include "locust.metricsExporterMemLimit" . | quote }}
- name: METRICS_EXPORTER_EPHEMERAL_LIMIT
  value: {{ include "locust.metricsExporterEphemeralLimit" . | quote }}
# Job TTL - automatically clean up completed Jobs after this many seconds
# If not set, Jobs remain until manually deleted or CR is deleted
{{- $ttl := include "locust.ttlSecondsAfterFinished" . }}
{{- if $ttl }}
- name: JOB_TTL_SECONDS_AFTER_FINISHED
  value: {{ $ttl | quote }}
{{- end }}
# Kafka configuration (DEPRECATED - kept for backward compatibility)
# Consider using OpenTelemetry for metrics export instead
{{- if include "locust.kafkaEnabled" . }}
- name: KAFKA_BOOTSTRAP_SERVERS
  value: {{ include "locust.kafkaBootstrapServers" . | quote }}
- name: KAFKA_SECURITY_ENABLED
  value: {{ include "locust.kafkaSecurityEnabled" . | quote }}
{{- if eq (include "locust.kafkaSecurityEnabled" .) "true" }}
- name: KAFKA_SECURITY_PROTOCOL_CONFIG
  value: {{ include "locust.kafkaSecurityProtocol" . | quote }}
- name: KAFKA_SASL_MECHANISM
  value: {{ include "locust.kafkaSaslMechanism" . | quote }}
{{- $jaasConfig := include "locust.kafkaSaslJaasConfig" . }}
{{- if $jaasConfig }}
- name: KAFKA_SASL_JAAS_CONFIG
  value: {{ $jaasConfig | quote }}
{{- end }}
{{- $kafkaSecret := include "locust.kafkaSecretName" . }}
{{- if $kafkaSecret }}
- name: KAFKA_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ $kafkaSecret }}
      key: {{ include "locust.kafkaUsernameKey" . }}
- name: KAFKA_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ $kafkaSecret }}
      key: {{ include "locust.kafkaPasswordKey" . }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}

{{/*
=============================================================================
SECTION 4: Prometheus Operator Monitor Helpers
=============================================================================
*/}}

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
