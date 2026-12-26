# Scale worker replicas for high load

Calculate and configure worker replicas to handle your target user count and request throughput.

## Prerequisites

- Locust Kubernetes Operator installed
- Basic understanding of distributed load testing

## How worker replicas affect throughput

Each worker pod generates load independently. More workers = more throughput capacity.

**Key factors:**

- **Request rate:** This is the usual limit, not the user count. A Locust process uses one CPU core. A simple test can make more than a thousand requests per second on it, and thousands of users are fine if they send few requests
- **Test complexity:** CPU-intensive tests (complex parsing, encryption) need more workers
- **Memory usage:** Tests with large payloads or state need more memory per worker

## Calculate worker count

**Formula:**

```text
workers = ceil(target_rps / rps_per_worker)
```

**Measure `rps_per_worker` with your own test:**

1. Start with one worker and add users until its CPU gets close to 100%. Locust logs a warning above 90%.
1. Note the requests per second at that point. That's what one worker can do with this test.
1. Add workers for the rate you need, with some room to spare.

**Examples:**

| Target RPS | Measured RPS/Worker | Workers Needed |
| ---------- | ------------------- | -------------- |
| 400        | 500                 | 1              |
| 2000       | 500                 | 4              |
| 10000      | 500                 | 20             |
| 10000      | 1000                | 10             |

Simple requests give a higher rate per worker. Heavy parsing, encryption and large payloads give a lower one.

## Configure worker replicas

Set worker count in your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: scaled-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-test
  master:
    command: |
      --locustfile /lotest/src/test.py
      --host https://api.example.com
      --users 1000
      --spawn-rate 50
      --run-time 10m
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 20          # 10000 RPS / 500 RPS per worker = 20 workers
```

Replica validation range

The operator accepts 1 to 500 worker replicas.

Apply the configuration:

```bash
kubectl apply -f locusttest-scaled.yaml
```

## Example: 1000 users test

Complete configuration for 1000 concurrent users that send about 10 requests per second each, with 500 RPS measured per worker:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: high-load-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: high-load-test-script
  master:
    command: |
      --locustfile /lotest/src/test.py
      --host https://api.example.com
      --users 1000
      --spawn-rate 50
      --run-time 15m
    resources:
      requests:
        memory: "256Mi"
        cpu: "200m"
      limits:
        memory: "512Mi"
        cpu: "500m"
  worker:
    replicas: 20  # 10000 RPS at 500 RPS per worker
    command: "--locustfile /lotest/src/test.py"
    resources:
      requests:
        memory: "512Mi"   # More memory for load generation
        cpu: "500m"
      limits:
        memory: "1Gi"
        # CPU limit omitted for maximum performance
```

## Resource implications

