---
title: Locust operator comparison
description: Compare the Locust Kubernetes Operator with alternatives for running Locust load tests on Kubernetes. Includes the k6 operator and manual deployment. Feature comparison, performance benchmarks, decision guide, and migration paths.
---

# Comparison: Locust on Kubernetes

When running Locust load tests on Kubernetes, you have three main approaches to choose from:

1. **Locust Kubernetes Operator** (this project): a custom resource for each test. In production use on AWS EKS since 2022
2. **k6 Operator** (Grafana): distributed k6 tests on Kubernetes
3. **Manual deployment**: your own Kubernetes manifests (Deployments, Services, ConfigMaps)

For a walkthrough of how distributed Locust runs on Kubernetes in the first place, see [Locust on Kubernetes](locust-on-kubernetes.md).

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

## Performance Benchmarks

These figures compare the operator only with its own previous version, which was written in Java. They come from a production deployment on AWS EKS: the image size from `docker images`, the memory from the Kubernetes metrics-server, and the startup time until the pod was Ready.

| Metric | This Operator (Go) | Previous Version (Java) |
|--------|:------------------:|:-----------------------:|
| Image size | 75 MB | 325 MB |
| Memory usage (idle) | 64 MB | 256 MB |
| Startup time | < 1 second | ~60 seconds |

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

1. Keep your existing ConfigMap with test scripts
2. Create a LocustTest CR that references your ConfigMap
3. Deploy the CR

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

### From v1 Operator to v2 Operator

You can keep your v1 manifests if you enable the conversion webhook. [Delete existing tests before the upgrade](migration.md#before-you-begin), because they don't carry over. The migration guide also has a [field mapping](migration.md#field-mapping-reference) from v1 to v2.

[:octicons-arrow-right-24: Complete v1-to-v2 migration guide](migration.md)
