# Scale workers

Each worker pod generates its share of the load, so more workers can send more requests. `spec.worker.replicas` sets their number, from 1 to 500.

## Work out the number of workers

The request rate usually sets the number, not the user count. A Locust process uses one CPU core. A simple test can make more than a thousand requests per second on it, and thousands of users are fine if they send few requests. Heavy parsing, encryption and large payloads lower the rate, and large payloads also need more memory.

Measure what one worker can do with this test:

1. Start with one worker and add users until its CPU gets close to 100%. Locust logs a warning above 90%.
2. Note the requests per second at that point.
3. Divide the target rate by it, round up and add some room to spare.

A test that should reach 10000 requests per second needs 20 workers if one of them can make 500, and 10 if one can make 1000.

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
    command: |
      --locustfile /lotest/src/checkout_test.py
      --host https://api.example.com
      --users 1000
      --spawn-rate 50
      --run-time 10m
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 20  # 10000 requests per second, 500 for each worker
```

With requests of 500m CPU and 512Mi memory per worker, 20 workers need 10 cores and 10Gi of free memory in the cluster. [Set CPU and memory](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md#resource-sizing-guidelines>) has values to start with.

## Get more requests out of each worker

If the CPU is the limit, change the class of the users before adding workers. Locust's `FastHttpUser` has a faster HTTP client than `HttpUser`. With a test that only sends small requests, one core made about three times as many requests per second. The more the test script does itself, the smaller the difference. Measure one worker again after the change.

```python
from locust import FastHttpUser, task

class Customer(FastHttpUser):
    network_timeout = 10  # Seconds. Replaces timeout=10 in each request
    connection_timeout = 10

    @task
    def list_products(self):
        self.client.get("/products")
```

Most scripts need no other change, but check these points:

- **`timeout` has no effect.** `FastHttpUser` ignores the argument in `self.client.get(..., timeout=10)` without an error, so a server that hangs could pass the test. Set `network_timeout` and `connection_timeout` in the class. The default of both is 60 seconds.
- **There are no traces.** With [OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>), Locust only creates traces for the requests of `HttpUser`.
- **Certificates are not checked** unless the class sets `insecure = False`.
- **It is another client**, not the `requests` library. Scripts that use features of `requests`, such as adapters, have to stay with `HttpUser`.

## Check that all workers run

```bash
kubectl get locusttest checkout -w
kubectl get pods -l performance-test-pod-name=checkout-worker -o wide
```

If `CONNECTED` stays below `WORKERS`, look at the pods that are not running. Usually the cluster has no room for them, the image can't be pulled, or no node matches the [node selector or affinity](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md>). If pods are missing, a quota may have refused them, and `kubectl describe job checkout-worker` shows why.

`CONNECTED` counts pods that became ready. Whether they have connected to the Locust master is only visible in the [master logs](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md#watch-the-progress>).

## Change the number of workers

A running test can't be scaled, because the operator ignores changes to its spec. Delete the test, change `spec.worker.replicas` in the manifest and apply it again:

```bash
kubectl delete locusttest checkout
kubectl apply -f checkout.yaml
```

## What else limits the load

- **Spawn rate:** 5 to 10 users per second and worker is reasonable, so `--spawn-rate 100` to `200` for 20 workers. A rate that is too high overwhelms the workers during ramp-up.
- **Network bandwidth:** 10000 requests per second at 10KB each need 100MB/s, which the cluster network has to handle.
- **Master capacity:** With more than about 50 workers, the master may need more resources, for example requests of `512Mi` memory and `500m` CPU in `spec.master.resources`.
- **More than 500 workers:** Run several LocustTests against the same target, or give each worker more users with `--users` and `--spawn-rate`.

## If some workers never join

The operator starts the master with `--expect-workers` set to `worker.replicas`. Locust starts the load when that many workers have connected, never with fewer. Until then it waits without a limit.

The operator fails the test when it sees that a worker cannot start: the pod is unschedulable, its image cannot be pulled, a ConfigMap or Secret for an environment variable is missing, or the worker crashes. It waits 2 minutes from the creation of the first pod before it does so. If the [workers wait for the master](<#start-workers-after-the-master>), the 2 minutes count from the creation of the first worker pod. A failed worker Job, for instance after a crash, ends this wait at once.

The operator does not see these problems, and the test stays `Running`:

- The pods are never created, for instance because of a quota on CPU, memory or pods.
- The pods wait in `ContainerCreating`, for instance because a mounted ConfigMap or Secret is missing.
- The image name is malformed (`InvalidImageName`).
- The workers run but cannot reach the master. Each worker gives up after about 5 minutes, and only then does the test fail.

To make the test fail in these cases too, or sooner, set a limit in seconds with `--expect-workers-max-wait`. The operator does not set this flag, and passes it on as it is:

```yaml
spec:
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
    extraArgs:
      - "--expect-workers-max-wait=300"  # 5 minutes
