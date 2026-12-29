# Locust Kubernetes Operator

Runs distributed Locust load tests on Kubernetes. A test and its limits are described in a `LocustTest` custom resource. The operator creates the Jobs for the master and the workers and the Service between them, follows the test until it's done, and fails it if a limit was exceeded. That way a load test can serve as a quality gate in a pipeline.

## Install

Needs Kubernetes 1.29 or newer and Helm 3. Limits need version 2.4.0 or later of the operator and Locust 2.11.0 or later.

Install

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm install locust-operator locust-k8s-operator/locust-k8s-operator --namespace locust-system --create-namespace
```

[Install with Helm](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md>) also covers upgrades and webhooks, and [Helm values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md>) lists all settings. For clusters that manage operators with OLM, see [Install with OLM](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/index.md>).

An AI agent can do the installation, the test and the report. Give it this prompt, which sends it to [the page for agents](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/index.md>):

Prompt

```text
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

checkout.yaml

```yaml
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

shell

```bash
kubectl apply -f checkout.yaml
kubectl wait locusttest/checkout --for=condition=TestCompleted --timeout=15m
test "$(kubectl get locusttest checkout -o jsonpath='{.status.phase}')" = Succeeded
```

`TestCompleted` becomes true for passed and for failed tests, so the last command checks the phase. It exits with 0 if the test passed and with 1 if it failed.

The numbers and the reason are in the status of the `LocustTest`, and stay there after the pods are gone. This is the status of a test that exceeded a limit:

Status of the failed test

```yaml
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

- [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md>): the first test in five minutes
- [For AI agents](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/index.md>): the whole way from the installation to the result, on one page
- [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>): a complete pipeline
- [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>): all limits, and how they are measured
- [API reference](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md>): every field of the `LocustTest`
- [Troubleshooting](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md>): what to do if a test doesn't start or finish
- [Verify the operator image and chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#verify-the-operator-image-and-chart>): provenance, signatures and SBOMs
