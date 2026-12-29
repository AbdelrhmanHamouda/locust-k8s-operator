---
name: locust-operator
description: Runs distributed Locust load tests on Kubernetes with the Locust Kubernetes Operator. Use when a task mentions a LocustTest resource, locust.io/v2, or load, stress or performance testing of a service on or from a Kubernetes cluster, or when a CI pipeline should fail if a service is too slow.
license: Apache-2.0
compatibility: Needs kubectl with access to a cluster, internet access to read the docs, and Helm 3 to install the operator.
---

# Locust Kubernetes Operator

The instructions are in the docs, so that they fit the latest release. Read this page before doing anything, it has all commands from the installation to the result:

https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/index.md

Only send load to a system whose owner has agreed to it, and never to production unless the user asked for exactly that. If the target or the size of the load isn't clear, ask. Also ask before installing or upgrading the operator.

For anything else, find the page in https://abdelrhmanhamouda.github.io/locust-k8s-operator/llms.txt. If the docs can't be reached, use `kubectl explain locusttest.spec --recursive` for the fields that the installed version has, and say that the docs were not available.
