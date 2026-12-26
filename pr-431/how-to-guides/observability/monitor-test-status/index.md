# Monitor test status and health

The operator reports test status through standard Kubernetes status fields and conditions. This guide shows you how to monitor test execution, detect failures, and integrate with CI/CD pipelines.

## How the operator reports test status

The operator updates `.status` on your LocustTest CR throughout its lifecycle:

- **Phase:** Current state (Pending → Running → Succeeded/Failed)
- **Conditions:** Detailed health indicators (Ready, WorkersConnected, PodsHealthy, etc.)
- **Worker counts:** Expected workers, and worker pods that became ready
- **Timestamps:** Start time and completion time
- **Results:** Number of requests, failure ratio and response times, for tests with [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md)

## Watch test progress

**Monitor phase changes in real-time:**

```bash
kubectl get locusttest my-test -w
```

**Expected output:**

```text
NAME      PHASE      WORKERS   CONNECTED   AGE
my-test   Pending    5                     2s
my-test   Running    5                     5s
my-test   Running    5         3           12s
my-test   Running    5         5           18s
my-test   Succeeded  5         5           5m32s
```

**Output columns explained:**

| Column    | Description                                               |
| --------- | --------------------------------------------------------- |
| NAME      | LocustTest resource name                                  |
| PHASE     | Current lifecycle phase                                   |
| WORKERS   | Requested worker count (from spec)                        |
| CONNECTED | Worker pods that became ready. Empty while there are none |
| AGE       | Time since CR creation                                    |

### Phase progression

Tests move through these phases:

```
stateDiagram-v2
    [*] --> Pending: CR created
    Pending --> Running: Both Jobs created, workers started
    Running --> Succeeded: Test completed (exit 0)
    Running --> Failed: Master or worker Job failed
    Running --> Failed: Pod health check failed (after grace period)
    Running --> Failed: Job deleted
    Pending --> Failed: Resource invalid, name taken or spec changed
    Pending --> Failed: Master Job failed or deleted, or its pod unhealthy
```

| Phase         | Meaning                                                                                                                                                                                              | What to do                                                                                                                             |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| **Pending**   | Resources creating (Service, Jobs), or workers [waiting for the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master) | If the test stays here, check the `Ready` condition.                                                                                   |
| **Running**   | Both Jobs exist and the workers do not wait for the master. Pods may still be starting                                                                                                               | Monitor worker connections and test progress.                                                                                          |
| **Succeeded** | Master job completed successfully (exit code 0)                                                                                                                                                      | Collect results. CR can be deleted or kept for records.                                                                                |
| **Failed**    | A Job failed, pods unhealthy (after 2-minute grace period), a Job was deleted, or a resource could not be created                                                                                    | Check the conditions, pod logs and events. The pods may still be sending load. Delete the test to stop them, and recreate it to retry. |

The phase only moves forward. `Succeeded` and `Failed` are final, and the operator does not run a finished test again.

`Failed` does not stop the load

