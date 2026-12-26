---
title: Locust operator comparison
description: Compare the Locust Kubernetes Operator with alternatives for running Locust load tests on Kubernetes. Includes locustio/k8s-operator, k6 operator, and manual deployment. Feature comparison, performance benchmarks, decision guide, and migration paths.
---

# Comparison: Locust on Kubernetes

When running Locust load tests on Kubernetes, you have four main approaches to choose from:

1. **Locust Kubernetes Operator** (this project) - Full lifecycle management via Custom Resource Definition (CRD)
2. **locustio/k8s-operator** - Locust team operator
3. **k6 Operator** (Grafana) - Distributed k6 testing on Kubernetes
4. **Manual Deployment** - Raw Kubernetes manifests (Deployments, Services, ConfigMaps)

This page helps you evaluate which approach fits your use case, with an objective feature comparison, performance benchmarks, decision guide, and migration paths. For a walkthrough of how distributed Locust runs on Kubernetes in the first place, see [Locust on Kubernetes](locust-on-kubernetes.md).

## Feature Comparison

| Feature | This Operator | locustio/k8s-operator | k6 Operator | Manual Deploy |
|---------|:-------------:|:-----------------:|:-----------:|:-------------:|
| Declarative CRD API | ✓ | ✓ | ✓ | ✗ |
| Automated lifecycle | ✓ | ✓ | ✓ | ✗ |
| Immutable test guarantee | ✓ | ✗ | ✗ | ✗ |
| Validation webhooks | ✓ (opt-in) | ✗ [^schema] | ✗ [^k6webhook] | ✗ |
| CI/CD integration (autoQuit) | ✓ | ✗ [^ci] | ✓ (cloud) | Manual |
| OpenTelemetry native | ✓ | ✗ [^otel] | ✓ (metrics) [^k6otel] | ✗ |
| Secret injection (envFrom) | ✓ | ✗ [^env] | ✓ | Manual |
| Volume mounting | ✓ | ✓ (ConfigMap) | ✓ | ✓ |
| Horizontal worker scaling | ✓ | ✓ | ✓ | ✓ |
| Resource governance | ✓ (operator + CR) | Per test only [^res] | ✓ | ✓ |
| Status monitoring (conditions) | ✓ | ✗ [^status] | ✓ | ✗ |
| Pod health detection | ✓ | ✗ | ✗ | ✗ |
| Leader election (HA) | ✓ | ✗ [^ha] | ✓ | N/A |
| Helm chart | ✓ | ✓ | ✓ | ✗ |
| API versions supported | v1 + v2 (opt-in conversion) | Single version | Single version | N/A |
| Documentation pages | 20+ | 1 | Extensive | N/A |

The locustio/k8s-operator column was checked against its source code (commit `ef9f2b7`, May 2026).

[^schema]: There's no admission webhook.
[^ci]: There's no autoquit setting and no finished/failed phase; the master Job is deleted as soon as it completes.
[^k6webhook]: The k6 operator's repository has the scaffolding for webhooks, but the default install and the Helm chart don't include one.
[^otel]: There's no setting for it.
[^k6otel]: k6 has a built-in `opentelemetry` output for metrics, which you select with `--out` in the arguments of the `TestRun`.
[^env]: `spec.env` accepts plain `name`/`value` pairs only. There's no `envFrom` or `valueFrom`, so Secrets can't be referenced.
[^res]: There are no operator-wide defaults.
[^status]: The status has no `conditions`.
[^ha]: The chart runs a single replica with the `Recreate` strategy and doesn't install Kopf's peering resources.

!!! warning "Don't install locustio/k8s-operator next to this operator"
    It uses the same CRD name, `locusttests.locust.io`, with an incompatible schema. Its Helm chart installs over this operator without an error, and then both operators act on the same tests. If it's already in the cluster, installing this chart fails.

## Why Choose This Operator

!!! success "Battle-Tested Reliability"

    - **Battle-Tested** - Production use on AWS EKS since 2022
    - **Comprehensive documentation** - Comprehensive coverage of getting started, API reference, architecture, security, FAQ, and migration guides
    - **Go-native performance** - Sub-second startup time, 75 MB container image, 64 MB memory footprint
    - **Feature-rich capabilities** - OpenTelemetry integration, validation webhooks, pod health monitoring, immutable test guarantee
    - **Active development** - Continuous improvement with community feedback and contributions

## Performance Benchmarks

