# How Does It Work

You describe a test as a `LocustTest` custom resource. The operator creates the master and worker pods, connects them, and reports how the test went.

## Demo

The demo creates a ConfigMap with the test and then the LocustTest. The operator creates the resources, and removes them again when the LocustTest is deleted.

## Architecture Overview

The operator is written in Go with [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime). When you create a LocustTest CR, the controller creates the resources that the test needs:

```
graph TB
    User[User creates LocustTest CR] -->|applies| CR[LocustTest Custom Resource]
    CR -->|watches| Controller[Operator Controller]
    Controller -->|creates & owns| Service[Master Service]
    Controller -->|creates & owns| MasterJob[Master Job]
    Controller -->|creates & owns| WorkerJob[Worker Job]
    MasterJob -->|creates| MasterPod[Master Pod]
    WorkerJob -->|creates| WorkerPods[Worker Pods 1..N]
    Controller -->|watches| Jobs[Job Status Changes]
    Controller -->|watches| Pods[Pod Events]
    Controller -->|updates| Status[Status Subresource]
    Status -->|reflects| Phase[Phase: Pending → Running → Succeeded/Failed]
    Status -->|tracks| Conditions[Conditions: Ready, PodsHealthy, etc.]
```

The Jobs and the Service have [owner references](https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/) to the LocustTest, so Kubernetes removes them when you delete it.

## Reconciliation Loop

These events trigger a reconciliation:

- **LocustTest CR events**: create, update, or delete operations
- **Owned Job status changes**: when the master or worker Job completes or fails
- **Pod state changes**: when a container exits, or a pod can't be scheduled or can't start

A test moves through these phases:

```
stateDiagram-v2
    [*] --> Pending: CR created
    Pending --> Running: Both Jobs created, workers started
    Running --> Succeeded: Master Job completes (exit 0)
    Running --> Failed: A Job fails or is deleted, or pods unhealthy
    Pending --> Failed: Resource invalid, name taken or spec changed
    Pending --> Failed: Master Job failed or deleted, or its pod unhealthy
    Succeeded --> [*]
    Failed --> [*]

    note right of Pending
        Creates master Service
        Creates master Job
        Creates worker Job
    end note

    note right of Running
        Monitors Job completion
        Tracks pod health
        Updates worker counts
    end note
```

### What Happens in Each Phase

**Pending**: The controller creates three core resources:

- A master Service (for worker-to-master communication)
- A master Job (single pod running Locust master)
- A worker Job (N pods running Locust workers)

Once both Jobs exist, the phase transitions to Running and never returns to Pending.

With the startup policy `MasterReady`, the worker Job is created suspended. The phase stays Pending until the master pod is ready or the timeout has passed. The operator then resumes the Job. See [Start workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).