Jobs that already exist stay, so that you can read the logs of their pods. The pods may keep running, and could even start their load later. Delete the LocustTest to stop them. See [Failed does not stop the load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#failed-does-not-stop-the-load).

Grace period

The operator waits 2 minutes after pod creation before reporting pod health failures. This prevents false alarms during image pulls and startup.

## Check status conditions

Conditions provide detailed health information beyond the phase.

**View all conditions:**

```bash
kubectl get locusttest my-test -o jsonpath='{.status.conditions}' | jq .
```

**Example output:**

```json
[
  {
    "type": "Ready",
    "status": "True",
    "reason": "ResourcesCreated",
    "message": "All resources created"
  },
  {
    "type": "WorkersConnected",
    "status": "True",
    "reason": "AllWorkersConnected",
    "message": "5/5 workers became ready"
  },
  {
    "type": "PodsHealthy",
    "status": "True",
    "reason": "PodsHealthy",
    "message": "All pods running normally"
  }
]
```

### Key condition types

#### Ready

Indicates whether test resources were created successfully.

| Status  | Reason                   | Meaning                                                                                                                                                                                                                                        |
| ------- | ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `True`  | `ResourcesCreated`       | All resources (Service, Jobs) created successfully                                                                                                                                                                                             |
| `False` | `ResourcesCreating`      | Resources are being created                                                                                                                                                                                                                    |
| `False` | `ResourcesFailed`        | Test failed, resources in error state                                                                                                                                                                                                          |
| `False` | `ResourceForbidden`      | A quota on Jobs or Services, missing permissions or an admission policy refused a resource. The operator keeps trying                                                                                                                          |
| `False` | `ResourceCreateFailed`   | A resource could not be created for another reason, for example because an admission webhook is unreachable. The operator keeps trying                                                                                                         |
| `False` | `WaitingForDeletion`     | A resource with the same name is still being deleted, usually that of an earlier LocustTest. The test starts when it is gone                                                                                                                   |
| `False` | `ResourceInvalid`        | The API server rejected a field of a resource as invalid. The test has failed. The message contains the answer of the API server                                                                                                               |
| `False` | `NameConflict`           | A resource with the same name exists and belongs to something else. The test has failed. The message names the resource and its owner                                                                                                          |
| `False` | `SpecChanged`            | The spec was edited after the master Job was created but before the worker Job. The test has failed. Delete and recreate it                                                                                                                    |
| `False` | `JobDeleted`             | A Job was deleted before it finished. The test has failed and the load is not started again                                                                                                                                                    |
| `False` | `ResultUnknown`          | A Job is gone and the operator does not know how it ended, for example because its TTL expired while the operator was down. The test has failed and the load is not started again                                                              |
| `True`  | `WorkerStartupTimeout`   | All resources created. The master was not ready in time, so the operator started the [waiting workers](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master) without it |
| `False` | `WaitingForMaster`       | The [workers start](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master) when the master accepts connections. The test stays `Pending` until then                      |
| `False` | `WorkerStartupInvalid`   | `worker.startup` is not valid. The test has failed without running. The message says what to change                                                                                                                                            |
| `False` | `MasterDisrupted`        | The master was stopped before Locust ended by itself, for example because its pod was evicted. The test has failed                                                                                                                             |
| `False` | `ThresholdsInvalid`      | The operator cannot check the thresholds of this test. It has failed without running. The message says what to change                                                                                                                          |
| `False` | `ThresholdsFailed`       | A result is above its [threshold](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md). The test has failed                                                                            |
| `False` | `ThresholdsNotEvaluated` | Nobody knows whether the thresholds were met, for example because the master pod was gone before its results could be read. The test has failed. The message says why                                                                          |

With `ResourceForbidden`, `ResourceCreateFailed` and `WaitingForDeletion` the test stays `Pending`. The first two also appear if workers that waited for the master can't be started. The exception is a master Service that was deleted while the test is `Running` and can't be recreated. Whatever the reason, that doesn't fail the test. `Ready` becomes `True` again when the Service is back.

#### WorkersConnected

Tracks how many worker pods became ready.

| Status  | Reason                | Meaning                                                             |
| ------- | --------------------- | ------------------------------------------------------------------- |
| `True`  | `AllWorkersConnected` | All expected worker pods became ready                               |
| `False` | `WaitingForWorkers`   | Initial state, waiting for worker pods                              |
| `False` | `WaitingForMaster`    | The workers have not been started, because they wait for the master |
| `False` | `WorkersMissing`      | Some worker pods have not become ready (message shows N/M count)    |

Note

The operator cannot see whether a worker has connected to the Locust master. A ready pod is the closest it can get. The number does not go down when workers end, so a finished test still shows how many there were.

#### PodsHealthy

Detects pod-level failures (crashes, scheduling issues, image pull errors).

| Status  | Reason                | Meaning                                                         |
| ------- | --------------------- | --------------------------------------------------------------- |
| `True`  | `PodsHealthy`         | All pods running normally                                       |
| `True`  | `PodsStarting`        | Within 2-minute grace period (not yet checking health)          |
| `False` | `ImagePullError`      | One or more pods cannot pull container image                    |
| `False` | `ConfigurationError`  | ConfigMap or Secret for an environment variable not found       |
| `False` | `SchedulingError`     | Pod cannot be scheduled (node affinity, insufficient resources) |
| `False` | `CrashLoopBackOff`    | Container repeatedly crashing                                   |
| `False` | `InitializationError` | Init container failed                                           |

**Check a specific condition:**

```bash
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="PodsHealthy")]}'
```

#### TestCompleted

Indicates whether the test has finished and the outcome.

| Status  | Reason                   | Meaning                                                                                                                                        |
| ------- | ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `True`  | `TestSucceeded`          | Test completed successfully (master exited with code 0)                                                                                        |
| `True`  | `TestFailed`             | Test completed with failure                                                                                                                    |
| `True`  | `MasterDisrupted`        | The master was stopped before Locust ended by itself. The test counts as failed                                                                |
| `True`  | `ThresholdsInvalid`      | The operator cannot check the thresholds. The test has failed without running                                                                  |
| `True`  | `ThresholdsFailed`       | A result is above its [threshold](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) |
| `True`  | `ThresholdsNotEvaluated` | Nobody knows whether the thresholds were met. The test counts as failed                                                                        |
| `False` | `TestInProgress`         | Test is still running                                                                                                                          |

When the test has ended, the message says why, as far as the operator knows:

| Message                                                                                             | Meaning                                                                                                                                                                                                                                     |
| --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Locust exited with code 1: p95 910 ms is above 800 ms`                                             | Locust failed. The text after the code is what your test script wrote to `/dev/termination-log`. See [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/#step-5-add-rules-of-your-own) |
| `Locust exited with code 1`                                                                         | Locust failed and left no text. By default it exits with 1 if a single request failed. Errors such as a broken test script have the same code, so check the logs                                                                            |
| `Locust exited with code 137 (OOMKilled, out of memory)`                                            | The master container ran out of memory                                                                                                                                                                                                      |
| `Test completed successfully`                                                                       | Locust exited with code 0. Text from the test script follows after a colon                                                                                                                                                                  |
| `Test failed. The pod failed with reason OutOfcpu: ...`                                             | Kubernetes refused or ended the master pod, and there is no exit code. The reason is that of the pod, or of its `DisruptionTarget` condition, for example if a node was lost                                                                |
| `Test failed, but Locust exited with code 0. The pod failed with reason EvictionByEvictionAPI: ...` | The master pod was evicted or preempted, or its node was drained, while Locust ran. Locust stopped early, so the test does not count as passed                                                                                              |
| `Test failed: Job has reached the specified backoff limit`                                          | The master Job failed and the operator could not find out more, usually because the pod was already gone. The text after the colon is that of the Job                                                                                       |

Tests with thresholds have [messages of their own](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/#read-the-results).

If a test fails for another reason, such as a crashed worker or a deleted Job, the message describes that.

If the worker Job has failed as well, `The worker Job also failed: ...` follows. Either failure can be the cause of the other, so read both.

The operator shortens each text that comes from Kubernetes or a container to 1024 characters.

#### JobsCreated

Appears once the master Job has been created. It records which Jobs the operator created and stays `True` after they are deleted.

| Status  | Reason                | Meaning                                                 |
| ------- | --------------------- | ------------------------------------------------------- |
| `True`  | `JobsCreated`         | The master and worker Jobs have been created            |
| `False` | `WorkerJobNotCreated` | The master Job has been created, the worker Job has not |

#### SpecDrifted

Appears when the CR spec is edited after creation, once both Jobs exist.

| Status | Reason              | Meaning                                                                          |
| ------ | ------------------- | -------------------------------------------------------------------------------- |
| `True` | `SpecChangeIgnored` | Spec was modified after creation. Changes ignored. Delete and recreate to apply. |

## Detect pod failures

When `PodsHealthy=False`, the operator detected a problem with test pods.

**Get condition details:**

```bash
kubectl describe locusttest my-test
```

Look for the `PodsHealthy` condition in the Status section. The message field explains what failed.

**Failure message format:**

Messages follow the pattern: `{FailureType}: {N} pod(s) affected [{pod-names}]: {error-detail}`

The message names at most 5 pods, for example `[my-test-worker-abc12, ... and 45 more]`. The error is that of the first one.

**Example failure messages:**

- `ImagePullError: 1 pod(s) affected [my-test-master-abc12]: ErrImagePull`
- `ConfigurationError: 3 pod(s) affected [my-test-worker-def34, my-test-worker-ghi56, my-test-worker-jkl78]: secret "api-creds" not found. Delete the LocustTest, create or correct the Secret, then create the LocustTest again.`
- `SchedulingError: 2 pod(s) affected [my-test-worker-mno90, my-test-worker-pqr12]: 0/3 nodes available: insufficient cpu`
- `CrashLoopBackOff: 1 pod(s) affected [my-test-worker-stu34]: Container my-test-worker exited with code 137 (OOMKilled, out of memory)`

If a container left a termination message, it follows after the exit code. The operator leaves it out if the container has `terminationMessagePolicy: FallbackToLogsOnError`, because the message could then be part of the logs.

**View pod states directly:**

The operator applies two label selectors to test pods:

| Label                                        | Selects                          | Example                                                        |
| -------------------------------------------- | -------------------------------- | -------------------------------------------------------------- |
| `performance-test-name=<cr-name>`            | All pods (master + workers)      | `kubectl get pods -l performance-test-name=my-test`            |
| `performance-test-pod-name=<cr-name>-<role>` | Specific role (master or worker) | `kubectl get pods -l performance-test-pod-name=my-test-worker` |

```bash
kubectl get pods -l performance-test-name=my-test
```

**Check pod logs for errors:**

```bash
# Master logs
kubectl logs job/my-test-master

# Worker logs (first worker pod)
kubectl logs job/my-test-worker --max-log-requests=1
```

### Common failure scenarios

| Symptom                                                       | Likely cause                                                                                            | How to investigate                                                                                                                                 |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| Phase stuck in `Pending`                                      | Quota on Jobs or Services, permissions, an admission policy or webhook, or resources of an earlier test | Read the message of the `Ready` condition: `kubectl describe locusttest`                                                                           |
| `Ready=False` with `JobDeleted`                               | Somebody or something deleted a Job of the test                                                         | Delete the LocustTest and create it again                                                                                                          |
| `Ready=False` with `ResultUnknown`                            | A Job was deleted while the operator was down, often by a short TTL                                     | Look for the result in your metrics. To run the test again, delete the LocustTest and create it again                                              |
| `Ready=False` with `SpecChanged`                              | The spec was edited while the operator was creating the Jobs                                            | Delete the LocustTest and create it again                                                                                                          |
| Phase `Failed`, but the target still gets load                | `Failed` does not stop the pods                                                                         | Delete the LocustTest                                                                                                                              |
| `Ready=False` with `NameConflict`                             | Another test maps to the same resource names, for example `a.b` and `a-b`                               | Create the test under another name                                                                                                                 |
| Phase `Running`, pods stay in `ContainerCreating`             | A mounted ConfigMap or Secret is missing                                                                | `kubectl describe pod`                                                                                                                             |
| Phase `Running` and `PodsHealthy=True`, but there are no pods | A quota on CPU, memory or pods, Pod Security or a `LimitRange` refuses the pods                         | Read the events of the Jobs: `kubectl describe job my-test-master my-test-worker`                                                                  |
| `PodsHealthy=False` with `ImagePullError`                     | Wrong image name or missing imagePullSecret                                                             | Check image name in spec, verify secret exists                                                                                                     |
| `PodsHealthy=False` with `ConfigurationError`                 | Missing ConfigMap or Secret                                                                             | Verify referenced resources exist: `kubectl get configmap,secret`. Delete the LocustTest, create what is missing, then create the LocustTest again |
| `Ready=False` with `ThresholdsInvalid`                        | The test has `thresholds`, but the master has no `-f` argument                                          | Add `-f` to `master.command`, then delete the LocustTest and create it again                                                                       |
| Phase transitions to `Failed` immediately                     | Master pod crashed on startup                                                                           | Check master logs for Python errors in locustfile                                                                                                  |
| All worker pods are ready, but the load does not start        | Network policy or firewall between workers and master                                                   | Check the master logs, and that workers can reach the master service on port 5557                                                                  |

## CI/CD integration

Use `kubectl wait` to block until test completion. The operator follows Kubernetes condition conventions, making it compatible with standard CI/CD tools.

### GitHub Actions example

```yaml
name: Load Test
on:
  workflow_dispatch:

jobs:
  load-test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Apply test
        run: kubectl apply -f locusttest.yaml

      - name: Wait for test completion
        run: |
          # True whether the test passed or failed
          kubectl wait locusttest/my-test \
            --for=condition=TestCompleted \
            --timeout=30m
          kubectl get locusttest my-test \
            -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
          test "$(kubectl get locusttest my-test -o jsonpath='{.status.phase}')" = "Succeeded"

      - name: Check result
        if: failure()
        run: |
          echo "Test failed or timed out"
          kubectl describe locusttest my-test
          kubectl logs -l performance-test-name=my-test --tail=50

      - name: Cleanup
        if: always()
        run: kubectl delete locusttest my-test --ignore-not-found
```

### Generic shell script

```bash
#!/bin/bash
set -e

# Apply test
kubectl apply -f locusttest.yaml

# Wait for completion (Succeeded or Failed)
echo "Waiting for test to complete..."
while true; do
  PHASE=$(kubectl get locusttest my-test -o jsonpath='{.status.phase}' 2>/dev/null)
  case "$PHASE" in
    Succeeded)
      echo "Test passed!"
      exit 0
      ;;
    Failed)
      echo "Test failed!"
      kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
      kubectl describe locusttest my-test
      kubectl logs job/my-test-master --tail=50
      exit 1
      ;;
    Pending|Running)
      echo "Phase: $PHASE - waiting..."
      sleep 10
      ;;
    *)
      echo "Unknown phase: $PHASE"
      sleep 10
      ;;
  esac