```

The time starts when Locust has loaded the test file and run its `init` listeners. Allow for scheduling, new nodes and image pulls of the workers. If the workers wait for the master, their pods are only created around that time, so allow for all of it.

When the limit is reached, the master logs `Gave up waiting for workers to connect` and exits with code 1, and no load is sent. The test becomes `Failed` with the message `Locust exited with code 1`. Locust does not run `quitting` listeners in this case, so the test script cannot add a reason. `connectedWorkers` shows how many worker pods became ready. Worker pods that are still pending stay until the LocustTest is deleted.

The limit has no effect with `autostart: false`, because somebody starts the load by hand.

## Start workers after the master

By default, the pods of the master and the workers are created at the same time. A worker that starts first has to wait until the master is up. To create the worker pods only when the master accepts connections, set the policy `MasterReady`:

```yaml
spec:
  worker:
    replicas: 20
    command: "--locustfile /lotest/src/checkout_test.py"
    startup:
      policy: MasterReady  # Default: Parallel
      timeout: 5m          # How long to wait. Default: 5m. Only valid with MasterReady
```

The load then starts later, because the worker pods are only scheduled, and their images only pulled, after the master is up. The master pod gets a readiness probe on port 5557. Until it is ready:

- The worker Job exists, but is suspended, so it has no pods.
- The test stays `Pending`. Its `Ready` and `WorkersConnected` conditions have the reason `WaitingForMaster`.
- Changes to the LocustTest have no effect, the same as while a test is running.

### If the master does not become ready in time

The timeout counts from the start of the master container, so scheduling and image pulls do not use it up. When it has passed, the operator starts the workers anyway. The test becomes `Running`, the `Ready` condition gets the reason `WorkerStartupTimeout`, and a warning event says the same.

There is one exception: while the Service of the master is missing and can't be recreated, the workers stay suspended, also after the timeout. They could not reach the master without it. The `Ready` condition says what is wrong with the Service.

If Kubernetes refuses to start the workers, the `Ready` condition says why, and the operator keeps trying. The reason is `ResourceForbidden`, for example if the operator may not `patch` Jobs, or `ResourceCreateFailed`.

If the master ends or its Job is deleted first, the test fails and the workers are never started. This includes a master that exits with code 0. The suspended worker Job stays until the LocustTest is deleted, even with a [TTL](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md>).

### Limits of the policy

- A ready master is up and listens on its port. This does not show that a worker can reach it over the network. A network policy, for example, can still block the connection.
- The master has to listen on port 5557. A test that sets another port with `--master-bind-port` or `LOCUST_MASTER_BIND_PORT` is refused with the reason `WorkerStartupInvalid`. The operator can't see a port that comes from a ConfigMap, a Secret or `locust.conf`. The master then never becomes ready, and the workers start after the timeout.
- [Kueue](<https://kueue.sigs.k8s.io/>) also uses the suspended state of Jobs. If it manages the worker Job, it can start the workers before the master is ready. This combination is not tested.
