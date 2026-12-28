# HELM Deployment Guide

## Installation

You need a Kubernetes cluster, version 1.29 or newer, and [Helm 3](https://helm.sh/docs/intro/install/). If your cluster manages its operators with OLM, you can [install with OLM](https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/index.md) instead.

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace
```

To change the [configuration](#configuration), put your values in a file and add `-f my-values.yaml` to the command:

```yaml
# my-values.yaml
locustPods:
  resources:
    limits:
      cpu: "2000m"
      memory: "2048Mi"
    requests:
      cpu: "500m"
      memory: "512Mi"
```

### Alternative: Install from the OCI Registry

From version 2.4.0 on, the same chart package is also published as an OCI artifact on `ghcr.io`, signed with cosign. There is no repository to add:

```bash
helm install locust-operator oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator \
  --version 2.4.0 \
  --namespace locust-system --create-namespace
```

To upgrade, pass the same `oci://` URL to `helm upgrade`. Older versions are only in the Helm repository above, which remains the main place to get the chart.

To check the signature before you install, see [Verify the operator image and chart](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#verify-the-operator-image-and-chart).

### Pre-releases

Release candidates, such as `2.4.0-rc.1`, are published to the same places. Helm only picks one if you ask for it with `--devel` or an exact `--version`.

## Verifying the Installation

```bash
kubectl get pods -n locust-system
```

You should see two pods with names similar to `locust-operator-b5c9f4f7-xxxxx` in the `Running` state.

To view the operator's logs, run:

```bash
kubectl logs -f -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
```

## Configuration

Helm refuses keys that the chart doesn't know, so a misspelt one fails the install or upgrade.

The `config.*` values of the v1 chart still work but are deprecated, see [Backward Compatibility](#backward-compatibility).

### Deployment Settings

| Parameter                       | Description                                                                                                            | Default                      |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------- | ---------------------------- |
| `nameOverride`                  | Overrides the chart name in labels and in the name of the container.                                                   | `""`                         |
| `fullnameOverride`              | Name of the Deployment and prefix of the other resources. If you set it to `""`, the names come from the release name. | `locust-operator`            |
| `replicaCount`                  | Number of replicas for the operator deployment.                                                                        | `2`                          |
| `image.repository`              | The repository of the Docker image.                                                                                    | `lotest/locust-k8s-operator` |
| `image.pullPolicy`              | The image pull policy.                                                                                                 | `IfNotPresent`               |
| `image.tag`                     | Overrides the default image tag (defaults to the chart's `appVersion`).                                                | `""`                         |
| `image.pullSecrets`             | Names of the pull secrets for the operator image.                                                                      | `[]`                         |
| `extraEnv`                      | Additional environment variables for the operator container.                                                           | `[]`                         |
| `terminationGracePeriodSeconds` | Termination grace period of the operator pods.                                                                         | `10`                         |
| `podSecurityContext`            | Security context of the operator pods.                                                                                 | See values.yaml              |
| `containerSecurityContext`      | Security context of the operator container.                                                                            | See values.yaml              |

### Kubernetes Resources

| Parameter                    | Description                                                                                                                                                                                                                                                                                                              | Default |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------- |
| `k8s.clusterRole.enabled`    | Deploy with a cluster-wide role (`true`) or a namespaced role (`false`). With `false` the operator only handles LocustTests in its own namespace and ignores all others. [Read this before you switch to `false`](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#namespace-scoped-vs-cluster-scoped). | `true`  |
| `serviceAccount.create`      | Create the service account and its RBAC objects. With `false` the chart creates neither, so you have to grant the [permissions](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#operator-rbac-permissions) yourself.                                                                                   | `true`  |
| `serviceAccount.name`        | The name of the service account to use. If empty and `serviceAccount.create` is `true`, it is the value of `fullnameOverride`. If `serviceAccount.create` is `false`, defaults to `default`.                                                                                                                             | `""`    |
| `serviceAccount.annotations` | Annotations to add to the service account.                                                                                                                                                                                                                                                                               | `{}`    |

### Operator Resources

| Parameter                   | Description              | Default |
| --------------------------- | ------------------------ | ------- |
| `resources.limits.memory`   | Operator memory limit.   | `256Mi` |
| `resources.limits.cpu`      | Operator CPU limit.      | `500m`  |
| `resources.requests.memory` | Operator memory request. | `64Mi`  |
| `resources.requests.cpu`    | Operator CPU request.    | `10m`   |

### Feature Toggles

| Parameter                            | Description                                                                                                                                                                      | Default |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `leaderElection.enabled`             | Enable leader election for HA deployments.                                                                                                                                       | `true`  |
| `podDisruptionBudget.enabled`        | Create a PodDisruptionBudget for the operator.                                                                                                                                   | `true`  |
| `podDisruptionBudget.maxUnavailable` | Number of operator pods that may be unavailable during a voluntary disruption.                                                                                                   | `1`     |
| `metrics.enabled`                    | Enable Prometheus metrics endpoint.                                                                                                                                              | `false` |
| `metrics.port`                       | Metrics server port.                                                                                                                                                             | `8080`  |
| `metrics.secure`                     | Use HTTPS for the metrics endpoint and check every caller. See [Secure metrics](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#secure-metrics). | `false` |
| `webhook.enabled`                    | Enable conversion webhook (requires TLS certs: cert-manager or manual Secret).                                                                                                   | `false` |

### Webhook Configuration (optional)

The webhook bundle covers two things: v1→v2 LocustTest conversion (for clusters that still hold v1 CRs) and v2 admission validation. It is **disabled by default** because it requires TLS certificates that the chart cannot provision on its own.

When you turn it on, you must provide TLS certs in one of two ways:

1. **cert-manager** (recommended): set `webhook.certManager.enabled=true` and ensure cert-manager is installed in the cluster ahead of time. The chart creates a `Certificate` resource and cert-manager mounts the issued `Secret` into the operator pod.

1. **Manual**: pre-create a `Secret` named `<fullnameOverride>-webhook-certs` (by default `locust-operator-webhook-certs`) with `tls.crt` and `tls.key` keys, then set `webhook.enabled=true` with `webhook.certManager.enabled=false`. The certificate must be valid for `<fullnameOverride>-webhook.<namespace>.svc`. After the installation, add your CA so that the API server trusts it:

   ```bash
   CA=$(base64 < ca.crt | tr -d '\n')
   kubectl patch validatingwebhookconfiguration locust-operator-validating --type=json \
     -p "[{\"op\":\"add\",\"path\":\"/webhooks/0/clientConfig/caBundle\",\"value\":\"$CA\"}]"
   kubectl patch crd locusttests.locust.io --type=merge \
     -p "{\"spec\":{\"conversion\":{\"webhook\":{\"clientConfig\":{\"caBundle\":\"$CA\"}}}}}"
   ```

| Parameter                     | Description                                                                 | Default |
| ----------------------------- | --------------------------------------------------------------------------- | ------- |
| `webhook.enabled`             | Enable conversion + validation webhooks. Requires TLS certs.                | `false` |
| `webhook.port`                | Webhook server port. Leave it at `9443`, the operator always listens there. | `9443`  |
| `webhook.certManager.enabled` | Use cert-manager for TLS certificate management.                            | `true`  |

Example install with the webhook enabled (cert-manager already present):

```bash
# Install cert-manager first (one-time, cluster-wide). v1.14+ required.
# See https://cert-manager.io/docs/installation/ for current install instructions.

# Install the operator with webhooks on
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace \
  --set webhook.enabled=true \
  --set webhook.certManager.enabled=true
```

If you upgrade with a values file, set these values there too. Otherwise the upgrade turns the webhook off.

Switching `webhook.enabled` from `true` to `false`

LocustTests that are still stored as v1 lose their commands, workers and ConfigMap. [Store them as v2 first](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#switching-webhookenabled-from-true-to-false-crd-downgrade).

### Locust Pod Configuration

| Parameter                                        | Description                                                                                                                                                                                                                                                                                                                          | Default  |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- |
| `locustPods.resources.requests.cpu`              | CPU request for Locust pods.                                                                                                                                                                                                                                                                                                         | `250m`   |
| `locustPods.resources.requests.memory`           | Memory request for Locust pods.                                                                                                                                                                                                                                                                                                      | `128Mi`  |
| `locustPods.resources.requests.ephemeralStorage` | Ephemeral storage request for Locust pods.                                                                                                                                                                                                                                                                                           | `30M`    |
| `locustPods.resources.limits.cpu`                | CPU limit for Locust pods. `""` means the default. To run without a limit, [set the resources in the LocustTest](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/#disable-cpu-limits-for-performance-tests).                                                                 | `1000m`  |
| `locustPods.resources.limits.memory`             | Memory limit for Locust pods. `""` means the default. To run without a limit, [set the resources in the LocustTest](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/#disable-cpu-limits-for-performance-tests).                                                              | `1024Mi` |
| `locustPods.resources.limits.ephemeralStorage`   | Ephemeral storage limit for Locust pods.                                                                                                                                                                                                                                                                                             | `50M`    |
| `locustPods.masterResources`                     | Role-specific resources for master Locust containers. When set, overrides `locustPods.resources` for the master.                                                                                                                                                                                                                     | `{}`     |
| `locustPods.workerResources`                     | Role-specific resources for worker Locust containers. When set, overrides `locustPods.resources` for workers.                                                                                                                                                                                                                        | `{}`     |
| `locustPods.affinityInjection`                   | Enable affinity injection from CRs.                                                                                                                                                                                                                                                                                                  | `true`   |
| `locustPods.tolerationsInjection`                | Enable tolerations injection from CRs.                                                                                                                                                                                                                                                                                               | `true`   |
| `locustPods.runtimeClassName`                    | Default `runtimeClassName` (e.g. `gvisor`) applied to generated Locust master/worker pods when the CR does not set `scheduling.runtimeClassName`. Empty means the cluster default runtime. A default, not an enforcement boundary: CRs can override it or opt out with `runtimeClassName: ""`. Invalid values fail operator startup. | `""`     |

### Metrics Exporter

| Parameter                                                        | Description                                     | Default                               |
| ---------------------------------------------------------------- | ----------------------------------------------- | ------------------------------------- |
| `locustPods.metricsExporter.image`                               | Metrics Exporter Docker image.                  | `containersol/locust_exporter:v0.5.2` |
| `locustPods.metricsExporter.port`                                | Metrics Exporter port.                          | `9646`                                |
| `locustPods.metricsExporter.pullPolicy`                          | Image pull policy for the metrics exporter.     | `IfNotPresent`                        |
| `locustPods.metricsExporter.resources.requests.cpu`              | CPU request for metrics exporter.               | `100m`                                |
| `locustPods.metricsExporter.resources.requests.memory`           | Memory request for metrics exporter.            | `64Mi`                                |
| `locustPods.metricsExporter.resources.requests.ephemeralStorage` | Ephemeral storage request for metrics exporter. | `30M`                                 |
| `locustPods.metricsExporter.resources.limits.cpu`                | CPU limit for metrics exporter.                 | `250m`                                |
| `locustPods.metricsExporter.resources.limits.memory`             | Memory limit for metrics exporter.              | `128Mi`                               |
| `locustPods.metricsExporter.resources.limits.ephemeralStorage`   | Ephemeral storage limit for metrics exporter.   | `50M`                                 |

Tip

When using OpenTelemetry (`spec.observability.openTelemetry.enabled: true`), the metrics exporter sidecar is not deployed.

### Prometheus Operator Monitors

The chart can create monitors for clusters that run the Prometheus Operator, such as those with kube-prometheus-stack. They are all off by default and need the Prometheus Operator CRDs.

| Parameter                                           | Description                                                                           | Default |
| --------------------------------------------------- | ------------------------------------------------------------------------------------- | ------- |
| `metrics.serviceMonitor.enabled`                    | Create a ServiceMonitor for the operator's own metrics. Needs `metrics.enabled=true`. | `false` |
| `locustPods.metricsExporter.serviceMonitor.enabled` | Create a ServiceMonitor for the Locust tests.                                         | `false` |
| `locustPods.metricsExporter.podMonitor.enabled`     | Create a PodMonitor for the Locust tests. Can't be combined with the ServiceMonitor.  | `false` |

Each of the three blocks also takes these settings:

| Setting             | Description                                                                             | Default                                 |
| ------------------- | --------------------------------------------------------------------------------------- | --------------------------------------- |
| `namespace`         | Namespace for the monitor. Empty means the release namespace.                           | `""`                                    |
| `labels`            | Extra labels, such as the `release` label that kube-prometheus-stack selects on.        | `{}`                                    |
| `interval`          | Scrape interval. Empty means the Prometheus default.                                    | `30s` for the operator, `15s` for tests |
| `scrapeTimeout`     | Scrape timeout. Empty means the Prometheus default. Must not be longer than `interval`. | `""`                                    |
| `relabelings`       | Relabelings applied to targets before the scrape.                                       | `[]`                                    |
| `metricRelabelings` | Relabelings applied to samples before they are stored.                                  | `[]`                                    |

Example for kube-prometheus-stack, with the monitors in its namespace:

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

See [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#scraping-tests-with-the-prometheus-operator) for how the monitors find tests and which metrics you get.

### Job Configuration

| Parameter                            | Description                                                                              | Default |
| ------------------------------------ | ---------------------------------------------------------------------------------------- | ------- |
| `locustPods.ttlSecondsAfterFinished` | Seconds to keep finished jobs and their pods. `0` deletes them at once, `""` keeps them. | `""`    |

### Kafka Configuration

| Parameter                                  | Description                                                                                                                                                                                                                                                                     | Default          |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------- |
| `kafka.enabled`                            | Enable Kafka configuration injection.                                                                                                                                                                                                                                           | `false`          |
| `kafka.bootstrapServers`                   | Kafka bootstrap servers.                                                                                                                                                                                                                                                        | `localhost:9092` |
| `kafka.security.enabled`                   | Enable Kafka security.                                                                                                                                                                                                                                                          | `false`          |
| `kafka.security.protocol`                  | Security protocol (`SASL_SSL`, `SASL_PLAINTEXT`, etc.).                                                                                                                                                                                                                         | `SASL_PLAINTEXT` |
| `kafka.security.saslMechanism`             | SASL mechanism.                                                                                                                                                                                                                                                                 | `SCRAM-SHA-512`  |
| `kafka.security.jaasConfig`                | JAAS configuration string.                                                                                                                                                                                                                                                      | `""`             |
| `kafka.credentials.secretName`             | Name of secret containing Kafka credentials.                                                                                                                                                                                                                                    | `""`             |
| `kafka.credentials.usernameKey`            | Key in secret for username.                                                                                                                                                                                                                                                     | `username`       |
| `kafka.credentials.passwordKey`            | Key in secret for password.                                                                                                                                                                                                                                                     | `password`       |
| `kafka.credentials.useTestNamespaceSecret` | Let the test pods refer to a secret named `secretName` in their own namespace. See [Use a Secret in the namespace of the test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/#use-a-secret-in-the-namespace-of-the-test). | `false`          |

### OpenTelemetry Collector (Optional)

Deploy an OTel Collector alongside the operator. Tests reach it at `http://<fullnameOverride>-otel-collector.<namespace>:4317`.

By default it only logs the metrics it receives. To get metrics and traces into your backend, set `otelCollector.config` to a configuration with a pipeline and an exporter for each, and keep the `health_check` extension from values.yaml, because the probes of the pod need it.

| Parameter                                 | Description                                  | Default                                        |
| ----------------------------------------- | -------------------------------------------- | ---------------------------------------------- |
| `otelCollector.enabled`                   | Deploy OTel Collector.                       | `false`                                        |
| `otelCollector.image`                     | Collector image.                             | `otel/opentelemetry-collector-contrib:0.162.0` |
| `otelCollector.replicas`                  | Number of collector replicas.                | `1`                                            |
| `otelCollector.resources.requests.cpu`    | CPU request for collector.                   | `50m`                                          |
| `otelCollector.resources.requests.memory` | Memory request for collector.                | `64Mi`                                         |
| `otelCollector.resources.limits.cpu`      | CPU limit for collector.                     | `200m`                                         |
| `otelCollector.resources.limits.memory`   | Memory limit for collector.                  | `256Mi`                                        |
| `otelCollector.config`                    | OTel Collector configuration (YAML string).  | See values.yaml                                |
| `otelCollector.podSecurityContext`        | Security context of the collector pod.       | See values.yaml                                |
| `otelCollector.containerSecurityContext`  | Security context of the collector container. | See values.yaml                                |

### Pod Scheduling

| Parameter          | Description                                                                                       | Default |
| ------------------ | ------------------------------------------------------------------------------------------------- | ------- |
| `nodeSelector`     | Node selector for scheduling the operator pod.                                                    | `{}`    |
| `tolerations`      | Tolerations for scheduling the operator pod.                                                      | `[]`    |
| `affinity`         | Affinity rules for scheduling the operator pod.                                                   | `{}`    |
| `runtimeClassName` | `runtimeClassName` for the operator pod (e.g. `gvisor`). Empty means the cluster default runtime. | `""`    |
| `podAnnotations`   | Annotations to add to the operator pod.                                                           | `{}`    |

### Backward Compatibility

The following v1 keys are deprecated but still work. For each one:

1. If the new key differs from the chart's default, the new key wins.
1. Otherwise the old key is used, if it is set. `null` and `""` count as not set.
1. Otherwise the chart's default applies.

The chart can't tell a new key that you set to its default from one that you did not set, so in that case the old key still applies until you delete it. After install and upgrade, Helm prints a warning that lists the old keys you set and says which ones are ignored.

| Old Path (v1)                                                         | New Path (v2)                                                    |
| --------------------------------------------------------------------- | ---------------------------------------------------------------- |
| `config.loadGenerationJobs.ttlSecondsAfterFinished`                   | `locustPods.ttlSecondsAfterFinished`                             |
| `config.loadGenerationPods.resource.cpuRequest`                       | `locustPods.resources.requests.cpu`                              |
| `config.loadGenerationPods.resource.memRequest`                       | `locustPods.resources.requests.memory`                           |
| `config.loadGenerationPods.resource.ephemeralRequest`                 | `locustPods.resources.requests.ephemeralStorage`                 |
| `config.loadGenerationPods.resource.cpuLimit`                         | `locustPods.resources.limits.cpu`                                |
| `config.loadGenerationPods.resource.memLimit`                         | `locustPods.resources.limits.memory`                             |
| `config.loadGenerationPods.resource.ephemeralLimit`                   | `locustPods.resources.limits.ephemeralStorage`                   |
| `config.loadGenerationPods.affinity.enableCrInjection`                | `locustPods.affinityInjection`                                   |
| `config.loadGenerationPods.taintTolerations.enableCrInjection`        | `locustPods.tolerationsInjection`                                |
| `config.loadGenerationPods.metricsExporter.image`                     | `locustPods.metricsExporter.image`                               |
| `config.loadGenerationPods.metricsExporter.port`                      | `locustPods.metricsExporter.port`                                |
| `config.loadGenerationPods.metricsExporter.pullPolicy`                | `locustPods.metricsExporter.pullPolicy`                          |
| `config.loadGenerationPods.metricsExporter.resource.cpuRequest`       | `locustPods.metricsExporter.resources.requests.cpu`              |
| `config.loadGenerationPods.metricsExporter.resource.memRequest`       | `locustPods.metricsExporter.resources.requests.memory`           |
| `config.loadGenerationPods.metricsExporter.resource.ephemeralRequest` | `locustPods.metricsExporter.resources.requests.ephemeralStorage` |
| `config.loadGenerationPods.metricsExporter.resource.cpuLimit`         | `locustPods.metricsExporter.resources.limits.cpu`                |
| `config.loadGenerationPods.metricsExporter.resource.memLimit`         | `locustPods.metricsExporter.resources.limits.memory`             |
| `config.loadGenerationPods.metricsExporter.resource.ephemeralLimit`   | `locustPods.metricsExporter.resources.limits.ephemeralStorage`   |
| `config.loadGenerationPods.kafka.bootstrapServers`                    | `kafka.bootstrapServers`                                         |
| `config.loadGenerationPods.kafka.acl.enabled`                         | `kafka.security.enabled`                                         |
| `config.loadGenerationPods.kafka.acl.protocol`                        | `kafka.security.protocol`                                        |
| `config.loadGenerationPods.kafka.sasl.mechanism`                      | `kafka.security.saslMechanism`                                   |
| `config.loadGenerationPods.kafka.sasl.jaas.config`                    | `kafka.security.jaasConfig`                                      |
| `config.loadGenerationPods.kafka.locustK8sKafkaUser.userName`         | `kafka.credentials.secretName`                                   |
| `config.loadGenerationPods.kafka.acl.secret.userKey`                  | `kafka.credentials.usernameKey`                                  |
| `config.loadGenerationPods.kafka.acl.secret.passwordKey`              | `kafka.credentials.passwordKey`                                  |

The Kafka keys `bootstrapServers` and `acl.enabled` also turn on the Kafka settings, as if `kafka.enabled` were `true`.

Removed Settings

The following Java-specific settings have been removed and have no effect in v2:

- `appPort` - Fixed at 8081
- `micronaut.*` - No Micronaut in Go operator
- `livenessProbe.*` / `readinessProbe.*` - Fixed probes on `/healthz` and `/readyz`

## Upgrading the Chart

Read the [upgrade notes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) of the new version first, then run:

```bash
helm repo update
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f my-values.yaml
```

## Uninstalling the Chart

```bash
helm uninstall locust-operator --namespace locust-system
```

This also deletes every LocustTest in the cluster

The CRD is part of the chart. Uninstalling it deletes all LocustTests in all namespaces, together with their Jobs, pods and logs.

Save what you need, then delete the tests with `kubectl delete locusttests --all --all-namespaces` while the operator still runs. Otherwise the deletion can hang, because nothing is left to remove the operator's finalizer.

The namespace stays. If nothing else runs in it, delete it:

```bash
kubectl delete namespace locust-system
```
