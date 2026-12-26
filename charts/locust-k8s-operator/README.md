# Locust Kubernetes Operator

[![Artifact Hub](https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/locust-k8s-operator)](https://artifacthub.io/packages/helm/locust-k8s-operator/locust-k8s-operator)

Production-ready Kubernetes operator for distributed Locust load testing with native OpenTelemetry support, high availability, and support for v1 manifests.

## ✨ Features

- **🚀 Complete Go Rewrite**: 4x memory reduction, 60x faster startup
- **📊 Native OpenTelemetry**: Built-in metrics, traces, and optional collector deployment
- **🔒 High Availability**: Leader election support for multi-replica deployments
- **🔄 v1 Manifests Still Work**: An optional conversion webhook accepts `locust.io/v1`
- **💚 Pod Health Monitoring**: A test with a failed pod fails, and its status says why
- **🛡️ Production-Ready**: Comprehensive RBAC, security contexts, and resource management

## 📦 Installation

### Prerequisites

- Kubernetes 1.29+
- Helm 3.x

### Quick Start

```bash
# Add the Helm repository
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator

# Update repository
helm repo update

# Install the operator
helm install my-locust-operator locust-k8s-operator/locust-k8s-operator

# Install with OpenTelemetry collector
helm install my-locust-operator locust-k8s-operator/locust-k8s-operator \
  --set otelCollector.enabled=true
```

### Install from the OCI registry

From version 2.4.0 on, the same chart package is also on `ghcr.io`:

```bash
helm install my-locust-operator \
  oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator --version 2.4.0
```

### Verify the chart

The chart on `ghcr.io` is signed with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) (3.x) by this repository's release workflow:

```bash
VERSION=2.4.0
cosign verify "ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator:${VERSION}" \
  --certificate-identity "https://github.com/AbdelrhmanHamouda/locust-k8s-operator/.github/workflows/release.yaml@refs/tags/${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The image and the chart package also have build provenance attestations. See [how to verify them](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#verify-the-operator-image-and-chart).

## ⚙️ Configuration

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

### Example: Production Deployment with HA

```bash
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --set replicaCount=3 \
  --set leaderElection.enabled=true \
  --set webhook.enabled=true \
  --set webhook.certManager.enabled=true \
  --set otelCollector.enabled=true \
  --set resources.limits.memory=256Mi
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

## 🔄 Migrating from v1.x

Your v1 manifests keep working if you enable the conversion webhook, which needs cert-manager. `LocustTest` objects that already exist in the cluster don't carry over: delete them before the upgrade, and create the ones you need again afterwards.

The 1.x chart installed the CRD outside the Helm release, so a plain `helm upgrade` stops with `invalid ownership metadata`. Follow the steps in the [migration guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#v1-v2-javago-rewrite).

The `config.*` values of the v1 chart are deprecated but still work. An old key applies only while the new key has its default value; otherwise the new key wins. Setting a new key to its default therefore does not override the old one, so delete old keys once you have moved them.

## 📚 Documentation

- **Full Documentation**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/
- **Getting Started**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/
- **Migration Guide**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/
- **API Reference**: https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/

## 🐛 Support

- **GitHub Issues**: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues

## 📝 License

Apache-2.0

## 🙏 Contributing

Contributions are welcome! Please see our [Contributing Guide](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/CONTRIBUTING.md).