If the API server refuses a resource, the `Ready` condition gives the reason. See [When a resource cannot be created](#when-a-resource-cannot-be-created).

**Running**: The controller monitors:

- Job completion status (success or failure)
- Pod health across all master and worker pods
- Number of worker pods that became ready

**Succeeded/Failed**: The phase never changes again. Resources remain until CR deletion, or until the [job TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md) expires.

### Failed Does Not Stop the Load

When a test becomes `Failed`, the operator leaves its existing Jobs alone, so you can still read the logs of their pods. Those pods may keep sending load to your target. They can even start doing so later, for example when somebody creates the Secret they were waiting for.

To stop the load, delete the LocustTest. Save the logs you need first, because the pods go with it.

There is one exception. If the worker Job can never be created (`NameConflict`, `ResourceInvalid` or `SpecChanged`), the operator deletes the master Job, which would only wait for workers that never come.

### Status Updates are Conflict-Safe

If two reconcile loops try to update status simultaneously (e.g., from a Job event and a Pod event), the controller reads the stored test again and derives the status from it. A finished test therefore stays finished.

### Deleted Jobs and Services

The operator starts the load of a test once. If a Job is deleted before it has finished, the operator does not create it again. The test becomes `Failed` with the reason `JobDeleted`, and a warning event names the Job. To run the test again, delete the LocustTest and create it again.

If the operator was not running when the Job was deleted, it cannot know how the Job ended. It then waits 10 seconds and fails the test with the reason `ResultUnknown`.

The `JobsCreated` condition records which Jobs the operator has created. This is how it tells a deleted Job from one that it still has to create, also after a restart.

If the master Service is deleted while the test is running, the operator creates it again, if possible with the same IP. With another IP, workers that lose their connection can't find the master any more. If the Service can't be created, the test does not fail. `Ready` is `False` with the reason until it can.

### When a Resource Cannot Be Created

| What happened                                                                                                                    | What the operator does                                                                                                                       |
| -------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| The API server rejects a field of a resource as invalid                                                                          | The test fails with the reason `ResourceInvalid` and the message of the API server.                                                          |
| A quota on Jobs or Services, an admission policy or missing permissions forbid a resource                                        | The test stays `Pending` with the reason `ResourceForbidden`. The operator tries again at growing intervals, at most about 17 minutes apart. |
| The request fails for any other reason, for example because an admission webhook is unreachable or refuses without an error code | The test stays `Pending` with the reason `ResourceCreateFailed`. The operator tries again in the same way.                                   |
| The name of a resource is taken by an earlier LocustTest with the same name, or by an object that is being deleted               | The test stays `Pending` with the reason `WaitingForDeletion` and starts when the name is free.                                              |
| The name of a resource is taken by anything else                                                                                 | The test fails with the reason `NameConflict`. The operator does not touch the other object.                                                 |
| The spec was edited after the master Job was created, but before the worker Job                                                  | The test fails with the reason `SpecChanged`, because the two Jobs would not match. Delete the LocustTest and create it again.               |

Dots in a test name become dashes in the names of its resources, so the tests `team.api` and `team-api` cannot exist in the same namespace at the same time. The second one fails with `NameConflict`.

### When the Pods Cannot Be Created

A quota on CPU, memory or the number of pods does not stop the Jobs. It stops their pods. The same goes for Pod Security admission and a `LimitRange`. The test is then `Running` with `PodsHealthy=True`, although some or all of its pods do not exist. Kubernetes keeps trying to create them. The events of the Jobs say why it fails:

```bash
kubectl describe job --show-events <test-name>-master <test-name>-worker
```

## Validation Webhooks

The operator has a **validating webhook** that checks create and update requests before a LocustTest CR reaches the controller. It is [off by default](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#webhook-configuration-optional). When it is on, it validates:

- **CR name length**: Ensures generated resource names (like `{name}-worker`) stay under the 63-character Kubernetes limit
- **Secret mount path conflicts**: Prevents users from mounting secrets into reserved paths like `/lotest/src` (where test files live)
- **Volume name conflicts**: Blocks use of reserved volume names like `secret-*` or `locust-lib`
- **OpenTelemetry configuration**: When OTel is enabled, the webhook enforces that `endpoint` is provided
- **Worker startup**: The policy has to be known. A timeout has to be above 0 and needs the policy `MasterReady`, which also needs the default master port
- **Thresholds**: The master needs a `-f` argument that the operator can extend, and must not use the [names that thresholds need](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/#good-to-know)

## Pod Health Monitoring

### How Pod Watching Works

The Jobs own the pods, not the LocustTest (`LocustTest → Job → Pod`). When a pod changes, the controller reconciles the test that the pod's label `performance-test-name` names.

Only pods that the Jobs of the test control count. Others are ignored, even if they have the label `performance-test-name` of the test.

### Grace Period for Startup

Pods take time to start (scheduling, image pulls, volume mounts), so the controller applies a **2-minute grace period** after the oldest pod is created. If the pods of the workers are created after that of the master, it counts from the oldest worker pod. During this window, pod failures are ignored to avoid false positives during normal startup. The window ends early when the test is over. If the worker Job fails, the test fails at once.

After the grace period expires, the controller analyzes these pods for:

- **CrashLoopBackOff**: A container exited with an error. Locust itself is never restarted. If Locust ends with an error on the master, that is the result of the test and not a pod failure
- **ImagePullBackOff**: Can't pull the specified image
- **CreateContainerConfigError**: Missing ConfigMap or Secret, or a missing key, that an environment variable refers to
- **Scheduling errors**: No nodes available, insufficient resources, etc.

When unhealthy pods are detected, the controller adds a condition to the LocustTest status with the failure reason and affected pod names. For a missing ConfigMap or Secret, the message names the object. The test has failed by then. Delete the LocustTest, create the object, then create the LocustTest again.

## Leader Election & High Availability

The Helm chart runs **2 replicas with leader election** by default. Only one of them reconciles at a time.

### How It Works

The replicas compete for a Kubernetes **Lease** when `--leader-elect` is set, which the chart does by default:

- The replica that holds the lease is the leader. The others wait
- If the leader pod crashes or is evicted, another replica takes over once the lease has expired, after about 15 seconds
- The new leader carries on from the status of the LocustTests

Without the chart, `--leader-elect` is off by default. Turn it on before you run more than one replica, or they work against each other.

## Key Design Decisions

### Immutable Tests

Tests are **immutable by design**. Once a LocustTest CR is created, updates to its `spec` are **ignored** by the operator. If the test is still running, the operator sets the `SpecDrifted` condition. A finished test doesn't show that its spec was edited. An edit between the creation of the two Jobs is the exception: it [fails the test](#when-a-resource-cannot-be-created) with the reason `SpecChanged`.

To change a test, delete the LocustTest and create it again with the new configuration. Each run therefore uses exactly the configuration it was created with.

### Status Tracking

A running test looks like this:

```yaml
status:
  phase: Running
  expectedWorkers: 5
  connectedWorkers: 5
  startTime: "2026-01-15T10:00:00Z"
  conditions:
    - type: Ready
      status: "True"
      lastTransitionTime: "2026-01-15T10:00:05Z"
      reason: ResourcesCreated
      message: "All resources created"
```

The [API reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields) explains all fields and conditions.