See [Resource sizing guidelines](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/#resource-sizing-guidelines) for what one worker needs.

**Total for the 20 workers above:**

- CPU: 10 cores requested (20 workers × 500m)
- Memory: 10Gi requested (20 workers × 512Mi), up to 20Gi used (20 workers × 1Gi)

**Planning checklist:**

- Cluster has enough capacity for all workers
- Consider using [node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) to target specific node pools
- Configure [resource limits](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) appropriately
- Use [tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md) if running on dedicated nodes

## Monitor workers

Verify that all worker pods become ready:

```bash
# Watch test status
kubectl get locusttest high-load-test -w

# Check status field
kubectl get locusttest high-load-test -o jsonpath='{.status}'
```

Look for:

```json
{
  "phase": "Running",
  "expectedWorkers": 20,
  "connectedWorkers": 20,
  "conditions": [ ... ]
}
```

**If `connectedWorkers` < `expectedWorkers`:**

```bash
# List worker pods
kubectl get pods -l performance-test-pod-name=high-load-test-worker

# Check for pending or failed pods
kubectl get pods -l performance-test-pod-name=high-load-test-worker | grep -v Running

# Describe problematic pods
kubectl describe pod <worker-pod-name>
```

Common issues:

- Insufficient cluster capacity (pending pods)
- Image pull failures
- Resource quota exceeded. The pods are missing then, and `kubectl describe job high-load-test-worker` shows why
- Node selector or affinity constraints not satisfied

`connectedWorkers` counts pods that became ready. Whether they have connected to the Locust master is only visible in the master logs.

## If some workers never join

The operator starts the master with `--expect-workers` set to `worker.replicas`. Locust starts the load when that many workers have connected, never with fewer. Until then it waits without a limit.

The operator fails the test when it sees that a worker cannot start: the pod is unschedulable, its image cannot be pulled, a ConfigMap or Secret for an environment variable is missing, or the worker crashes. It waits 2 minutes from the creation of the first pod before it does so. If the [workers wait for the master](#start-workers-after-the-master), the 2 minutes count from the creation of the first worker pod. A failed worker Job, for instance after a crash, ends this wait at once.

The operator does not see these problems, and the test stays `Running`:

- The pods are never created, for instance because of a quota on CPU, memory or pods.
- The pods wait in `ContainerCreating`, for instance because a mounted ConfigMap or Secret is missing.
- The image name is malformed (`InvalidImageName`).
- The workers run but cannot reach the master. Each worker gives up after about 5 minutes, and only then does the test fail.

To make the test fail in these cases too, or sooner, set a limit in seconds with `--expect-workers-max-wait`. The operator does not set this flag, and passes it on as it is:

```yaml
spec:
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
    extraArgs:
      - "--expect-workers-max-wait=300"  # 5 minutes
```

The time starts when Locust has loaded the test file and run its `init` listeners. Allow for scheduling, new nodes and image pulls of the workers. If the [workers wait for the master](#start-workers-after-the-master), their pods are only created around that time, so allow for all of it.

When the limit is reached:

- The master logs `Gave up waiting for workers to connect` and exits with code 1. No load is sent.
- The test becomes `Failed` with the message `Locust exited with code 1`. Locust does not run `quitting` listeners in this case, so your test script cannot add a reason. `connectedWorkers` shows how many worker pods became ready.
- Worker pods that are still pending stay until you delete the LocustTest.

The limit has no effect with `autostart: false`, because you start the load yourself.

## Start workers after the master

By default, the pods of the master and the workers are created at the same time. A worker that starts first has to wait until the master is up. To create the worker pods only when the master accepts connections, set the policy `MasterReady`:

```yaml
spec:
  worker:
    replicas: 20
    command: "--locustfile /lotest/src/test.py"
    startup:
      policy: MasterReady  # Default: Parallel
      timeout: 5m          # How long to wait. Default: 5m. Only valid with MasterReady
```

The master pod then gets a readiness probe on port 5557. Until it is ready:

- The worker Job exists, but is suspended, so it has no pods.
- The test stays `Pending`. Its `Ready` and `WorkersConnected` conditions have the reason `WaitingForMaster`.
- Changes to the LocustTest have no effect, the same as while a test is running.

The timeout counts from the start of the master container, so scheduling and image pulls do not use it up. When it has passed, the operator starts the workers anyway. The test becomes `Running`, the `Ready` condition gets the reason `WorkerStartupTimeout`, and a warning event says the same.

There is one exception: while the Service of the master is missing and can't be recreated, the workers stay suspended, also after the timeout. They could not reach the master without it. The `Ready` condition says what is wrong with the Service.

If Kubernetes refuses to start the workers, the `Ready` condition says why, and the operator keeps trying. The reason is `ResourceForbidden`, for example if the operator may not `patch` Jobs, or `ResourceCreateFailed`.

If the master ends or its Job is deleted first, the test fails and the workers are never started. This includes a master that exits with code 0. The suspended worker Job stays until you delete the LocustTest, also if you have set a [TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md).

What to expect:

- A ready master is up and listens on its port. This does not show that a worker can reach it over the network. A network policy, for example, can still block the connection.
- The load starts later. The worker pods are only scheduled, and their images only pulled, after the master is up.
- The master has to listen on port 5557. A test that sets another port with `--master-bind-port` or `LOCUST_MASTER_BIND_PORT` is refused with the reason `WorkerStartupInvalid`. The operator can't see a port that comes from a ConfigMap, a Secret or `locust.conf`. The master then never becomes ready, and the workers start after the timeout.
- [Kueue](https://kueue.sigs.k8s.io/) also uses the suspended state of Jobs. If it manages the worker Job, it can start the workers before the master is ready. This combination is not tested.

## View worker pod distribution

Check which nodes are running workers:

```bash
kubectl get pods -l performance-test-pod-name=high-load-test-worker -o wide
```

Output shows pod-to-node distribution:

```text
NAME                            NODE            STATUS
high-load-test-worker-xxxxx     node-pool-1-a   Running
high-load-test-worker-yyyyy     node-pool-1-b   Running
high-load-test-worker-zzzzz     node-pool-1-c   Running
...
```

**Best practice:** Distribute workers across multiple nodes for resilience and better resource utilization.

## Scaling considerations

**Spawn rate:**

Match spawn rate to worker count and network capacity:

```text
recommended_spawn_rate = workers × 5-10 users/second
```

For 20 workers: 100-200 users/second spawn rate is reasonable.

**Example:**

```yaml
master:
  # Spawn rate: 20 workers × 5 users/sec/worker
  command: |
    --users 1000
    --spawn-rate 100
```

Too high spawn rate overwhelms workers during ramp-up. Too low takes too long to reach target.

**Network bandwidth:**

High worker counts can saturate network:

- 20 workers × 500 RPS = 10000 total RPS
- At 10KB per request = 100MB/s bandwidth

Ensure cluster networking can handle aggregate throughput.

**Master capacity:**

Master coordinates all workers. Very high worker counts (>50) may require increased master resources:

```yaml
master:
  resources:
    requests:
      memory: "512Mi"  # Increased from 256Mi
      cpu: "500m"      # Increased from 200m
    limits:
      memory: "1Gi"
      cpu: "1000m"
```

## Adjusting worker count

Editing the CR spec of a running test does **not** live-update it. To change the worker count, delete the existing test and re-apply the updated manifest:

```bash
# Delete the running test
kubectl delete locusttest my-locust-test

# Edit spec.worker.replicas in your manifest, then apply:
kubectl apply -f my-locust-test.yaml
```

No live scaling

The operator does not support in-place updates. You must `kubectl delete` the running LocustTest and then `kubectl apply` the updated manifest to change worker replicas or any other spec field.

## What's next

- **[Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)** — Set appropriate CPU and memory for workers
- **[Use node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md)** — Target high-performance nodes for workers
- **[Configure tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md)** — Run workers on dedicated node pools
