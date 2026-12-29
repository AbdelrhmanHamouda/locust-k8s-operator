---
title: Helm values
description: Every value of the Helm chart of the Locust Kubernetes Operator with its default and effect, and the flags and environment variables of the operator.
---

# Helm values

The Helm chart configures the operator, and the defaults for the pods of all tests. This page lists its values by path. [Install with Helm](../helm_deploy.md) shows how to pass them.

<div id="configuration"></div>

A values file only needs what differs from the defaults:

```yaml
# my-values.yaml
locustPods:
  # Default for the master and the workers of each test
  resources:
    requests:
      cpu: 500m
      memory: 512Mi
    limits:
      cpu: 2000m
      memory: 2048Mi
  # Delete finished Jobs after an hour
  ttlSecondsAfterFinished: "3600"
# Metrics of the operator itself
metrics:
  enabled: true
```

Values below `locustPods` and `kafka` apply to tests that are created afterwards. Tests that already exist keep their settings.

Helm refuses keys that the chart doesn't know, so a misspelt one fails the install or upgrade. The complete file is [values.yaml](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/charts/locust-k8s-operator/values.yaml).

<div id="deployment-settings"></div>

## Operator

### `image.repository` { #image.repository }

String. Default `lotest/locust-k8s-operator`.

The image of the operator.

### `image.tag` { #image.tag }

String. Default `""`, which means the `appVersion` of the chart.

### `image.pullPolicy` { #image.pullPolicy }

String. Default `IfNotPresent`. One of `Always`, `IfNotPresent` and `Never`.

### `image.pullSecrets` { #image.pullSecrets }

List of names, such as `[my-registry]`. Default `[]`.

