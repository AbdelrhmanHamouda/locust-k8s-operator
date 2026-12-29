# Follow a running test

The operator reports the state of a test in the status of the LocustTest: a phase, conditions, the number of workers, start and completion time, and the results of tests with [thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>). `kubectl` is enough to read all of it.

## Watch the progress

```bash
kubectl get locusttest checkout -w
```

```text
NAME       PHASE      WORKERS   CONNECTED   AGE
checkout   Pending    5                     2s
checkout   Running    5                     5s
checkout   Running    5         3           12s
checkout   Running    5         5           18s
checkout   Succeeded  5         5           6m25s
```

A test goes from `Pending` to `Running`, and ends as `Succeeded` or `Failed`. [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>) says what each phase means.

`CONNECTED` counts the worker pods that became ready, and is empty while there are none. The operator cannot see whether a worker has connected to the Locust master. The master logs show that:

```bash
kubectl logs job/checkout-master
```

Locust logs `reported as ready` for each worker that has connected. If some never do, see [If some workers never join](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#if-some-workers-never-join>).

For live statistics, forward the port of the web UI and open [http://localhost:8089](<http://localhost:8089>). The web UI is only there while the master runs.

```bash
kubectl port-forward job/checkout-master 8089:8089
```

## Find out why a test failed

```bash
kubectl describe locusttest checkout
```

The conditions in the output say more than the phase:

| Condition | What it says |
| --- | --- |
| `Ready` | Whether the Service and the Jobs were created |
| `WorkersConnected` | How many worker pods became ready |
| `PodsHealthy` | Whether pods crash, can't be scheduled or can't pull their image |
| `TestCompleted` | Whether the test has ended, and why |
| `JobsCreated` | Which Jobs the operator has created |
| `SpecDrifted` | Only there if somebody edited the spec after creation. The operator ignores such changes |

Each condition has a reason, such as `JobDeleted` or `ImagePullError`. [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>) explains all of them, and [Troubleshooting](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md>) starts from what is visible, for example a test that stays `Pending`.

To read the conditions in a script:

```bash
# All conditions
kubectl get locusttest checkout -o jsonpath='{.status.conditions}' | jq .

# One condition
kubectl get locusttest checkout -o jsonpath='{.status.conditions[?(@.type=="PodsHealthy")]}'
```

> [!WARNING]
>
> **`Failed` does not stop the load**
>
> The Jobs of a failed test stay so that the logs of their pods can be read, and the pods may keep sending load or start later. [Delete the LocustTest to stop them](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#failed-does-not-stop-the-load>).

## Find the pods that fail

`PodsHealthy` is `False` if there is a problem with the pods of the test. Its message has the form `{FailureType}: {N} pod(s) affected [{pod-names}]: {error-detail}`:

```text
ImagePullError: 1 pod(s) affected [checkout-master-abc12]: Back-off pulling image "example/locust:typo": ErrImagePull: ...
ConfigurationError: 3 pod(s) affected [checkout-worker-def34, checkout-worker-ghi56, checkout-worker-jkl78]: secret "api-creds" not found. Delete the LocustTest, create or correct the Secret, then create the LocustTest again.
SchedulingError: 2 pod(s) affected [checkout-worker-mno90, checkout-worker-pqr12]: 0/3 nodes available: insufficient cpu
CrashLoopBackOff: 1 pod(s) affected [checkout-worker-stu34]: Container checkout-worker exited with code 137 (OOMKilled, out of memory)
```

The message names at most 5 pods, for example `[checkout-worker-abc12, ..., checkout-worker-xyz89 and 45 more]`, and the error is that of the first one. If a container left a termination message, it follows after the exit code. The operator leaves it out if the container has `terminationMessagePolicy: FallbackToLogsOnError`, because the message could then be part of the logs.

The operator waits up to 2 minutes after the creation of the pods before it reports failures, so that image pulls and a slow start cause no false alarms. It reports them earlier if the test ends or a worker fails.

Two labels select the pods of a test:

```bash
# Master and workers
kubectl get pods -l performance-test-name=checkout

# Only the workers, or with checkout-master only the master
kubectl get pods -l performance-test-pod-name=checkout-worker

# Logs of one worker pod
kubectl logs job/checkout-worker --max-log-requests=1
```

If a test is `Running` but has no pods, the reason is in the [events of its Jobs](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#my-test-is-running-but-there-are-no-pods>).

## Wait for the end in a script

```bash
# Until the test has ended, passed or failed
kubectl wait locusttest/checkout --for=condition=TestCompleted --timeout=30m

# Until the test has passed. If it fails, this waits until the timeout
kubectl wait locusttest/checkout --for=jsonpath='{.status.phase}'=Succeeded --timeout=30m

# Until all resources are created. If the workers wait for the master, this
# includes that wait, so use more than their startup timeout (default: 5m)
kubectl wait locusttest/checkout --for=condition=Ready --timeout=10m
```

`TestCompleted` also becomes true for a failed test, so check the phase afterwards:

```bash
kubectl get locusttest checkout -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
test "$(kubectl get locusttest checkout -o jsonpath='{.status.phase}')" = Succeeded
```

The first command prints the reason, and the second one exits with 1 if the test did not pass. [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>) has the complete script and a GitHub Actions workflow.
