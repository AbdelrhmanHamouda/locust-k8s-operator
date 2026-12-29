---
template: home.html
title: Run Locust load tests on Kubernetes
description: Run distributed Locust load tests on Kubernetes from a single custom resource. The operator evaluates each run against its limits, so a load test can serve as a quality gate.
# The page is drawn by overrides/home.html, which takes the install commands,
# checkout.yaml, the commands and the status of the failed test from the code blocks below.
# The text below is the Markdown copy of the page.
search:
  exclude: true
# The recorded run of checkout.yaml. All times are seconds after the LocustTest was
# created. A run that is recorded again changes only this block and the code blocks.
run:
  date: 28 December 2026
  scale: 48 # Seconds that fit into the width of the chart
  bars:
    - {name: LocustTest, from: 0, to: 44.3}
    - {name: master, from: 2.8, to: 42.2}
    - {name: worker 1, from: 2.0, to: 41.2}
    - {name: worker 2, from: 2.1, to: 41.3}
  load: {from: 4.3, to: 33.9, users: 10, spawn_rate: 2}
  limits:
    - {key: p95, name: p95, limit: 800ms, of: 800, measured: 26, label: "p95 was 26ms, far below the limit of 800ms"}
    - {key: fail, name: failed, limit: 1%, of: 1, measured: 0, label: "0% of requests failed, the limit is 1%"}
  # The lines of checkout.yaml whose effect the chart shows
  lines:
    - {key: load, has: "--users", label: "--users 10 --spawn-rate 2 --run-time 30s: the load, from 4.3 to 33.9 seconds"}
    - {key: p95, has: ">p95<", label: "p95: 800ms. 26ms were measured"}
    - {key: fail, has: ">failureRatio<", label: "failureRatio: 1%. 0% failed"}
  message: ["Test completed successfully: 185 requests, 0% failed,", "p50 24ms, p95 26ms, p99 29ms"]
# The same test against a slow version of the service
failed:
  answer: 1.2s
---

# Locust Kubernetes Operator

Runs distributed Locust load tests on Kubernetes. A test and its limits are described in a `LocustTest` custom resource. The operator creates the Jobs for the master and the workers and the Service between them, follows the test until it's done, and fails it if a limit was exceeded. That way a load test can serve as a quality gate in a pipeline.

## Install

Needs Kubernetes 1.29 or newer and Helm 3. Limits need version 2.4.0 or later of the operator and Locust 2.11.0 or later.

```bash title="Install"
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm install locust-operator locust-k8s-operator/locust-k8s-operator --namespace locust-system --create-namespace
```

[Install with Helm](helm_deploy.md) also covers upgrades and webhooks, and [Helm values](reference/helm-values.md) lists all settings. For clusters that manage operators with OLM, see [Install with OLM](olm.md).

An AI agent can do the installation, the test and the report. Give it this prompt, which sends it to [the page for agents](agents.md):

```text title="Prompt"
Load test a service with the Locust Kubernetes Operator. Read this guide first,
and stop if you can't open it:
https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/index.md
Ask me for the target, the load and the pass/fail limits, and again before you
install anything. At the end, report the result and delete the test.
```

## Describe a test

The test script `checkout_test.py` is in the ConfigMap `checkout-test`. The operator mounts it at `/lotest/src`. Apply the ConfigMap and the test in the same namespace.

```bash
kubectl create configmap checkout-test --from-file=checkout_test.py
```

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: checkout-test
  master:
    command: >-
      --locustfile /lotest/src/checkout_test.py
      --host http://release
      --users 10 --spawn-rate 2 --run-time 30s
    autoquit: {timeout: 5}
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 2
  thresholds:
    p95: 800ms
    failureRatio: "1%"
```

The operator adds the arguments that connect the master and the workers. With `autoquit`, Locust ends five seconds after the load instead of 60. The operator ignores changes to a test that exists. To run a test again or to change it, delete it and apply it again.

## Read the result

```bash title="shell"
kubectl apply -f checkout.yaml
kubectl wait locusttest/checkout --for=condition=TestCompleted --timeout=15m
test "$(kubectl get locusttest checkout -o jsonpath='{.status.phase}')" = Succeeded
```

`TestCompleted` becomes true for passed and for failed tests, so the last command checks the phase. It exits with 0 if the test passed and with 1 if it failed.

The numbers and the reason are in the status of the `LocustTest`, and stay there after the pods are gone. This is the status of a test that exceeded a limit:

```yaml title="Status of the failed test"
status:
  phase: Failed
  results:
    requests: 106
    failures: 0
    failureRatio: 0%
    p95Milliseconds: 1200
  conditions:
    - type: TestCompleted
      status: "True"
      reason: ThresholdsFailed
      message: p95 1.2s is above 800ms
```

## Where to go next

- [Quick start](getting_started/index.md): the first test in five minutes
- [For AI agents](agents.md): the whole way from the installation to the result, on one page
- [Run in CI](tutorials/ci-cd-integration.md): a complete pipeline
- [Set pass/fail thresholds](how-to-guides/configuration/set-thresholds.md): all limits, and how they are measured
- [API reference](api_reference.md): every field of the `LocustTest`
- [Troubleshooting](troubleshooting.md): what to do if a test doesn't start or finish
- [Verify the operator image and chart](security.md#verify-the-operator-image-and-chart): provenance, signatures and SBOMs