The pull secrets for the operator image, as plain names without `name:`. Those for the image of a test belong in the LocustTest, in [`spec.imagePullSecrets`](../api_reference.md#spec.imagePullSecrets).

### `replicaCount` { #replicaCount }

Integer. Default `2`. At least 1.

The number of operator pods. One of them works, and another one takes over if it fails.

### `maxConcurrentReconciles` { #maxConcurrentReconciles }

Integer. Default `10`. At least 1.

How many LocustTests the operator works on at the same time. To start a test, it sends about ten requests to the API server, one after the other. With `1`, each new test waits for those before it. A higher value starts many tests sooner if they are created together, and sends more requests to the API server at the same time. It makes no difference to a single test or to the load.

### `nameOverride` { #nameOverride }

String. Default `""`.

Replaces the chart name in labels and in the name of the container.

### `fullnameOverride` { #fullnameOverride }

String. Default `locust-operator`.

The name of the Deployment and the prefix of the other resources. With `""`, the names come from the release name.

<div id="operator-resources"></div>

### `resources` { #resources }

Object. Default: requests of `10m` CPU and `64Mi` memory, limits of `500m` CPU and `256Mi` memory.

The resources of the operator pods. Those of the test pods are in [`locustPods.resources`](#locustPods.resources).

### `extraEnv` { #extraEnv }

List of environment variables. Default `[]`.

More environment variables for the operator container, for example `GOMEMLIMIT` for the Go runtime. Keep that one below the memory limit.

### `terminationGracePeriodSeconds` { #terminationGracePeriodSeconds }

Integer. Default `10`. At least 0.

<div id="feature-toggles"></div>

### `leaderElection.enabled` { #leaderElection.enabled }

Boolean. Default `true`.

Makes sure that only one operator pod works at a time. Keep it on with more than one replica.

### `podDisruptionBudget.enabled` { #podDisruptionBudget.enabled }

Boolean. Default `true`.

Creates a PodDisruptionBudget for the operator pods.

### `podDisruptionBudget.maxUnavailable` { #podDisruptionBudget.maxUnavailable }

Integer. Default `1`. At least 1.

The number of operator pods that may be missing during a voluntary disruption, such as a node drain.

### `podSecurityContext` { #podSecurityContext }

Object. Default `runAsNonRoot: true` and `seccompProfile: {type: RuntimeDefault}`.

The security context of the operator pods. The image runs as UID 65532. OpenShift replaces it with a UID from the range of the namespace, so the chart sets no `runAsUser`.

### `containerSecurityContext` { #containerSecurityContext }

Object. Default: no privilege escalation, all capabilities dropped, and a read-only root filesystem.

The security context of the operator container.

<div id="pod-scheduling"></div>

### `podAnnotations` { #podAnnotations }

Map of strings. Default `{}`.

Annotations for the operator pods.

### `nodeSelector`, `tolerations` and `affinity` { #nodeSelector }

Defaults `{}`, `[]` and `{}`.

On which nodes the operator pods run. For the test pods, use [`spec.scheduling`](../api_reference.md#spec.scheduling).

### `runtimeClassName` { #runtimeClassName }

String. Default `""`, which means the default runtime of the cluster.

The RuntimeClass of the operator pods, for example `gvisor`. For the test pods, use [`locustPods.runtimeClassName`](#locustPods.runtimeClassName).

<div id="kubernetes-resources"></div>

## Permissions

### `k8s.clusterRole.enabled` { #k8s.clusterRole.enabled }

Boolean. Default `true`.

With `true`, the operator gets a ClusterRole and handles the LocustTests of all namespaces. With `false`, it gets a Role, only handles LocustTests in its own namespace and ignores all others. [Read this before switching to `false`](../security.md#namespace-scoped-vs-cluster-scoped).

### `serviceAccount.create` { #serviceAccount.create }

Boolean. Default `true`.

Creates the service account and its RBAC objects. With `false` the chart creates neither, so grant the [permissions](../security.md#operator-rbac-permissions) by hand.

### `serviceAccount.name` { #serviceAccount.name }

String. Default `""`.

The name of the service account. If it is empty, the name is that of [`fullnameOverride`](#fullnameOverride), or `default` if `serviceAccount.create` is `false`.

### `serviceAccount.annotations` { #serviceAccount.annotations }

Map of strings. Default `{}`.

<div id="locust-pod-configuration"></div>

## Test pods

The defaults for the pods that the operator creates for each LocustTest.

### `locustPods.resources` { #locustPods.resources }

Object with `cpu`, `memory` and `ephemeralStorage` below `requests` and `limits`. Default:

```yaml
locustPods:
  resources:
    requests:
      cpu: 250m
      memory: 128Mi
      ephemeralStorage: 30M
    limits:
      cpu: 1000m
      memory: 1024Mi
      ephemeralStorage: 50M
```

The resources of the Locust containers. If a limit is set below the request, lower the request too, or the tests fail.

`""` means the default, not "no limit". To run without a limit, [set the resources in the LocustTest](../how-to-guides/configuration/configure-resources.md#disable-cpu-limits-for-performance-tests).

### `locustPods.masterResources` { #locustPods.masterResources }

Object like `locustPods.resources`. Default `{}`.

The resources of the master. What is not set here comes from `locustPods.resources`.

### `locustPods.workerResources` { #locustPods.workerResources }

Object like `locustPods.resources`. Default `{}`.

The resources of the workers. What is not set here comes from `locustPods.resources`.

### `locustPods.affinityInjection` { #locustPods.affinityInjection }

Boolean. Default `true`.

With `false`, the operator ignores [`spec.scheduling.affinity`](../api_reference.md#spec.scheduling.affinity) of all tests.

### `locustPods.tolerationsInjection` { #locustPods.tolerationsInjection }

Boolean. Default `true`.

With `false`, the operator ignores [`spec.scheduling.tolerations`](../api_reference.md#spec.scheduling.tolerations) of all tests.

### `locustPods.runtimeClassName` { #locustPods.runtimeClassName }

String. Default `""`, which means the default runtime of the cluster. A DNS subdomain.

The RuntimeClass of tests that don't set [`spec.scheduling.runtimeClassName`](../api_reference.md#spec.scheduling.runtimeClassName), for example `gvisor`. It enforces nothing, because a test can override it or opt out with `""`. The operator doesn't start with an invalid value.

<div id="job-configuration"></div>

### `locustPods.ttlSecondsAfterFinished` { #locustPods.ttlSecondsAfterFinished }

Integer or string. Default `""`.

The number of seconds to keep finished Jobs and their pods. `0` deletes them at once, `""` keeps them. See [Clean up finished tests](../how-to-guides/configuration/configure-ttl.md).

<div id="metrics-exporter"></div>

### `locustPods.metricsExporter.image` { #locustPods.metricsExporter.image }

String. Default `containersol/locust_exporter:v0.5.2`.

The image of the metrics exporter, a second container in the master pod. Tests with [OpenTelemetry](../api_reference.md#spec.observability.openTelemetry) don't have it. The default image only exists for amd64.

### `locustPods.metricsExporter.port` { #locustPods.metricsExporter.port }

Integer. Default `9646`.

The port on which the exporter serves the metrics.

### `locustPods.metricsExporter.pullPolicy` { #locustPods.metricsExporter.pullPolicy }

String. Default `IfNotPresent`. One of `Always`, `IfNotPresent` and `Never`.

### `locustPods.metricsExporter.resources` { #locustPods.metricsExporter.resources }

Object like `locustPods.resources`. Default: requests of `100m` CPU, `64Mi` memory and `30M` ephemeral storage, limits of `250m`, `128Mi` and `50M`.

## Metrics of the operator

### `metrics.enabled` { #metrics.enabled }

Boolean. Default `false`.

Serves the [metrics of the operator itself](../metrics_and_dashboards.md#operator-metrics). The metrics of the tests don't depend on it.

### `metrics.port` { #metrics.port }

Integer. Default `8080`.

### `metrics.secure` { #metrics.secure }

Boolean. Default `false`.

Uses HTTPS and checks every caller. See [Secure metrics](../metrics_and_dashboards.md#secure-metrics).

## Prometheus Operator monitors { #prometheus-operator-monitors }

The chart can create monitors for clusters that run the Prometheus Operator, such as those with kube-prometheus-stack. They are off by default, and the install fails if the CRDs of the Prometheus Operator are missing.

This example is for kube-prometheus-stack, with the monitors in its namespace:

```yaml
metrics:
  enabled: true
  serviceMonitor:
    enabled: true
    namespace: monitoring
    labels:
      release: kube-prometheus-stack

locustPods:
  metricsExporter:
    serviceMonitor:
      enabled: true
      namespace: monitoring
      labels:
        release: kube-prometheus-stack
```

[Scraping tests with the Prometheus Operator](../metrics_and_dashboards.md#scraping-tests-with-the-prometheus-operator) explains how the monitors find the tests.

### `metrics.serviceMonitor.enabled` { #metrics.serviceMonitor.enabled }

Boolean. Default `false`.

Creates a ServiceMonitor for the metrics of the operator. Needs [`metrics.enabled`](#metrics.enabled).

### `locustPods.metricsExporter.serviceMonitor.enabled` { #locustPods.metricsExporter.serviceMonitor.enabled }

Boolean. Default `false`.

Creates a ServiceMonitor for the tests. It finds them through the Service of the master.

### `locustPods.metricsExporter.podMonitor.enabled` { #locustPods.metricsExporter.podMonitor.enabled }

Boolean. Default `false`.

Creates a PodMonitor for the tests. It finds them through the exporter port of the master pod. The chart refuses it together with the ServiceMonitor, because each test would be scraped twice.

### Settings of each monitor { #monitor-settings }

`metrics.serviceMonitor`, `locustPods.metricsExporter.serviceMonitor` and `locustPods.metricsExporter.podMonitor` also take these settings:

- `namespace`: string, default `""`. The namespace for the monitor. Empty means the release namespace.
- `labels`: map of strings, default `{}`. More labels, such as the `release` label by which kube-prometheus-stack selects monitors.
- `interval`: string, default `30s` for the operator and `15s` for tests. The scrape interval. Empty means the default of Prometheus.
- `scrapeTimeout`: string, default `""`. Empty means the default of Prometheus. It must not be longer than `interval`.
- `relabelings`: list, default `[]`. Applied to targets before the scrape.
- `metricRelabelings`: list, default `[]`. Applied to samples before they are stored.

## Webhooks { #webhook-configuration-optional }

The webhooks [validate each LocustTest](../how_does_it_work.md#validation-webhooks) when it is created or changed, and convert between `locust.io/v1` and `locust.io/v2`. They need a TLS certificate, which is why they are off by default. [Install with Helm](../helm_deploy.md#webhook-configuration-optional) shows the set-up with cert-manager and with a certificate from elsewhere.

### `webhook.enabled` { #webhook.enabled }

Boolean. Default `false`.

Turns on validation and conversion. Without them, the operator accepts LocustTests that the webhook would refuse.

!!! warning "Switching from `true` to `false`"
    LocustTests that are still stored as v1 lose their commands, workers and ConfigMap, so [store them as v2 first](../migration.md#switching-webhookenabled-from-true-to-false-crd-downgrade).

### `webhook.port` { #webhook.port }

Integer. Default `9443`.

Leave it as it is. The operator always listens on 9443.

### `webhook.certManager.enabled` { #webhook.certManager.enabled }

Boolean. Default `true`.

Lets cert-manager issue the certificate. It only has an effect together with `webhook.enabled`, and cert-manager must already be installed. With `false`, the certificate comes from the Secret `<fullnameOverride>-webhook-certs`.

## Kafka { #kafka-configuration }

These values give all tests the address and login of a Kafka cluster as environment variables. [Test Kafka](../how-to-guides/configuration/configure-kafka.md) explains when to use them and what the variables are called.

### `kafka.enabled` { #kafka.enabled }

Boolean. Default `false`.

Passes the settings below to the tests.

### `kafka.bootstrapServers` { #kafka.bootstrapServers }

String. Default `localhost:9092`.

### `kafka.security.enabled` { #kafka.security.enabled }

Boolean. Default `false`.

Passes the login too. The values below only have an effect with it.

### `kafka.security.protocol` { #kafka.security.protocol }

String. Default `SASL_PLAINTEXT`. For example `SASL_SSL`.

### `kafka.security.saslMechanism` { #kafka.security.saslMechanism }

String. Default `SCRAM-SHA-512`.

### `kafka.security.jaasConfig` { #kafka.security.jaasConfig }

String. Default `""`.

The JAAS configuration.

### `kafka.credentials.secretName` { #kafka.credentials.secretName }

String. Default `""`.

The Secret with the user name and password.

### `kafka.credentials.usernameKey` { #kafka.credentials.usernameKey }

String. Default `username`.

The key of the user name in that Secret.

### `kafka.credentials.passwordKey` { #kafka.credentials.passwordKey }

String. Default `password`.

The key of the password in that Secret.

### `kafka.credentials.useTestNamespaceSecret` { #kafka.credentials.useTestNamespaceSecret }

Boolean. Default `false`.

With `false`, the operator reads the Secret in its own namespace and writes the login in plain text into the pod spec of every test. With `true`, the pods refer to a Secret of the same name [in the namespace of the test](../how-to-guides/configuration/configure-kafka.md#use-a-secret-in-the-namespace-of-the-test). `true` needs `kafka.credentials.secretName`.

## OpenTelemetry Collector { #opentelemetry-collector-optional }

The chart can deploy a collector next to the operator. Tests reach it at `http://<fullnameOverride>-otel-collector.<namespace>:4317`. See [Send metrics with OpenTelemetry](../how-to-guides/observability/configure-opentelemetry.md).

### `otelCollector.enabled` { #otelCollector.enabled }

Boolean. Default `false`.

### `otelCollector.config` { #otelCollector.config }

String with the YAML configuration of the collector. The default only logs the metrics it receives.

To get metrics and traces into a backend, set a configuration with a pipeline and an exporter for each. The [OpenTelemetry guide](../how-to-guides/observability/configure-opentelemetry.md#otel-collector-setup) has a complete one. It has to contain the `health_check` extension, because the probes of the pod need it.

### `otelCollector.image` { #otelCollector.image }

String. Default `otel/opentelemetry-collector-contrib:0.162.0`.

### `otelCollector.replicas` { #otelCollector.replicas }

Integer. Default `1`. At least 1.

### `otelCollector.resources` { #otelCollector.resources }

Object. Default: requests of `50m` CPU and `64Mi` memory, limits of `200m` CPU and `256Mi` memory.

### `otelCollector.podSecurityContext` { #otelCollector.podSecurityContext }

Object. Default: the same as [`podSecurityContext`](#podSecurityContext).

### `otelCollector.containerSecurityContext` { #otelCollector.containerSecurityContext }

Object. Default: the same as [`containerSecurityContext`](#containerSecurityContext).

## Deprecated values of the v1 chart { #backward-compatibility }

The `config.*` values of the v1 chart still work but will be removed in a future release. The chart decides like this for each of them:

1. If the new value differs from the chart's default, the new value wins.
2. Otherwise the old value is used, if it is set. `null` and `""` count as not set.
3. Otherwise the chart's default applies.

The chart can't tell whether a new value was set to its default or not set at all. In that case the old value still applies until it is deleted. After install and upgrade, Helm prints a warning that lists the old values in use and says which ones are ignored.

| Old value, below `config.` | New value |
|---------------|---------------|
| `loadGenerationJobs.ttlSecondsAfterFinished` | `locustPods.ttlSecondsAfterFinished` |
| `loadGenerationPods.resource.cpuRequest` | `locustPods.resources.requests.cpu` |
| `loadGenerationPods.resource.memRequest` | `locustPods.resources.requests.memory` |
| `loadGenerationPods.resource.ephemeralRequest` | `locustPods.resources.requests.ephemeralStorage` |
| `loadGenerationPods.resource.cpuLimit` | `locustPods.resources.limits.cpu` |
| `loadGenerationPods.resource.memLimit` | `locustPods.resources.limits.memory` |
| `loadGenerationPods.resource.ephemeralLimit` | `locustPods.resources.limits.ephemeralStorage` |
| `loadGenerationPods.affinity.enableCrInjection` | `locustPods.affinityInjection` |
| `loadGenerationPods.taintTolerations.enableCrInjection` | `locustPods.tolerationsInjection` |
| `loadGenerationPods.metricsExporter.image` | `locustPods.metricsExporter.image` |
| `loadGenerationPods.metricsExporter.port` | `locustPods.metricsExporter.port` |
| `loadGenerationPods.metricsExporter.pullPolicy` | `locustPods.metricsExporter.pullPolicy` |
| `loadGenerationPods.metricsExporter.resource.cpuRequest` | `locustPods.metricsExporter.resources.requests.cpu` |
| `loadGenerationPods.metricsExporter.resource.memRequest` | `locustPods.metricsExporter.resources.requests.memory` |
| `loadGenerationPods.metricsExporter.resource.ephemeralRequest` | `locustPods.metricsExporter.resources.requests.ephemeralStorage` |
| `loadGenerationPods.metricsExporter.resource.cpuLimit` | `locustPods.metricsExporter.resources.limits.cpu` |
| `loadGenerationPods.metricsExporter.resource.memLimit` | `locustPods.metricsExporter.resources.limits.memory` |
| `loadGenerationPods.metricsExporter.resource.ephemeralLimit` | `locustPods.metricsExporter.resources.limits.ephemeralStorage` |
| `loadGenerationPods.kafka.bootstrapServers` | `kafka.bootstrapServers` |
| `loadGenerationPods.kafka.acl.enabled` | `kafka.security.enabled` |
| `loadGenerationPods.kafka.acl.protocol` | `kafka.security.protocol` |
| `loadGenerationPods.kafka.sasl.mechanism` | `kafka.security.saslMechanism` |
| `loadGenerationPods.kafka.sasl.jaas.config` | `kafka.security.jaasConfig` |
| `loadGenerationPods.kafka.locustK8sKafkaUser.userName` | `kafka.credentials.secretName` |
| `loadGenerationPods.kafka.acl.secret.userKey` | `kafka.credentials.usernameKey` |
| `loadGenerationPods.kafka.acl.secret.passwordKey` | `kafka.credentials.passwordKey` |

The Kafka values `bootstrapServers` and `acl.enabled` also turn on the Kafka settings, as if `kafka.enabled` were `true`.

These values of the v1 chart are still accepted but have no effect:

- `appPort`: the port of the probes is always 8081.
- `micronaut.*`: the operator no longer uses Micronaut.
- `livenessProbe.*` and `readinessProbe.*`: the probes always use `/healthz` and `/readyz`.

## Environment variables of the operator { #environment-variables }

The chart passes most values to the operator as environment variables. Installations without the chart set them directly, for example [in the Subscription of OLM](../olm.md#change-settings). A variable that is empty or not set has the default of its Helm value.

| Variable | Helm value |
|----------|------------|
| `POD_CPU_REQUEST`, `POD_MEM_REQUEST`, `POD_EPHEMERAL_REQUEST`, `POD_CPU_LIMIT`, `POD_MEM_LIMIT`, `POD_EPHEMERAL_LIMIT` | [`locustPods.resources`](#locustPods.resources) |
| The same names with `MASTER_` in front | [`locustPods.masterResources`](#locustPods.masterResources) |
| The same names with `WORKER_` in front | [`locustPods.workerResources`](#locustPods.workerResources) |
| `MAX_CONCURRENT_RECONCILES` | [`maxConcurrentReconciles`](#maxConcurrentReconciles) |
| `ENABLE_AFFINITY_CR_INJECTION` | [`locustPods.affinityInjection`](#locustPods.affinityInjection) |
| `ENABLE_TAINT_TOLERATIONS_CR_INJECTION` | [`locustPods.tolerationsInjection`](#locustPods.tolerationsInjection) |
| `DEFAULT_RUNTIME_CLASS_NAME` | [`locustPods.runtimeClassName`](#locustPods.runtimeClassName) |
| `JOB_TTL_SECONDS_AFTER_FINISHED` | [`locustPods.ttlSecondsAfterFinished`](#locustPods.ttlSecondsAfterFinished) |
| `METRICS_EXPORTER_IMAGE` | [`locustPods.metricsExporter.image`](#locustPods.metricsExporter.image) |
| `METRICS_EXPORTER_PORT` | [`locustPods.metricsExporter.port`](#locustPods.metricsExporter.port) |
| `METRICS_EXPORTER_IMAGE_PULL_POLICY` | [`locustPods.metricsExporter.pullPolicy`](#locustPods.metricsExporter.pullPolicy) |
| `METRICS_EXPORTER_CPU_REQUEST` and the other five, as for `POD_` | [`locustPods.metricsExporter.resources`](#locustPods.metricsExporter.resources) |
| `KAFKA_BOOTSTRAP_SERVERS` | [`kafka.bootstrapServers`](#kafka.bootstrapServers) |
| `KAFKA_SECURITY_ENABLED` | [`kafka.security.enabled`](#kafka.security.enabled) |
| `KAFKA_SECURITY_PROTOCOL_CONFIG` | [`kafka.security.protocol`](#kafka.security.protocol) |
| `KAFKA_SASL_MECHANISM` | [`kafka.security.saslMechanism`](#kafka.security.saslMechanism) |
| `KAFKA_SASL_JAAS_CONFIG` | [`kafka.security.jaasConfig`](#kafka.security.jaasConfig) |
| `KAFKA_USERNAME`, `KAFKA_PASSWORD` | The login from [`kafka.credentials.secretName`](#kafka.credentials.secretName) |
| `KAFKA_CREDENTIALS_SECRET`, `KAFKA_USERNAME_KEY`, `KAFKA_PASSWORD_KEY` | `kafka.credentials` with [`useTestNamespaceSecret`](#kafka.credentials.useTestNamespaceSecret) |

<div id="deprecated-environment-variables"></div>

`ENABLE_WEBHOOKS` is deprecated and will be removed in a future release. Use the flag [`--enable-webhooks`](#operator-binary-flags) instead, which wins if both are set. The variable takes the values of Go's `strconv.ParseBool`, and an empty one is ignored.

## Flags of the operator { #operator-binary-flags }

The chart sets the flags that its values need and has no value for others. Pass them on the command line to run the binary directly or with a kustomize overlay.

| Flag | Default | Meaning |
|------|---------|---------|
| `--enable-webhooks` | `false` | Turns on validation and conversion, and needs `--webhook-cert-path`. Set by [`webhook.enabled`](#webhook.enabled). |
| `--webhook-cert-path` | `""` | The directory with the certificate and key. The chart uses `/tmp/k8s-webhook-server/serving-certs`. |
| `--webhook-cert-name` | `tls.crt` | File name of the certificate. |
| `--webhook-cert-key` | `tls.key` | File name of the key. |
| `--webhook-cert-wait-timeout` | `2m` | How long to wait for these files at the start. `0` waits forever, which hides a missing certificate. |
| `--metrics-bind-address` | `0` | Address of the metrics, for example `:8080` for HTTP or `:8443` for HTTPS. `0` turns them off. Set by [`metrics.enabled`](#metrics.enabled) and `metrics.port`. |
| `--metrics-secure` | `true` | Serves the metrics over HTTPS. Set by [`metrics.secure`](#metrics.secure). |
| `--metrics-cert-path` | `""` | The directory with the certificate and key for the metrics. |
| `--metrics-cert-name` | `tls.crt` | File name of the certificate for the metrics. |
| `--metrics-cert-key` | `tls.key` | File name of the key for the metrics. |
| `--health-probe-bind-address` | `:8081` | Address of the health probes. |
| `--watch-namespace` | `""` | The only namespace in which the operator handles LocustTests. Empty means all. The chart sets the release namespace if [`k8s.clusterRole.enabled`](#k8s.clusterRole.enabled) is `false`. |
| `--leader-elect` | `false` | Turns on leader election. Set by [`leaderElection.enabled`](#leaderElection.enabled). |
| `--enable-http2` | `false` | Turns on HTTP/2 for the metrics and the webhooks. It is off to avoid the Rapid Reset vulnerabilities. |
| `--zap-log-level` | `info` | `debug`, `info`, `error`, `panic`, or a number above 0 for more detail than `debug`. |
| `--zap-stacktrace-level` | `error` | The level from which log entries have a stack trace: `info`, `error` or `panic`. |
