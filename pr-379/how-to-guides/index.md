# How-To Guides

Task-oriented recipes for specific goals. Each guide walks you through a complete solution from start to finish.

## Configuration

Set up and configure your load tests:

- **[Configure resource limits and requests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)** — Control CPU and memory allocation for master and worker pods
- **[Use a private image registry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md)** — Pull Locust images from private registries with authentication
- **[Mount volumes to test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md)** — Attach data, certificates, or configuration files from various sources
- **[Configure Kafka and AWS MSK integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/index.md)** — Set up authenticated Kafka access for event-driven testing
- **[Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md)** — Fail a test that is too slow or has too many errors, and read its results from the status
- **[Configure automatic cleanup with TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md)** — Automatically remove finished jobs and pods after tests complete

## Observability

Monitor and measure test performance:

- **[Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md)** — Export traces and metrics using native OTel support
- **[Monitor test status and health](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md)** — Track test progress, phase transitions, conditions, and pod health
- **[Set up Prometheus monitoring](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md)** — Collect and visualize test metrics with Prometheus and Grafana

## Scaling

Scale tests for high load and optimize resource placement:

- **[Scale worker replicas for high load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md)** — Size worker replicas based on simulated user count
- **[Use node affinity for dedicated test nodes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md)** — Target specific nodes using labels and affinity rules
- **[Configure tolerations for tainted nodes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md)** — Schedule pods on nodes with taints
- **[Use node selector for simple node targeting](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md)** — Target nodes using simple label matching
- **[Use a runtime class for sandboxed pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md)** — Run Locust pods under gVisor or Kata Containers

## Security

Secure your tests and manage credentials:

- **[Inject secrets into test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md)** — Use Kubernetes secrets for API keys, tokens, and credentials
- **[Configure pod security settings](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md)** — Set security contexts, RBAC, and network policies for test pods
- **[Secure container registry access](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md)** — Authenticate with private container registries

## Testing & Validation

Validate operator deployments and test changes:

- **[Validate with Kind cluster](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/validate-with-kind/index.md)** — Complete guide to testing the operator on a local Kind cluster
