<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/images/logo-dark.svg">
    <img src="docs/assets/images/logo-light.svg" alt="Locust Kubernetes Operator logo" width="96" height="96">
  </picture>
</p>

<h1 align="center">Locust Kubernetes Operator</h1>

<p align="center">
Kubernetes operator for <a href="https://github.com/locustio/locust">Locust</a>. Run distributed Locust load tests on Kubernetes as a <code>LocustTest</code> custom resource, from a laptop cluster or a CI pipeline.
</p>

Docs: [abdelrhmanhamouda.github.io/locust-k8s-operator](https://abdelrhmanhamouda.github.io/locust-k8s-operator/) · [Quick start](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/) · [Compare alternatives](https://abdelrhmanhamouda.github.io/locust-k8s-operator/comparison/) · New to Locust on Kubernetes? Read the [practical guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/locust-on-kubernetes/).

For AI agents: [how to run a test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/) on one page, and all docs as Markdown in [llms.txt](https://abdelrhmanhamouda.github.io/locust-k8s-operator/llms.txt).

-----------------------------

[//]: # (Badges)
[![Latest release][release]][release-url]
[![CI Pipeline][pipeline-status]][pipeline-status-url]
[![Security scan][security-scan]][security-scan-url]
[![OpenSSF Best Practices][best-practices]][best-practices-url]
[![Test coverage][code-coverage]][code-coverage-url]
[![Artifact Hub][artifact-hub]][artifact-hub-url]
[![Image pulls][docker-pulls]][docker-url]

## At a Glance

You describe a load test as a `LocustTest` custom resource. The operator creates the master, the workers and the Service between them, tracks the run, and tells you whether it passed. For more load, add worker replicas. When you delete the `LocustTest`, its Jobs, pods and Service are removed too.

It runs on any cluster with Kubernetes 1.29 or newer.

## What You Get

**Automation and CI.** Start a test from a pipeline and wait for the result. [Thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/) fail a test that is too slow or has too many errors.

**Observability.** By default, a sidecar exports the metrics of a test for Prometheus. Locust can export traces and metrics with OpenTelemetry instead, which needs [an image with the OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites).

**Resources and scheduling.** Set resource requests and limits for all tests in the Helm values, or per test. Choose the nodes with node selectors, affinity and tolerations, or a sandboxed runtime such as gVisor with `runtimeClassName`.

**Secrets and volumes.** Pass credentials and configuration from Secrets and ConfigMaps to the test, as environment variables or as files. Mount test data into the master, the workers or both. Images can come from private registries.

**Kafka and AWS MSK.** Test event-driven systems, including clusters that need authentication. This needs [an image with a Kafka client](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/#prerequisites).

Each test has its own Jobs, pods and Service, so you can run several at once, and an optional TTL removes the Jobs and pods of finished runs. The [guides](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/) show how to set up each of these.

## Quick Start

### Prerequisites

Kubernetes **1.29 or newer**, and Helm 3.x to install the chart.

### Installation

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace
```

Or from the repository:

```bash
helm install locust-operator charts/locust-k8s-operator/ \
  --namespace locust-system --create-namespace
```

If your cluster manages its operators with OLM, see [Install with OLM](https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/).

Already have `locust.io/v1` manifests? They keep working if you enable the conversion webhook, which is off by default. The [migration guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/) walks through moving to `v2`. The v1 API is deprecated and slated for removal in v3.

## Adopters

Using the operator? Add your organisation to [ADOPTERS.md](ADOPTERS.md) with a pull request. It helps other teams judge whether the project fits them, and it helps the maintainers decide what to work on next.

## Contribute

The project is actively maintained. If you have a request or want to chat, come say hi in [the issues](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues). [CONTRIBUTING.md](CONTRIBUTING.md) has the development setup.

## License

Open source licensed under Apache-2.0 license (see LICENSE file for details).

[//]: # (Release badge)
[release]: https://img.shields.io/github/v/tag/AbdelrhmanHamouda/locust-k8s-operator?sort=semver&filter=!*-*&label=release&color=62666d
[release-url]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases/latest

[//]: # (Artifact Hub badge)
[artifact-hub]: https://img.shields.io/endpoint?url=https%3A%2F%2Fartifacthub.io%2Fbadge%2Frepository%2Flocust-k8s-operator
[artifact-hub-url]: https://artifacthub.io/packages/helm/locust-k8s-operator/locust-k8s-operator

[//]: # (Pipeline status badge)
[pipeline-status]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/ci.yaml/badge.svg?branch=master
[pipeline-status-url]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/ci.yaml

[//]: # (Security scan badge)
[security-scan]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/security-scan-scheduled.yaml/badge.svg?branch=master
[security-scan-url]: https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/security-scan-scheduled.yaml

[//]: # (OpenSSF Best Practices badge)
[best-practices]: https://www.bestpractices.dev/projects/18968/badge
[best-practices-url]: https://www.bestpractices.dev/projects/18968

[//]: # (Code coverage badge)
[code-coverage]: https://app.codacy.com/project/badge/Coverage/70b76e69dbde4a9ebfd36ad5ccf6de78?branch=master
[code-coverage-url]: https://app.codacy.com/gh/AbdelrhmanHamouda/locust-k8s-operator/dashboard?utm_source=gh&utm_medium=referral&utm_content=&utm_campaign=Badge_coverage

[//]: # (Docker badge)
[docker-url]: https://hub.docker.com/r/lotest/locust-k8s-operator
[docker-pulls]:https://img.shields.io/docker/pulls/lotest/locust-k8s-operator?style=flat&logo=docker&logoColor=white&label=Image%20Pulls&color=62666d&link=https%3A%2F%2Fhub.docker.com%2Fr%2Flotest%2Flocust-k8s-operator