done
```

**Wait patterns:**

```bash
# Wait until the test has ended, passed or failed
kubectl wait locusttest/my-test --for=condition=TestCompleted --timeout=30m

# Wait until the test has passed. If it fails, this waits until the timeout
kubectl wait locusttest/my-test --for=jsonpath='{.status.phase}'=Succeeded --timeout=30m

# Wait until all resources are created. If the workers wait for the master, this
# includes that wait, so use more than their startup timeout (default: 5m)
kubectl wait locusttest/my-test --for=condition=Ready --timeout=10m

# Print the reason, then check whether the test passed
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
PHASE=$(kubectl get locusttest my-test -o jsonpath='{.status.phase}')
if [ "$PHASE" = "Succeeded" ]; then
  echo "Test passed"
elif [ "$PHASE" = "Failed" ]; then
  echo "Test failed"
  exit 1
fi
```

## Check worker progress

Monitor how many worker pods became ready:

```bash
kubectl get locusttest my-test -o jsonpath='{.status.connectedWorkers}/{.status.expectedWorkers}'
```

**Example output:** `5/5` (all worker pods became ready)

**View WorkersConnected condition:**

```bash
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="WorkersConnected")]}'
```

If the number stays low, or Locust keeps waiting for workers although all pods are ready:

1. **Check worker pod status:**

   ```bash
   kubectl get pods -l performance-test-pod-name=my-test-worker
   ```

1. **Verify master service exists:**

   ```bash
   kubectl get service my-test-master
   ```

1. **Check worker logs for connection errors:**

   ```bash
   kubectl logs job/my-test-worker --max-log-requests=1 | grep -i connect
   ```

## Related guides

- [Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) — Export metrics and traces from tests
- [API Reference - Status Fields](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields) — Complete status field documentation
- [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md) — Monitor test metrics with Prometheus
