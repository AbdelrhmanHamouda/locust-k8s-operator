# Status and conditions

The operator writes the state of a test into the `status` of the LocustTest: a phase, conditions with a reason and a message, and the results of a test with thresholds. This page explains each reason and what to do about it.

To see all conditions of a test:

```bash
kubectl get locusttest <test-name> -o jsonpath='{range .status.conditions[*]}{.type}={.status}{"\t"}{.reason}{"\t"}{.message}{"\n"}{end}'
```

If a test failed, `TestCompleted` says why. If it doesn't start, look at `Ready`.

## Phases

A test only moves forward: from `Pending` to `Running`, then to `Succeeded` or `Failed`. If it can't be started, it goes from `Pending` straight to `Failed`. `Succeeded` and `Failed` are final. The operator doesn't change a finished test and doesn't run it again.

| Phase | Meaning |
| --- | --- |
| `Pending` | The Service and the Jobs are being created, or the workers [wait for the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>). If the test stays here, `Ready` says why. |
| `Running` | Both Jobs exist and the workers don't wait for the master. The pods may still be starting. |
| `Succeeded` | Locust ended with exit code 0 on the master. The LocustTest can be deleted, or kept as a record. |
| `Failed` | A Job failed or was deleted, a pod couldn't start or crashed, a result was above its limit, or a resource couldn't be created. |

