---
title: Features
description: What the Locust Kubernetes Operator does - test lifecycle, CI/CD runs, worker scaling, secrets and volumes, pod scheduling, OpenTelemetry and Prometheus metrics.
tags:
  - features
  - capabilities
  - cloud native
  - kubernetes
  - automation
---

# Features

<div class="grid cards" markdown>

-   <a id="cloud-native"></a> :material-cloud-check: **Cloud Native & Kubernetes Integration**

    ---

    A test is a `LocustTest` custom resource. The operator creates the master and worker Jobs and the master Service on any cluster with Kubernetes 1.29 or newer.

    [:octicons-arrow-right-24: How it works](how_does_it_work.md)

-   <a id="automation"></a> :material-robot-happy: **Automation & CI/CD**

    ---

    Start a test from a pipeline and wait for the result. [Thresholds](how-to-guides/configuration/set-thresholds.md) fail a test that is too slow or has too many errors.

    [:octicons-arrow-right-24: CI/CD integration tutorial](tutorials/ci-cd-integration.md)

-   <a id="governance"></a> :material-shield-check: **Governance & Resource Management**

    ---

    Set resource requests and limits for all tests in the Helm values, or per test. Master and worker pods have their own resources, labels and annotations. CPU limits can be turned off for performance-sensitive tests.

    [:octicons-arrow-right-24: Configure resources](how-to-guides/configuration/configure-resources.md)

-   <a id="observability"></a> :material-chart-bar: **Observability & Monitoring**

    ---

    By default, a sidecar exports the metrics of a test for Prometheus. Locust can send traces and metrics to an OpenTelemetry Collector instead, which needs a [Locust image with the OpenTelemetry packages](how-to-guides/observability/configure-opentelemetry.md#prerequisites).

    [:octicons-arrow-right-24: Configure OpenTelemetry](how-to-guides/observability/configure-opentelemetry.md) · [:octicons-arrow-right-24: Metrics reference](metrics_and_dashboards.md)

-   :material-list-status: **Status Tracking**

    ---

    The status of a test has its phase (Pending, Running, Succeeded, Failed), Kubernetes conditions, and the number of workers that became ready.

    [:octicons-arrow-right-24: Monitor test status](how-to-guides/observability/monitor-test-status.md) · [:octicons-arrow-right-24: API Reference](api_reference.md#status-fields)

-   :material-broom: **Automatic Cleanup**

    ---

    Set a TTL to have the Jobs and pods of finished tests removed for you. By default they stay until you delete the test.

    [:octicons-arrow-right-24: Configure TTL](how-to-guides/configuration/configure-ttl.md)

-   :material-layers-triple: **Test Isolation & Parallelism**

    ---

    Run several tests at the same time. Each test has its own Jobs, pods and Service. Tests can still compete for the CPU and network of the nodes they share.

    [:octicons-arrow-right-24: How it works](how_does_it_work.md)

-   :material-key-variant: **Secret & ConfigMap Injection**

    ---

    Pass credentials, API keys and configuration from Secrets and ConfigMaps to the test, as environment variables with an optional prefix or as files.

    [:octicons-arrow-right-24: Inject secrets](how-to-guides/security/inject-secrets.md)

-   :material-harddisk: **Volume Mounting**

    ---

    Mount test data, certificates and configuration files from PersistentVolumes, ConfigMaps or Secrets into the master, the workers or both.

    [:octicons-arrow-right-24: Mount volumes](how-to-guides/configuration/mount-volumes.md)

-   :material-folder-multiple: **Lib ConfigMap Support**

    ---

    Mount shared Python modules from a ConfigMap, without changing the test files or the image. This is like `locust_lib_configmap` of the community Locust Helm chart.

    [:octicons-arrow-right-24: API Reference](api_reference.md#testfilesconfig)

-   :material-docker: **Private Image Registry Support**

    ---

    Use Locust images from private registries with `imagePullSecrets` and `imagePullPolicy`.

    [:octicons-arrow-right-24: Use private registry](how-to-guides/configuration/use-private-registry.md)

-   :material-kubernetes: **Advanced Scheduling**

    ---

    Run tests on dedicated nodes, in specific availability zones, or under sandboxed runtimes such as gVisor or Kata Containers.

    [:octicons-arrow-right-24: Use node affinity](how-to-guides/scaling/use-node-affinity.md) · [:octicons-arrow-right-24: Configure tolerations](how-to-guides/scaling/configure-tolerations.md) · [:octicons-arrow-right-24: Use node selector](how-to-guides/scaling/use-node-selector.md) · [:octicons-arrow-right-24: Use a runtime class](how-to-guides/scaling/use-runtime-class.md)

-   :material-apache-kafka: **Kafka & AWS MSK Integration**

    ---

    Test event-driven systems that use Kafka or AWS MSK, including clusters that need authentication.

    [:octicons-arrow-right-24: Configure Kafka](how-to-guides/configuration/configure-kafka.md)

</div>
