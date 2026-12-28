# Locust on Kubernetes: a practical guide

[Locust](https://locust.io/) is happy on a laptop until one machine can't produce the load you need. At that point you switch to Locust's distributed mode, and Kubernetes is a natural place to run it: you get as many worker pods as the cluster can schedule, the test runs close to the system under test, and the whole thing can be started from a CI job.

This page explains how distributed Locust maps onto Kubernetes, compares the three usual ways of deploying it, and then walks through a complete run with the Locust Kubernetes Operator (this project). If you only want the commands, skip to the [walkthrough](#walkthrough-with-the-locust-kubernetes-operator).

## How distributed Locust works on Kubernetes

A distributed Locust run has one **master** and any number of **workers**.

- The master doesn't simulate users. It hands out work, collects statistics from the workers, serves the web UI on port 8089 and listens for workers on port 5557.
- Each worker runs the simulated users from your locustfile and reports back to the master.

On Kubernetes that turns into:

```
flowchart LR
    CM[(ConfigMap<br/>locustfile)] -.-> M
    CM -.-> W1
    CM -.-> W2
    CM -.-> W3
    subgraph cluster [Kubernetes namespace]
        M[Master pod<br/>--master] --- S[Service<br/>port 5557]
        W1[Worker pod] --> S
        W2[Worker pod] --> S
        W3[Worker pod] --> S
    end
    W1 & W2 & W3 ==load==> T[System under test]
```

- one pod running `locust --master`
- a Service in front of it, so workers have a stable address for port 5557 (to open the web UI, forward port 8089 of the master)
- N pods running `locust --worker --master-host=<service>`
- your locustfile in a ConfigMap (or baked into an image) mounted into every pod, because master and workers must run the same file

A few things catch people out the first time:

- **One CPU core per worker.** A Locust process uses a single core. Adding users to a worker that's already at 100% CPU doesn't add load, it just skews response times. Locust logs a warning when a worker goes above 90% CPU; when you see it, add workers rather than users.
- **Start-up order.** Workers keep retrying for a while until the master is reachable, so order doesn't matter much, but the master should wait until all workers have connected before it starts. Locust's `--expect-workers` flag does that. With this operator, you can also [start the workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).
- **Knowing when a run has finished.** With `--headless` and `--run-time`, Locust exits on its own when the time is up. `--autostart` keeps the web UI running, so it only exits if you add `--autoquit`. Either way, Locust's exit code tells you whether the run had failures. Without these flags, pods sit there after the test and nobody knows whether it passed.
- **Cleaning up.** Every run leaves pods, a Service and usually a ConfigMap behind unless something removes them.

## Three ways to deploy it

### Plain manifests

You write the master Deployment or Job, the Service, the worker Deployment and the ConfigMap yourself. Locust's own docs on [distributed load generation](https://docs.locust.io/en/stable/running-distributed.html) cover the flags.

This is the best way to learn how the pieces fit, and there's nothing extra to install. The cost shows up later: you own start-up flags, waiting for the result, re-runs (usually "delete everything and apply again") and clean-up, and running two tests side by side means templating names yourself.

### A Helm chart

The community [`deliveryhero/locust`](https://github.com/deliveryhero/helm-charts/tree/master/stable/locust) chart templates the master, workers and ConfigMaps for you, and worker count is a value.

It suits a long-lived Locust installation that people drive from the web UI. It's less suited to automated runs: the chart deploys Deployments that keep running after a test, so there's no built-in notion of a test finishing, passing or failing, and a CI job needs its own scripting around `helm install` and `helm uninstall`.

### An operator

With an operator, each test is a Kubernetes object. You `kubectl apply` a `LocustTest`, the operator creates the master, workers and Service, reports progress in the object's status, and removes what it created when you delete it.

[Compare alternatives](https://abdelrhmanhamouda.github.io/locust-k8s-operator/comparison/index.md) has the feature-by-feature table.

### At a glance

|                                 | Plain manifests                                | Helm chart             | Operator                                                |
| ------------------------------- | ---------------------------------------------- | ---------------------- | ------------------------------------------------------- |
| Extra components in the cluster | None                                           | None                   | Operator Deployment and a CRD                           |
| Start a run                     | `kubectl apply` several objects                | `helm install`         | `kubectl apply` one `LocustTest`                        |
| Knows when a run has finished   | If the master is a Job (`Complete` / `Failed`) | No                     | Yes (status phase)                                      |
| Pass/fail for CI                | From the master Job, if you use one            | Script it yourself     | `Succeeded` / `Failed` phase                            |
| Clean-up                        | Manual                                         | `helm uninstall`       | Delete the `LocustTest`; a TTL can remove finished Jobs |
| Several tests at once           | Rename everything                              | One release per test   | One `LocustTest` per test                               |
| Flexibility                     | Anything Kubernetes allows                     | What the chart exposes | What the CRD exposes                                    |

If you run a load test once to learn, plain manifests are fine. If load tests are part of your release process, the lifecycle handling in an operator saves you writing it yourself.

## Walkthrough with the Locust Kubernetes Operator

You'll need a Kubernetes 1.29+ cluster (Kind, Minikube or any managed cluster), `kubectl` and Helm 3. This is the same flow as the [Quick Start](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md), with a bit more explanation.

### 1. Install the operator

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update

helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace
```

This installs the `LocustTest` CRD and the operator Deployment. [Install the operator](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md) lists the chart values, including webhooks and the optional OpenTelemetry collector.

### 2. Start something to test

Only send load to systems that you own or are allowed to test. For this walkthrough, run a small web server in the cluster:

```bash
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m
```

The test in step 4 reaches it as `http://demo-target`. That short name only works within one namespace, so create the target and the test in the same one.

### 3. Put your locustfile in a ConfigMap

```bash
cat > demo_test.py << 'EOF'
from locust import HttpUser, between, task

class DemoUser(HttpUser):
    wait_time = between(1, 2)

    @task
    def get_homepage(self):
        self.client.get("/", timeout=10)
EOF

kubectl create configmap demo-test --from-file=demo_test.py
```

The operator mounts the ConfigMap at `/lotest/src/` in the master and every worker.

Small helper files can go into the same ConfigMap: repeat `--from-file` for each one. A plain `import` then works.

For helpers that several tests share, make a second ConfigMap and name it in `testFiles.libConfigMapRef`. Its files can be imported the same way:

```bash
kubectl create configmap shared-helpers --from-file=shop_helpers.py
```

```yaml
spec:
  testFiles:
    configMapRef: demo-test
    libConfigMapRef: shared-helpers # the test script can `import shop_helpers`
```

### 4. Describe the test

demo.yaml

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: demo-test
  master:
    command: >-
      --locustfile /lotest/src/demo_test.py
      --host http://demo-target
      --users 10 --spawn-rate 2 --run-time 1m
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
```

```bash
kubectl apply -f demo.yaml
```

You only pass your own Locust flags. The operator adds `--master`, `--expect-workers`, `--autostart` and `--autoquit 60` to the master, and `--worker --master-host=demo-master` to the workers. It creates a `demo-master` Job, a `demo-worker` Job with two pods, and a `demo-master` Service.

### 5. Watch it run

```bash
kubectl get locusttest demo -w
```

```text
NAME   PHASE       WORKERS   CONNECTED   AGE
demo   Pending     2                     2s
demo   Running     2                     3s
demo   Running     2         2           15s
demo   Succeeded   2         2           2m20s
```

The one-minute run takes a bit more than two minutes, because `--autoquit 60` keeps the web UI open for another 60 seconds after the load has stopped.

`CONNECTED` counts worker pods that became ready and is empty while there are none. It can be a little ahead of the workers that have joined the master. If it stays below `WORKERS`, the [FAQ](https://abdelrhmanhamouda.github.io/locust-k8s-operator/faq/#workers-show-0n-connected) has the usual causes. [Monitor test status](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) explains every phase and condition.

### 6. Look at the results

While the test is running, the Locust web UI is on the master:

```bash
kubectl port-forward job/demo-master 8089:8089
```

Then open <http://localhost:8089>.

Once it's finished, the summary table is in the master's log:

```bash
kubectl logs job/demo-master
```

For anything longer-lived than a log:

- **Metrics.** Locust's native OpenTelemetry export, or the Prometheus exporter sidecar the operator adds to the master. Both are covered in [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md).
- **Report files.** Add Locust's `--csv` or `--html` flags to the master command and write to a volume you [mount into the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md).

### 7. Clean up

```bash
kubectl delete locusttest demo
kubectl delete configmap demo-test
kubectl delete service,deployment demo-target
```

Deleting the `LocustTest` removes its Jobs, pods and Service. To have the Jobs and pods of finished tests removed for you, set a [TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md). The `LocustTest` itself stays until you delete it.

## Running it from CI

A finished test ends in the `Succeeded` or `Failed` phase, and the `TestCompleted` condition turns `True` either way. A pipeline step can therefore apply the test, wait, and fail the build if the run failed. This script uses `demo_test.py` and `demo.yaml` from the walkthrough. Change `--host` in `demo.yaml` to the system you want to test first.

```bash
#!/usr/bin/env bash
set -euo pipefail

TEST_NAME="checkout-$(date +%Y%m%d-%H%M%S)"

# Runs when the script ends, also after an error: keep the results, then stop the load
finish() {
  result=$?
  kubectl get locusttest "${TEST_NAME}" -o yaml > locust-status.yaml || echo "No status" >&2
  kubectl logs "job/${TEST_NAME}-master" > locust-summary.txt || echo "No master log" >&2
  kubectl delete locusttest "${TEST_NAME}" --ignore-not-found || result=1
  exit "$result"
}
trap finish EXIT

# Creates the ConfigMap, or updates it if it exists
kubectl create configmap demo-test --from-file=demo_test.py \
  --dry-run=client -o yaml | kubectl apply -f -

sed "s/name: demo$/name: ${TEST_NAME}/" demo.yaml | kubectl apply -f -

kubectl wait "locusttest/${TEST_NAME}" \
  --for=condition=TestCompleted --timeout=15m

# Say why, then fail unless the test passed
kubectl get locusttest "${TEST_NAME}" \
  -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
PHASE=$(kubectl get locusttest "${TEST_NAME}" -o jsonpath='{.status.phase}')
[ "$PHASE" = "Succeeded" ]
```

The `trap` matters: without it, a timeout of `kubectl wait` ends the script before the clean-up, and the test keeps sending load.

Some notes for pipelines:

- Use a unique name per run. The operator ignores changes to the spec of an existing `LocustTest` and only sets its `SpecDrifted` condition, so re-running means a new object (or delete and re-apply).

- By default Locust exits with code 1 if any request failed, and the operator turns that into `Failed`. To decide on response times and a failure ratio instead, set `thresholds`:

  ```yaml
  spec:
    thresholds:
      p95: 800ms
      failureRatio: "1%"
  ```

  If a limit is exceeded, the test becomes `Failed` and its status says by how much. If you set thresholds without `failureRatio`, failed requests alone don't fail the test. This needs version 2.4.0 or later of the operator and Locust 2.11.0 or later. [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) has the details.

- To shorten the run, set `spec.master.autoquit.timeout: 5`. By default, Locust waits another 60 seconds after the test, for people who look at the web UI.

- The [CI/CD tutorial](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md) has a complete GitHub Actions workflow, including saving the results as build artefacts and running on a schedule.

- Pin the Locust image tag so a run today and a run next month use the same Locust.

## Scaling workers

Set `spec.worker.replicas` (1 to 500). What limits a worker is its request rate, not its number of users: Locust can run thousands of users in one process if they send few requests, and a simple test can make more than a thousand requests per second per process. So start with one worker that has a full CPU core, and measure its requests per second and CPU use. Add workers when the CPU gets close to 100% before you reach the load you need. Switching to Locust's `FastHttpUser` also gets noticeably more requests out of each core.

Because the operator ignores changes to an existing test, changing the worker count means deleting the test and applying it again. [Scale worker replicas](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md) covers sizing in more detail, and [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) covers CPU and memory requests. To keep load generators off your application nodes, use [node selectors](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md), [affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) or [tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md).

## Where to go next

- [Your First Load Test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md): a more realistic test with several user tasks.
- [Inject secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md): API tokens and credentials for the system under test.
- [Production Deployment](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/production-deployment/index.md): resources, scheduling and observability for larger runs.
- [FAQ](https://abdelrhmanhamouda.github.io/locust-k8s-operator/faq/index.md): common problems and how to fix them.
