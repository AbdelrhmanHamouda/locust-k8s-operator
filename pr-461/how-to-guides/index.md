# How-To Guides

Each guide solves one task. To learn the basics first, start with the [tutorials](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/index.md).

## Configuration

- [Configure resource limits and requests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md): CPU and memory of master and worker pods
- [Use a private image registry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md): pull secrets and pull policy
- [Mount volumes to test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md): data, certificates or configuration files
- [Configure Kafka and AWS MSK integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/index.md): authenticated access to Kafka
- [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md): fail a test that is too slow or has too many errors, and read its results from the status
- [Configure automatic cleanup with TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md): remove finished jobs and pods

## Observability

- [Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md): export traces and metrics
- [Monitor test status and health](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md): phases, conditions and pod failures
- [Set up Prometheus monitoring](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md): collect metrics with Prometheus

## Scaling

- [Scale worker replicas for high load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md): number of workers for a request rate, and how they start
- [Use node affinity for dedicated test nodes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md): rules for choosing nodes
- [Configure tolerations for tainted nodes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md): run on nodes with taints
- [Use node selector for simple node targeting](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md): run on nodes with certain labels
- [Use a runtime class for sandboxed pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md): run Locust pods under gVisor or Kata Containers

## Security

- [Inject secrets into test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md): API keys, tokens and other credentials
- [Configure pod security settings](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md): security contexts and network policies

## Testing & Validation

- [Validate with Kind cluster](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/validate-with-kind/index.md): test the operator on a local cluster