All metrics measured from production deployment on AWS EKS. Container images measured via `docker images`, memory usage via Kubernetes metrics-server, startup time as duration to pod Ready state.

### Container Image Size

| Metric | This Operator (Go) | Previous Version (Java) |
|--------|:------------------:|:-----------------------:|
| Image size | 75 MB | 325 MB |
| Reduction | 77% smaller | — |

**Source:** `docker images` output

### Runtime Performance

| Metric | This Operator (Go) | Previous Version (Java) |
|--------|:------------------:|:-----------------------:|
| Memory usage (idle) | 64 MB | 256 MB |
| Startup time | < 1 second | ~60 seconds |

**Source:** Kubernetes metrics-server and pod Ready state timing

**Methodology:** Measurements from production deployment on AWS EKS. Container images measured via `docker images`, memory via Kubernetes metrics-server, startup time as duration to pod Ready state.

**Note:** Performance data for locustio/k8s-operator and k6 Operator is not published by their maintainers.

## Decision Guide

!!! tip "Choose This Operator when..."

    - Running Locust tests in CI/CD pipelines regularly
    - Need automated test lifecycle management (create, run, pass/fail result)
    - Want immutability guarantees (no mid-test changes)
    - Require OpenTelemetry observability
    - Multiple teams sharing a cluster need governance and isolation
    - Need pod health monitoring and status conditions
    - Want validation webhooks to catch configuration errors before deployment

!!! info "Choose k6 Operator when..."

    - Using k6 (not Locust) for load testing
    - Need Grafana Cloud integration for observability
    - Prefer k6 scripting language and ecosystem
    - Part of the Grafana observability stack

!!! info "Choose Manual Deployment when..."

    - Learning Locust on Kubernetes for the first time
    - Need maximum flexibility and customization
    - Running a one-off test in a development environment
    - Want to understand the underlying Kubernetes primitives
    - Have specific requirements not covered by existing solutions

## Migration Paths

### From Manual Deployment to Operator

If you're currently using raw Kubernetes manifests (Deployments, Services, ConfigMaps), migrating to the operator is straightforward:

1. Keep your existing ConfigMap with test scripts
2. Create a LocustTest CR that references your ConfigMap
3. Deploy the CR - the operator handles the rest

**Example:**

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: my-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-existing-configmap  # Reference your existing ConfigMap
  master:
    command: "--locustfile /lotest/src/test.py --host https://example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
```

[:octicons-arrow-right-24: Get started with the operator](getting_started/index.md)

### From Helm Chart to Operator

If you're using the community Locust Helm chart ([deliveryhero/locust](https://github.com/deliveryhero/helm-charts/tree/master/stable/locust)), you can map your Helm values to LocustTest CR fields:

- Helm `image.repository` and `image.tag` → CR `spec.image`
- Helm `loadtest.locust_host` → `--host` in CR `spec.master.command`
- Helm `loadtest.locust_locustfile` → `--locustfile /lotest/src/<name>` in CR `spec.master.command` and `spec.worker.command`
- Helm `master.args` → CR `spec.master.command`
- Helm `worker.replicas` → CR `spec.worker.replicas`
- Helm `loadtest.locust_locustfile_configmap` → CR `spec.testFiles.configMapRef`
- Helm `loadtest.locust_lib_configmap` → CR `spec.testFiles.libConfigMapRef`

The operator provides additional capabilities like a TTL for finished Jobs, validation webhooks (opt-in), and OpenTelemetry integration that aren't available in the Helm chart.

[:octicons-arrow-right-24: See detailed field mapping in the migration guide](migration.md#field-mapping-reference)

### From v1 Operator to v2 Operator

If you're already using v1 of the Locust Kubernetes Operator, you can keep your manifests. [Delete existing tests before the upgrade](migration.md#before-you-begin), because they don't carry over. What you get:

- **Backward compatibility**: v1 manifests continue to work if you enable the conversion webhook
- **New features**: Access OpenTelemetry, secret injection, volume mounting, separate resource specs
- **Performance**: 75% smaller memory footprint, sub-second startup time

[:octicons-arrow-right-24: Complete v1-to-v2 migration guide](migration.md)

## Ready to Get Started?

The Locust Kubernetes Operator provides comprehensive lifecycle management for running Locust tests on Kubernetes, with features designed for CI/CD pipelines and production environments.

[:octicons-arrow-right-24: Get started in 5 minutes](getting_started/index.md){ .md-button .md-button--primary }
