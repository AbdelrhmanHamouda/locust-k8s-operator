# Run large tests

A large test takes CPU from other workloads, and a wrong setting can cost a run of 30 minutes. This page puts the other guides together for a test with 1000 users against a staging environment.

## Prepare the test

1. **Measure one worker.** The number of workers depends on the request rate, not on the number of users. [Work out the number](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#calculate-worker-count>) with the real test script.
2. **Reserve nodes.** On shared nodes the workers compete with other pods for CPU, which slows down those pods and makes the results less reliable. [Label and taint a pool](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md#example-dedicated-node-pool>) for the test.
3. **Set CPU and memory.** Start with [these values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md#resource-sizing-guidelines>). Leave out the CPU limit of the workers, because it can throttle the load generation.
4. **Set limits.** With [thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>), the test fails if it was too slow or had too many errors.
5. **Decide what happens if workers are missing.** Locust waits for all of them without a limit. With `--expect-workers-max-wait`, [the test fails instead](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#if-some-workers-never-join>).
6. **Send metrics somewhere.** [OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>) needs a collector and another image. Without it, Prometheus can collect the [metrics that every test has](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md>).

## Describe the test

This test has 20 workers on labelled and tainted nodes, a login from a Secret, limits and OpenTelemetry. To run it without OpenTelemetry, leave out `observability` and use the image `locustio/locust:2.48.0`.

checkout.yaml

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
  namespace: load-testing
spec:
  image: locustio/locust-otel:2.48.0  # Contains the OpenTelemetry packages
  testFiles:
    configMapRef: checkout-test
  env:
    secretRefs:
      - name: api-credentials  # Sets LOGIN_PASSWORD
  master:
    command: |
      --locustfile /lotest/src/checkout_test.py
      --host https://api.staging.example.com
      --users 1000
      --spawn-rate 50
      --run-time 30m
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"
        cpu: "1000m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 20  # An example. Measure one worker first
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"  # No CPU limit
  thresholds:
    p95: 500ms
    failureRatio: "1%"
  scheduling:
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: workload-type
                  operator: In
                  values:
                    - load-testing
    tolerations:  # Only needed if the nodes are tainted
      - key: dedicated
        operator: Equal
        value: load-testing
        effect: NoSchedule
  observability:
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"
      protocol: "grpc"
      extraEnvVars:
        OTEL_METRIC_EXPORT_INTERVAL: "5000"  # Every 5 seconds instead of every minute
        OTEL_LOGS_EXPORTER: "none"  # Remove this if the collector has a pipeline for logs
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"
```

## Start it

The test script `checkout_test.py` reads the password from `LOGIN_PASSWORD`, like [the example in Inject secrets](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md#method-2-secret-environment-variables>).

```bash
kubectl create namespace load-testing

kubectl create secret generic api-credentials \
  --from-literal=LOGIN_PASSWORD=test-password \
  --namespace load-testing

kubectl create configmap checkout-test \
  --from-file=checkout_test.py \
  --namespace load-testing

kubectl apply -f checkout.yaml
```

## Check it while it runs

```bash
kubectl get locusttest checkout -n load-testing -w
```

```text
NAME       PHASE       WORKERS   CONNECTED   AGE
checkout   Pending     20                    5s
checkout   Running     20        20          45s
checkout   Succeeded   20        20          31m
```

`CONNECTED` should reach 20, and the `NODE` column should show only the reserved nodes:

```bash
kubectl get pods -l performance-test-name=checkout -n load-testing -o wide
```

If something is missing, [follow the test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md>) to find out why. For live statistics, forward the port of the web UI and open [http://localhost:8089](<http://localhost:8089>):

```bash
kubectl port-forward -n load-testing job/checkout-master 8089:8089
```

In a tracing backend such as Jaeger or Tempo, filter by `service.name=checkout`. The [OpenTelemetry guide](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md#step-4-query-traces-and-metrics>) has the queries for Prometheus.

To start such a test from a pipeline, see [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>). [Security](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md>) covers who may create tests, how to handle Secrets and how to restrict the network.
