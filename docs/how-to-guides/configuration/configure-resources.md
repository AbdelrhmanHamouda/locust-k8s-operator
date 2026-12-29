---
title: Set CPU and memory
description: Set CPU and memory requests and limits for Locust master and worker pods, for all tests in the Helm values or for one test, and cap what a team can use.
---

# Set CPU and memory

Requests and limits come from the Helm values for all tests, or from the LocustTest for one test. Without either, the defaults of the chart apply.

## Values to start with { #resource-sizing-guidelines }

Measure the test and adjust these values:

| Pod | CPU request | Memory | Replicas |
|-----|-------------|--------|----------|
| Master | 100-500m. It coordinates and doesn't generate load | 256-512Mi, depending on test complexity and UI usage | Always 1 |
| Worker | 500-1000m, depending on the test script. A Locust process uses at most one core | 512Mi-1Gi, depending on data handling | Depends on the request rate, see [Scale workers](../scaling/scale-workers.md) |

## For one test

Master and workers have separate settings:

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
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
    resources:
      requests:
        memory: "256Mi"
        cpu: "100m"
      limits:
        memory: "512Mi"
        cpu: "500m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 10
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"
        cpu: "1000m"
```

Check what the pods got, and what they use while the test runs:

```bash
kubectl describe pod -l performance-test-pod-name=checkout-master | grep -A 10 "Limits:\|Requests:"
kubectl top pod -l performance-test-name=checkout
```

A container that exceeds its memory limit is killed (`OOMKilled`), and one that reaches its CPU limit is throttled.

## For all tests

These are the defaults of the chart:

```yaml title="values.yaml"
locustPods:
  resources:
    requests:
      cpu: "250m"
      memory: "128Mi"
      ephemeralStorage: 30M  # Scratch space for logs and temporary files
    limits:
      cpu: "1000m"
      memory: "1024Mi"
      ephemeralStorage: 50M  # A pod that uses more is evicted
```

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

If the operator was installed with OLM, [set the variables in the Subscription](../../olm.md#change-settings) instead.

A test can override these values, so they are no maximum. To set one, see [Enforce a maximum](#enforce-a-maximum).

## Which setting applies { #resource-precedence-chain }

The first of these that is set wins:

1. `spec.master.resources` or `spec.worker.resources` of the LocustTest. They replace the Helm values completely.
2. The Helm values `locustPods.masterResources` or `locustPods.workerResources`. Fields that they leave out come from the next level.
3. The Helm value `locustPods.resources`.

With these Helm values, workers get `cpu: "250m"` and `memory: "512Mi"`:

```yaml title="values.yaml"
locustPods:
  resources:
    requests:
      cpu: "250m"
      memory: "128Mi"
  workerResources:
    requests:
      memory: "512Mi"
```

If a LocustTest sets `spec.worker.resources`, neither of the two values applies to its workers. A test that sets only `requests` therefore runs without limits.

## Run without a CPU limit { #disable-cpu-limits-for-performance-tests }

A CPU limit can throttle the load generation. To let the workers use all free CPU of the node, leave it out:

```yaml
spec:
  worker:
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"  # No CPU limit
```

The pods can then take CPU from other workloads on the same node, so [run such tests on dedicated nodes](../scaling/choose-nodes.md#example-dedicated-node-pool).

## Enforce a maximum

To cap what a team can use, add a LimitRange and a ResourceQuota to the namespace of its tests:

```yaml
apiVersion: v1
kind: LimitRange
metadata:
  name: load-tests
  namespace: team-a
spec:
  limits:
    - type: Container
      max:
        cpu: "1"
        memory: 1Gi
      default:  # The limit of a container that has none
        cpu: "1"
        memory: 1Gi
      defaultRequest:  # The request of a container that has none. Without it, Kubernetes takes the limit
        cpu: 250m
        memory: 128Mi
---
apiVersion: v1
kind: ResourceQuota
metadata:
  name: load-tests
  namespace: team-a
spec:
  hard:  # Enough for one test with 10 workers and the default resources
    limits.cpu: "12"
    limits.memory: 12Gi
```

Kubernetes refuses pods that exceed one of the two. The test then stays `Running` without them, see [My test is Running, but there are no pods](../../troubleshooting.md#my-test-is-running-but-there-are-no-pods).

Nothing limits how long a test runs. Without `--run-time` in the command of the master, the load only ends when somebody stops it or deletes the test.