> [!WARNING]
>
> **`Failed` does not stop the load**
>
> The Jobs stay so that the logs can be read, and their pods may keep running or start later, so [delete the LocustTest to stop them](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#failed-does-not-stop-the-load>).

The operator waits up to 2 minutes after the creation of the pods before it reports that they fail, because scheduling, image pulls and volumes take time.

## Conditions

| Condition | What it says |
| --- | --- |
| `Ready` | Whether the Service and the Jobs were created. In a failed test, it has the reason of the failure. |
| `WorkersConnected` | Whether all worker pods became ready. |
| `PodsHealthy` | Whether pods crash, can't be scheduled or can't pull their image. |
| `TestCompleted` | Whether the test has ended, and how. It is `True` for a failed test too. |
| `JobsCreated` | Which Jobs the operator has created. It appears together with the master Job. |
| `SpecDrifted` | Only there if the spec was edited before the test finished. |

The reasons follow, grouped by the phase in which they appear.

## Reasons while the test is Pending

### `ResourcesCreating`

`Ready` is `False`. The operator is creating the Service and the Jobs. Nothing to do.

### `ResourceForbidden`

`Ready` is `False`. A quota on Jobs or Services, missing permissions or an admission policy refused a resource. The message has the answer of the API server.

Remove the cause. The operator keeps trying at growing intervals, at most about 17 minutes apart, so the test then starts by itself. To start it at once, delete it and create it again.

### `ResourceCreateFailed`

`Ready` is `False`. Creating a resource failed for another reason, for example because an admission webhook is unreachable. The message has the error.

Remove the cause. The operator keeps trying in the same way as for `ResourceForbidden`.

Both reasons can also appear when workers that waited for the master can't be started.

### `WaitingForDeletion`

`Ready` is `False`. A resource with the same name is still being deleted, usually that of an earlier LocustTest. The test starts when it is gone.

If it takes long, check whether the resource that the message names has a finalizer.

### `WaitingForMaster`

`Ready` and `WorkersConnected` are `False`. The test has the startup policy `MasterReady`, and the master doesn't accept connections yet.

The workers start when it does, or when the [timeout](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.worker.startup.timeout>) has passed. If it takes long, look at the master pod.

### `WaitingForWorkers`

`WorkersConnected` is `False`. The state at the start, before the worker Job exists. Nothing to do.

### `WorkerJobNotCreated`

`JobsCreated` is `False`. The master Job has been created, the worker Job hasn't. If it stays like this, `Ready` says why.

### `PodsStarting`

`PodsHealthy` is `True`. Not all pods are ready, and the 2 minutes for the start haven't passed. Failures are not reported yet. This also appears while the test is `Running`.

### `TestInProgress`

`TestCompleted` is `False`. The test hasn't finished. The message is one of these:

- `Test has not started`
- `Test is running`
- `You start the load in Locust's web UI`, for a test with [`autostart: false`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.autostart>)

## Reasons while the test is Running

### `ResourcesCreated`

`Ready` is `True`. The Service and both Jobs were created. This says nothing about the pods.

If the master Service is deleted while the test is running, the operator creates it again. If it can't, `Ready` becomes `False` with the reason, which doesn't fail the test, and `True` again when the Service is back.

### `JobsCreated`

`JobsCreated` is `True`. The master and the worker Job have been created. It stays `True` after they are deleted.

### `WorkerStartupTimeout`

`Ready` is `True`. The master wasn't ready in time, so the operator started the [waiting workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>) without it. Look at the master pod and its logs.

### `AllWorkersConnected`

`WorkersConnected` is `True`. All worker pods became ready. The operator can't see whether they have connected to the Locust master. The master logs show that.

### `WorkersMissing`

`WorkersConnected` is `False`. Some worker pods haven't become ready. The message has the numbers, for example `3/5 workers became ready`. See [Workers don't become ready](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#workers-show-0n-connected>).

### `PodsHealthy`

`PodsHealthy` is `True`. All pods are ready, or none has failed after the 2 minutes. A pod that was never created doesn't count, so see [The test is Running, but there are no pods](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#my-test-is-running-but-there-are-no-pods>).

In a failed test, the message `Locust ended with an error, see TestCompleted` means that the test failed on the master, for example because of an exceeded threshold.

### `SpecChangeIgnored`

`SpecDrifted` is `True`. The spec was edited after the test was created, and the operator ignores the change. Delete the LocustTest and create it again to apply it.

## Reasons when the test has Succeeded

### `TestSucceeded`

`TestCompleted` is `True`. Locust exited with code 0. The message is `Test completed successfully`, and text from the test script or the results follow after a colon.

## Reasons when the test has Failed

In a failed test, `Ready` is `False` and `TestCompleted` is `True`, both with the same message. Each entry names the condition that has the reason. If that is `PodsHealthy`, `Ready` has the reason `ResourcesFailed`. The reason of `TestCompleted` is `TestFailed`, unless the entry says otherwise.

To run a failed test again, delete the LocustTest and create it again.

### `TestFailed`

`TestCompleted` is `True`. The test failed for any reason without an own entry for `TestCompleted`. The message says why, as far as the operator knows:

- `Locust exited with code 1: p95 910 ms is above 800 ms`: Locust failed. The text after the code is what the test script wrote to `/dev/termination-log`. See [rules in the test script](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md#step-5-add-rules-of-your-own>).
- `Locust exited with code 1`: Locust failed and left no text. By default it exits with 1 if a single request failed, and [thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) change that. Errors such as a broken test script have the same code, so check the logs.
- `Locust exited with code 137 (OOMKilled, out of memory)`: the master ran out of memory. Raise its [memory limit](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.resources>).
- `Test failed: Job has reached the specified backoff limit`: the master Job failed and the operator couldn't find out more, usually because it wasn't running when the pod disappeared. The text after the colon is that of the Job.

If the worker Job has failed as well, `The worker Job also failed: ...` follows. Either failure can be the cause of the other, so read both.

If the test failed for another reason, such as a crashed worker or a deleted Job, the message describes that. Tests with thresholds have [messages of their own](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md#read-the-results>).

The operator shortens each text that comes from Kubernetes or a container to 1024 characters.

### `ResourcesFailed`

`Ready` is `False`. A Job or its pods failed. Read `TestCompleted` and `PodsHealthy` for the cause.

### `ThresholdsFailed`

`Ready` is `False` and `TestCompleted` is `True`. A result is above its [threshold](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>). The message says which one and by how much, and the figures are in [`status.results`](<#status.results>).

### `ThresholdsNotEvaluated`

`Ready` is `False` and `TestCompleted` is `True`. Nobody knows whether the thresholds were met, for example because the master pod was gone before its results could be read. The message says why, and the logs of the master pod say more.

### `ThresholdsInvalid`

`Ready` is `False` and `TestCompleted` is `True`. The operator can't check the thresholds of this test, for example because the master has no `-f` argument. The test has failed without running. The message says what to change.

### `WorkerStartupInvalid`

`Ready` is `False`. `worker.startup` isn't valid, or the master listens on another port than 5557. The test has failed without running. The message says what to change.

### `ResourceInvalid`

`Ready` is `False`, for one of these reasons. The message says what is wrong.

- The API server rejected a field of a resource as invalid. The message has its answer, which names the field.
- The operator can't read a value in the LocustTest, for example the CPU limit `1e1.5`.
- The spec is too large, for example because of more than about 400 environment variables. Put them into a ConfigMap and use [`configMapRefs`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.env.configMapRefs>).

### `NameConflict`

`Ready` is `False`. A Service or Job with a name that the test needs exists and belongs to something else. The message names it and its owner, and the operator doesn't touch it.

Create the test under another name, or remove the other object first. Dots become dashes, so the tests `a.b` and `a-b` use the same names.

### `SpecChanged`

`Ready` is `False`. The spec was edited after the master Job was created but before the worker Job, so the two wouldn't match.

### `JobDeleted`

`Ready` is `False`. Somebody or something deleted a Job before it finished. The operator doesn't start the load again, because a second run could surprise the target and mix its results with those of the first.

### `ResultUnknown`

`Ready` is `False`. A Job is gone and the operator doesn't know how it ended, for example because its TTL expired while the operator was down. The load isn't started again.

The metrics of the test may still show the result. A [TTL](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md>) that is longer than a restart of the operator avoids this.

### `MasterDisrupted`

`Ready` is `False` and `TestCompleted` is `True`. The master was stopped before Locust ended by itself, so its results cover only a part of the test. `PodsHealthy` has this reason too, already while the pod is being stopped. The test fails once the pod has ended.

The message has the reason of the pod, or of its `DisruptionTarget` condition:

- `Test failed. The pod failed with reason OutOfcpu: ...`: Kubernetes refused or ended the master pod, and there is no exit code.
- `Test failed, but Locust exited with code 0. The pod failed with reason EvictionByEvictionAPI: ...`: the master pod was evicted or preempted, or its node was drained, while Locust ran. If that was an autoscaler, [annotations](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md#autoscaler>) prevent it.
- `... The pod was deleted before Locust ended`: somebody deleted the master pod.

If a node is lost, the test fails 1 minute after the grace period of the pod. Kubernetes only deletes such a pod after 5 minutes by default.

### `ImagePullError`

`PodsHealthy` is `False`. A pod can't get its image. Check the name in [`spec.image`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.image>), and the [login for a private registry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md>).

With the [pull policy](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.imagePullPolicy>) `Never`, the image has to be on the node before the test is created.

Delete the failed test before you add the image or the login, or its pods still start and send load.

### `ConfigurationError`

`PodsHealthy` is `False`. A ConfigMap, a Secret or a key for an environment variable doesn't exist. The message names it. Delete the LocustTest, create what is missing, then create the LocustTest again. See [why in this order](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#configmap-not-found-error>).

### `SchedulingError`

`PodsHealthy` is `False`. No node can take a pod, because of its CPU or memory request, or because of the [rules for the nodes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md>). The message has the answer of the scheduler.

### `CrashLoopBackOff`

`PodsHealthy` is `False`. A container exited with an error or was killed, for example because it ran out of memory. The message has the exit code. Locust itself is never restarted.

### `InitializationError`

`PodsHealthy` is `False`. An init container failed. The operator adds none that can fail in this way, so look for one that something else in the cluster has added.

## Fields of the status

### `status.phase`

String. `Pending`, `Running`, `Succeeded` or `Failed`, see [Phases](<#phase-lifecycle>).

### `status.observedGeneration`

Integer. The generation of the LocustTest that the operator saw last.

### `status.expectedWorkers`

Integer. The number of workers from [`spec.worker.replicas`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.worker.replicas>).

### `status.connectedWorkers`

Integer. The number of worker pods that became ready. The operator can't see whether a worker has connected to the Locust master. The number doesn't go down when workers end, so a finished test still shows how many there were.

### `status.startTime`

Time. When the test became `Running`.

### `status.completionTime`

Time. When the test became `Succeeded` or `Failed`.

### `status.results`

Object. The figures of a finished test, over all of its requests. Only tests with [`thresholds`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.thresholds>) have them, and only if the operator could read them from the master pod.

### `status.results.requests`

Integer. The number of requests.

### `status.results.failures`

Integer. The number of requests that failed.

### `status.results.failureRatio`

String. The share of requests that failed, for example `0.12%`.

### `status.results.requestsPerSecond`

String. The average over the whole test, for example `160.7`.

### `status.results.p50Milliseconds`

Integer. The median response time, rounded to whole milliseconds. Like the other two percentiles, it is left out if no request had a response time.

### `status.results.p95Milliseconds`

Integer. The 95<sup>th</sup> percentile of the response time.

### `status.results.p99Milliseconds`

Integer. The 99<sup>th</sup> percentile of the response time.

### `status.conditions`

List of standard Kubernetes conditions, each with `type`, `status`, `reason`, `message`, `lastTransitionTime` and `observedGeneration`. See [Conditions](<#condition-types>).

To read single values:

```bash
# Phase, workers and age. Add -w to watch them, or -o wide for the results
kubectl get locusttest <test-name>

# The whole status
kubectl get locusttest <test-name> -o jsonpath='{.status}' | jq .

# One condition
kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}'

# How many worker pods became ready
kubectl get locusttest <test-name> -o jsonpath='{.status.connectedWorkers}/{.status.expectedWorkers}'
```

In a script, `kubectl wait` works with the conditions, see [Wait for the end](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md#cicd-integration>).

## Columns of kubectl get

`kubectl get locusttests`, or `kubectl get lotest`, prints these columns. The three with `-o wide` are hidden by default.

| Column | Meaning |
| --- | --- |
| `NAME` | Name of the test |
| `PHASE` | Phase of the test |
| `WORKERS` | Number of workers in the spec |
| `CONNECTED` | Number of worker pods that became ready |
| `P95(MS)` | With `-o wide`: 95<sup>th</sup> percentile of the response time, for tests with thresholds |
| `FAILURES` | With `-o wide`: share of failed requests, for tests with thresholds |
| `IMAGE` | With `-o wide`: container image |
| `AGE` | Time since the creation |

## Events

The operator writes these events on the LocustTest. `kubectl describe locusttest <test-name>` shows them.

| Reason | When |
| --- | --- |
| `Created` | A Service or Job was created. |
| `TestStarted` | The test became `Running`. |
| `TestCompleted` | The test became `Succeeded`. |
| `Deleted` | The master Job was deleted, because the worker Job can never be created. |
| `Deleting` | The LocustTest is being deleted. |
| `TestFailed` | Warning. The test became `Failed`. The message says why, as in the `TestCompleted` condition. |
| `PodFailure` | Warning. The operator found a problem with a pod. |
| `ResourceDeleted` | Warning. The master Service was deleted and has been created again. |

`Ready` also writes a warning when it gets one of these reasons: `JobDeleted`, `ResultUnknown`, `NameConflict`, `SpecChanged`, `ResourceInvalid`, `ResourceForbidden`, `ResourceCreateFailed`, `ThresholdsInvalid`, `WorkerStartupInvalid` and `WorkerStartupTimeout`.
