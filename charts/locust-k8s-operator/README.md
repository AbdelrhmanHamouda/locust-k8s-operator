# Locust Kubernetes Operator

[![Artifact Hub](https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/locust-k8s-operator)](https://artifacthub.io/packages/helm/locust-k8s-operator/locust-k8s-operator)

Runs distributed Locust load tests on Kubernetes. A test is a `LocustTest` custom resource, and the operator creates the master, the workers and the Service for it.

- Pass/fail thresholds for response times and failed requests, so a load test can serve as a quality gate in a pipeline
- Metrics of the tests for Prometheus, or traces and metrics with OpenTelemetry and an optional collector deployment
- Two operator replicas with leader election by default
- An optional conversion webhook that accepts `locust.io/v1` manifests
- A test with a failed pod fails, and its status says why

## Installation

### Prerequisites

- Kubernetes 1.29+
- Helm 3.x

### Quick Start

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator
helm repo update
helm install my-locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace
```

### Install from the OCI registry

From version 2.4.0 on, the same chart package is also on `ghcr.io`:

```bash
helm install my-locust-operator \
  oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator --version 2.4.0 \
  --namespace locust-system --create-namespace
```

### Verify the chart

The chart on `ghcr.io` is signed with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) (3.x) by this repository's release workflow:

```bash
VERSION=2.4.0
cosign verify "ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator:${VERSION}" \
  --certificate-identity "https://github.com/AbdelrhmanHamouda/locust-k8s-operator/.github/workflows/release.yaml@refs/tags/${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The image, the chart package and the OLM bundle also have build provenance attestations. See [how to verify them](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#verify-the-operator-image-and-chart).

## Configuration

### Key Values

| Parameter | Description | Default |
|-----------|-------------|---------|
| `replicaCount` | Number of operator replicas | `2` |
| `resources.limits.memory` | Memory limit | `256Mi` |
| `resources.limits.cpu` | CPU limit | `500m` |
| `webhook.enabled` | Enable conversion webhooks | `false` |
| `webhook.certManager.enabled` | Use cert-manager for webhook certs | `true` |
| `otelCollector.enabled` | Deploy standalone OTel collector (Deployment + Service) | `false` |
| `leaderElection.enabled` | Enable leader election for HA | `true` |
| `metrics.enabled` | Expose the operator's own Prometheus metrics | `false` |
| `metrics.serviceMonitor.enabled` | ServiceMonitor for the operator metrics (needs `metrics.enabled`) | `false` |
| `locustPods.metricsExporter.serviceMonitor.enabled` | ServiceMonitor for the Locust tests | `false` |
| `locustPods.metricsExporter.podMonitor.enabled` | PodMonitor for the Locust tests (instead of the ServiceMonitor) | `false` |

### Example: Webhooks and an OpenTelemetry collector

```yaml
webhook:
  enabled: true  # Needs cert-manager in the cluster

otelCollector:
  enabled: true
```

### Example: Scraping with kube-prometheus-stack

```yaml
metrics:
  enabled: true
  serviceMonitor:
    enabled: true
    labels:
      release: kube-prometheus-stack  # The label your Prometheus selects on

locustPods:
  metricsExporter:
    serviceMonitor:
      enabled: true
      labels:
        release: kube-prometheus-stack
```

The monitors need the Prometheus Operator CRDs. Each block also takes `namespace`, `interval`, `scrapeTimeout`, `relabelings` and `metricRelabelings`. Tests in OpenTelemetry mode have no exporter, so the monitors don't find them. See the [metrics documentation](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/) for details.

## Migrating from v1.x

Your v1 manifests keep working if you enable the conversion webhook, which needs cert-manager. `LocustTest` objects that already exist in the cluster don't carry over: delete them before the upgrade, and create the ones you need again afterwards.

The 1.x chart installed the CRD outside the Helm release, so a plain `helm upgrade` stops with `invalid ownership metadata`. Follow the steps in the [migration guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#v1-v2-javago-rewrite).

The `config.*` values of the v1 chart are deprecated but still work. An old key applies only while the new key has its default value; otherwise the new key wins. Setting a new key to its default therefore does not override the old one, so delete old keys once you have moved them.

## Documentation

- **Full Documentation**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/
- **Getting Started**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/
- **All Helm values**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/
- **API Reference**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/
- **Issues**: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues
- **Contributing**: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/CONTRIBUTING.md

## License

Apache-2.0
