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

-   :material-scale-balance:{ .lg .middle } **Evaluating Solutions?**

    ---

    Compare the Locust Kubernetes Operator with alternatives in under 30 seconds.

    [:octicons-arrow-right-24: Compare alternatives](comparison.md)

-   :material-rocket-launch:{ .lg .middle } **Ready to Start?**

    ---

    Deploy your first distributed load test on Kubernetes in 5 minutes with our step-by-step guide.

    [:octicons-arrow-right-24: Quick start guide](getting_started/index.md)

-   :material-book-open-variant:{ .lg .middle } **Need API Details?**

    ---

    Jump straight to the complete API field reference, resource configuration, and status lifecycle documentation.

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

## 🚀 Experience the Power of v2.0 { .text-center }

<div class="grid cards" markdown>

-   :material-language-go:{ .lg .middle } __Rebuilt in Go__

    ---

    Experience **60x faster startup times** and a **4x smaller memory footprint**. The entire operator has been rewritten in Go for maximum efficiency and reliability.

    [:octicons-arrow-right-24: Read the migration guide](migration.md)

-   :material-eye-check:{ .lg .middle } __OpenTelemetry__

    ---

    Gain deep visibility with built-in tracing and metrics. No sidecars required—just pure, cloud-native observability.

    [:octicons-arrow-right-24: Learn more](how-to-guides/observability/configure-opentelemetry.md)

-   :material-key-variant:{ .lg .middle } __Secret Injection__

    ---

    Securely manage your test credentials with native Kubernetes Secret and ConfigMap injection directly into your test pods.

    [:octicons-arrow-right-24: Learn more](how-to-guides/security/inject-secrets.md)

-   :material-harddisk:{ .lg .middle } __Volume Mounting__

    ---

    Mount any storage volume to your master and worker pods for flexible test data and configuration management.

    [:octicons-arrow-right-24: Learn more](how-to-guides/configuration/mount-volumes.md)

</div>



## Build for cloud-native performance testing { .text-center }

The _Operator_ is designed to unlock seamless & effortless distributed performance testing in the **_cloud_** and enable **_continuous integration for CI/CD pipelines_**. By design, the entire system is cloud native and focuses on automation and CI practices. One strong feature
about the system is its ability to **horizontally scale** to meet any required performance demands.

### Key capabilities { .text-center }

<div class="grid cards" markdown>

-   :material-cloud-check:{ .lg .middle } __Cloud Native__

    ---

    Leverage the full power of Kubernetes and cloud-native technologies for distributed performance testing.

    [:octicons-arrow-right-24: Learn more](features.md#cloud-native)

-   :material-robot-happy:{ .lg .middle } __Automation & CI__

    ---

    Integrate performance testing directly into your CI/CD pipelines for continuous validation.

    [:octicons-arrow-right-24: Learn more](features.md#automation)

-   :material-shield-check:{ .lg .middle } __Governance__

    ---

    Maintain control over how resources are deployed and used in the cloud.

    [:octicons-arrow-right-24: Learn more](features.md#governance)

-   :material-chart-bar:{ .lg .middle } __Observability__

    ---

    Gain insights into test results and infrastructure usage with built-in observability features.

    [:octicons-arrow-right-24: Learn more](features.md#observability)

</div>

[Check out the full list of features!](features.md)

![Operator feature set](assets/images/operator-feature-set.png "Operator feature set")

## Designed for teams and organizations { .text-center }

<div class="grid" markdown>

<div markdown>

### Who is it for { .text-center }

It is built for performance engineers, DevOps teams, and organizations looking to integrate performance testing into their CI/CD pipelines.

![Whom is the operator built for](assets/images/built-for.png "Built for")

</div>

<div markdown>

### Universal deployment { .text-center }

Due to its design, the _Operator_ can be deployed on any Kubernetes cluster. This means you can have a full cloud-native
performance testing system anywhere in a matter of seconds.

</div>

<div markdown>

### Scalable resources { .text-center }

The only real limit to this approach is the amount of cluster resources a team or organization is willing to dedicate to
performance testing. Scale up or down based on your needs.

</div>

</div>



