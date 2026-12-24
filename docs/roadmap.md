---
title: Roadmap
description: What may come next for the Locust Kubernetes Operator
tags:
  - roadmap
---

# Roadmap

This page lists ideas for the operator. They are not promises, there are no dates, and any of them may change or be dropped.

## Under consideration

- **Scheduled tests:** run a `LocustTest` on a cron schedule. Today you can do this [from a CI pipeline](tutorials/ci-cd-integration.md).
- **Report upload:** copy Locust's reports to object storage before the test pods are removed.
- **Grafana dashboard:** a ready-made dashboard for the metrics described in [Metrics & Dashboards](metrics_and_dashboards.md).
- **Operator metrics:** metrics about the tests themselves, such as how many are running or have failed. Today the operator exposes only the standard controller metrics.

## Planned removals

- **`locust.io/v1` API:** deprecated, and planned for removal in v3. Move to v2 with the [migration guide](migration.md).

## Have your say

If one of these matters to you, or something is missing, open an [issue](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues) or a [discussion](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/discussions) and describe your use case.
