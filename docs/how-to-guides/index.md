---
title: How-To Guides
description: Task-oriented recipes for specific goals
tags:
  - how-to
  - guides
  - recipes
---

# How-To Guides

Each guide solves one task. To learn the basics first, start with the [tutorials](../tutorials/index.md).

## Configuration

- [Configure resource limits and requests](configuration/configure-resources.md): CPU and memory of master and worker pods
- [Use a private image registry](configuration/use-private-registry.md): pull secrets and pull policy
- [Mount volumes to test pods](configuration/mount-volumes.md): data, certificates or configuration files
- [Configure Kafka and AWS MSK integration](configuration/configure-kafka.md): authenticated access to Kafka
- [Set pass/fail thresholds](configuration/set-thresholds.md): fail a test that is too slow or has too many errors, and read its results from the status
- [Configure automatic cleanup with TTL](configuration/configure-ttl.md): remove finished jobs and pods

## Observability

- [Configure OpenTelemetry integration](observability/configure-opentelemetry.md): export traces and metrics
- [Monitor test status and health](observability/monitor-test-status.md): phases, conditions and pod failures
- [Set up Prometheus monitoring](../metrics_and_dashboards.md): collect metrics with Prometheus

## Scaling

- [Scale worker replicas for high load](scaling/scale-workers.md): number of workers for a request rate, and how they start
- [Use node affinity for dedicated test nodes](scaling/use-node-affinity.md): rules for choosing nodes
- [Configure tolerations for tainted nodes](scaling/configure-tolerations.md): run on nodes with taints
- [Use node selector for simple node targeting](scaling/use-node-selector.md): run on nodes with certain labels
- [Use a runtime class for sandboxed pods](scaling/use-runtime-class.md): run Locust pods under gVisor or Kata Containers

## Security

- [Inject secrets into test pods](security/inject-secrets.md): API keys, tokens and other credentials
- [Configure pod security settings](security/configure-pod-security.md): security contexts and network policies

## Testing & Validation

- [Validate with Kind cluster](validate-with-kind.md): test the operator on a local cluster
