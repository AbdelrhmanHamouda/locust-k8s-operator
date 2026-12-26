---
title: Run Locust load tests on Kubernetes
description: Kubernetes operator for Locust. Run distributed Locust load tests on Kubernetes as a LocustTest custom resource, installed with Helm and built for CI pipelines.
hide:
  - navigation
---

# Locust Kubernetes Operator

<div class="tx-hero">
<p>Run distributed <em>Locust</em> load tests on Kubernetes. You describe a test as a <code>LocustTest</code> resource; the operator starts the master and workers, tracks the run, and tells you whether it passed. New to running Locust on Kubernetes? Start with the <a href="locust-on-kubernetes/">practical guide</a>.</p>
<div class="tx-hero__image">
  <img src="assets/images/undraw_real_time_analytics_cropped.svg" alt="Locust K8s Operator" width="500" draggable="false">
</div>
<div class="tx-hero__content">
  <a href="getting_started/" class="md-button md-button--primary">
    Get started in 5 minutes
  </a>
  <a href="https://github.com/AbdelrhmanHamouda/locust-k8s-operator" class="md-button" target="_blank" rel="noopener noreferrer">
    View on GitHub
  </a>
</div>
</div>

## Find Your Path

<div class="grid cards" markdown>

-   :material-scale-balance:{ .lg .middle } **Evaluating solutions?**

    ---

    Compare the Locust Kubernetes Operator with the k6 operator and plain manifests.

    [:octicons-arrow-right-24: Compare alternatives](comparison.md)

-   :material-rocket-launch:{ .lg .middle } **Ready to start?**

    ---

    Install the operator and run a first distributed load test in 5 minutes.

    [:octicons-arrow-right-24: Quick start guide](getting_started/index.md)

-   :material-book-open-variant:{ .lg .middle } **Need API details?**

    ---

    Look up the fields of the `LocustTest` resource, its phases and its conditions.

    [:octicons-arrow-right-24: API Reference](api_reference.md)

</div>

<div class="badges-section">
  <div class="badges-container">
    <a href="https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/ci.yaml" target="_blank">
      <img src="https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/ci.yaml/badge.svg?branch=master" alt="CI Pipeline" class="badge">
    </a>
    <a href="https://app.codacy.com/gh/AbdelrhmanHamouda/locust-k8s-operator/dashboard?utm_source=gh&utm_medium=referral&utm_content=&utm_campaign=Badge_grade" target="_blank">
      <img src="https://app.codacy.com/project/badge/Grade/70b76e69dbde4a9ebfd36ad5ccf6de78?branch=master" alt="Code Quality" class="badge">
    </a>
    <a href="https://app.codacy.com/gh/AbdelrhmanHamouda/locust-k8s-operator/dashboard?utm_source=gh&utm_medium=referral&utm_content=&utm_campaign=Badge_coverage" target="_blank">
      <img src="https://app.codacy.com/project/badge/Coverage/70b76e69dbde4a9ebfd36ad5ccf6de78?branch=master" alt="Code Coverage" class="badge">
    </a>
    <a href="https://hub.docker.com/r/lotest/locust-k8s-operator" target="_blank">
      <img src="https://img.shields.io/docker/pulls/lotest/locust-k8s-operator?style=flat&logo=docker&logoColor=green&label=Image%20Pulls&color=green" alt="Docker Pulls" class="badge">
    </a>
  </div>
</div>

## What the operator does { .text-center }

<div class="grid cards" markdown>

-   :material-cloud-check:{ .lg .middle } **Runs on any cluster**

    ---

    The operator creates the master, the workers and the Service between them on any cluster with Kubernetes 1.29 or newer. For more load, add worker replicas.

    [:octicons-arrow-right-24: Kubernetes integration](features.md#cloud-native)

-   :material-robot-happy:{ .lg .middle } **Automation & CI**

    ---

    Start a test from a CI/CD pipeline, and let the job fail if the test is too slow or has too many errors.

    [:octicons-arrow-right-24: CI features](features.md#automation)

-   :material-shield-check:{ .lg .middle } **Governance**

    ---

    Set default resource requests and limits for all tests in one place, and override them per test.

    [:octicons-arrow-right-24: Resource management](features.md#governance)

-   :material-chart-bar:{ .lg .middle } **Observability**

    ---

    Collect metrics with Prometheus, or export traces and metrics with OpenTelemetry.

    [:octicons-arrow-right-24: Monitoring](features.md#observability) · [:octicons-arrow-right-24: OpenTelemetry](how-to-guides/observability/configure-opentelemetry.md)

-   :material-key-variant:{ .lg .middle } **Secrets and volumes**

    ---

    Pass credentials from Secrets and ConfigMaps to the test pods, and mount test data from any volume.

    [:octicons-arrow-right-24: Inject secrets](how-to-guides/security/inject-secrets.md) · [:octicons-arrow-right-24: Mount volumes](how-to-guides/configuration/mount-volumes.md)

-   :material-language-go:{ .lg .middle } **Written in Go**

    ---

    Version 2 replaced the Java operator. It starts in under a second and needs about 64 MB of memory.

    [:octicons-arrow-right-24: Migrate from v1](migration.md)

</div>

See the [full list of features](features.md).
