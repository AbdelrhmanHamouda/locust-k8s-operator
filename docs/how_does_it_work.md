---
title: How it works
description: What the Locust Kubernetes Operator creates for a load test, how the test goes from Pending to Succeeded or Failed, and what the operator does when something goes wrong.
---

# How it works

A test is a `LocustTest`, a custom resource. The operator creates the master and the workers for it, follows the test until it has ended, and writes the result to the status of the `LocustTest`.

Here the same test runs twice. The first release answers in time, the second one is too slow, so the test fails:

<div class="recording" data-title="Recorded on 28 December 2026. Waits are shortened." data-times="0 0.2 0.7 1 1 1 4.2 4.4 4.8 51.8 53.6 55.2 69.3 69.8 70.1 70.8 70.9 71.5 71.6 71.6 74.8 75.4 75.6 114.9 116.9 118.7 119" markdown>

```console
$ kubectl apply -f checkout.yaml
locusttest.locust.io/checkout created
$ kubectl get locusttest checkout -w
NAME       PHASE     WORKERS   CONNECTED   AGE
checkout   Running   2                     0s
checkout   Running   2                     0s
checkout   Running   2         1           4s
checkout   Running   2         1           4s
checkout   Running   2         2           4s
checkout   Succeeded   2         2           51s
$ kubectl get locusttest checkout \
    -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
Test completed successfully: 187 requests, 0% failed, p50 23ms, p95 43ms, p99 62ms
# The next release answers more slowly
$ kubectl delete locusttest checkout
locusttest.locust.io "checkout" deleted from default namespace
$ kubectl apply -f checkout.yaml
locusttest.locust.io/checkout created
$ kubectl get locusttest checkout -w
NAME       PHASE     WORKERS   CONNECTED   AGE
checkout   Running   2                     1s
checkout   Running   2         1           4s
checkout   Running   2         1           5s
checkout   Running   2         2           5s
checkout   Running   2         2           44s
checkout   Failed    2         2           46s
$ kubectl get locusttest checkout \
    -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
p95 1.2s is above 800ms
```

</div>

## What the operator creates { #architecture-overview }

```mermaid
flowchart LR
    CR[LocustTest] --> MasterJob[Master Job] --> MasterPod[Master pod]
    CR --> Service[Master Service]
    CR --> WorkerJob[Worker Job] --> WorkerPods[Worker pods]
```

- **A Job for the master**, with one pod. Unless the test uses OpenTelemetry, the pod has a second container that exports [metrics](metrics_and_dashboards.md) for Prometheus.
- **A Job for the workers**, with as many pods as `spec.worker.replicas` says.
- **A Service**, through which the workers reach the master on port 5557.

The names come from the name of the test: `checkout` gets the Jobs `checkout-master` and `checkout-worker` and the Service `checkout-master`. Dots become dashes, so the tests `team.api` and `team-api` can't exist in the same namespace at the same time. The second one fails with the reason `NameConflict`.

The Jobs and the Service belong to the `LocustTest` through [owner references](https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/), so Kubernetes deletes them together with it.

## The life of a test { #reconciliation-loop }

```mermaid
stateDiagram-v2
    [*] --> Pending: LocustTest created
    Pending --> Running: Both Jobs created, workers started
    Running --> Succeeded: Locust exits with code 0
    Running --> Failed: A Job fails or is deleted, or pods unhealthy
    Pending --> Failed: Resource invalid, name taken or spec changed
    Pending --> Failed: Master Job failed or deleted, or its pod unhealthy
    Succeeded --> [*]
    Failed --> [*]
```

**Pending:** The operator creates the Service, the Job of the master and the Job of the workers. When both Jobs exist, the test becomes `Running` and never returns to `Pending`.

With the startup policy `MasterReady`, the Job of the workers is created suspended. The test stays `Pending` until the master pod is ready or the timeout has passed, and then the operator resumes the Job. See [Start workers after the master](how-to-guides/scaling/scale-workers.md#start-workers-after-the-master).

**Running:** The operator watches whether the Jobs complete or fail, whether the pods are healthy, and how many workers became ready. The pods may still be starting in this phase.

**Succeeded or Failed:** The phase never changes again. The Jobs and their pods stay until the `LocustTest` is deleted or the [TTL of the Jobs](how-to-guides/configuration/configure-ttl.md) expires.

[Status and conditions](reference/status.md) explains all fields of the status and every reason.

### Immutable tests

The operator ignores changes to the `spec` of an existing `LocustTest`, so each run uses exactly the configuration it was created with. To change a test, delete it and create it again.

If the spec of a running test is edited, the operator sets the condition `SpecDrifted`. A finished test doesn't show that its spec was edited. There is one exception: an edit between the creation of the two Jobs [fails the test](#when-a-resource-cannot-be-created) with the reason `SpecChanged`.

## When something goes wrong

### Failed does not stop the load

When a test becomes `Failed`, the operator leaves its Jobs alone, so that the logs of their pods can still be read. Those pods may keep sending load. They can even start doing so later, for example when somebody creates the Secret they were waiting for.

To stop the load, delete the `LocustTest`. Save the logs first, because the pods go with it.

There is one exception. If the Job of the workers can never be created (`NameConflict`, `ResourceInvalid` or `SpecChanged`), the operator deletes the Job of the master, which would only wait for workers that never come.

### When pods fail { #pod-health-monitoring }

Pods need time to be scheduled, to pull their images and to mount their volumes. The operator therefore ignores their failures for **2 minutes** after the oldest pod was created. If the pods of the workers are created after that of the master, the time counts from the oldest worker pod. It ends early when the test is over, and a failed Job of the workers fails the test at once.

After that, these problems fail the test:

- **CrashLoopBackOff:** A container exited with an error. Locust itself is never restarted. If Locust ends with an error on the master, that is the result of the test and not a pod failure.
- **ImagePullBackOff:** The image can't be pulled.
- **CreateContainerConfigError:** An environment variable refers to a ConfigMap, a Secret or a key that doesn't exist.
- **Scheduling errors:** No node is available, or none has enough resources.

The condition `PodsHealthy` names the reason, the affected pods, and the missing ConfigMap or Secret. By then, the test has failed. Delete the `LocustTest`, create the missing object, then create the `LocustTest` again.

Only pods that the Jobs of the test control count. The operator ignores others, even if they have the label `performance-test-name` of the test.

### When the pods cannot be created

A quota on CPU, memory or the number of pods doesn't stop the Jobs, it stops their pods. The same goes for Pod Security admission and a `LimitRange`. The test is then `Running` with `PodsHealthy=True`, although some or all of its pods don't exist. Kubernetes keeps trying to create them, and the events of the Jobs say why it fails:

```bash
kubectl describe job --show-events <test-name>-master <test-name>-worker
```

### When a resource cannot be created

| What happened | What the operator does |
|---------------|------------------------|
| The API server rejects a field of a resource as invalid | The test fails with the reason `ResourceInvalid` and the message of the API server. |
| The operator can't read a value in the LocustTest, for example the CPU limit `1e1.5` | The test fails with the reason `ResourceInvalid` and a message that names the value. |
| The spec is too large, for example because of more than about 400 environment variables | The test fails with the reason `ResourceInvalid`. Put many variables into a ConfigMap and use [`configMapRefs`](api_reference.md#spec.env.configMapRefs). |
| A quota on Jobs or Services, an admission policy or missing permissions forbid a resource | The test stays `Pending` with the reason `ResourceForbidden`. The operator tries again at growing intervals, at most about 17 minutes apart. |
| The request fails for any other reason, for example because an admission webhook is unreachable or refuses without an error code | The test stays `Pending` with the reason `ResourceCreateFailed`. The operator tries again in the same way. |
| The name of a resource is taken by an earlier `LocustTest` with the same name, or by an object that is being deleted | The test stays `Pending` with the reason `WaitingForDeletion` and starts when the name is free. |
| The name of a resource is taken by anything else | The test fails with the reason `NameConflict`. The operator doesn't touch the other object. |
| The spec was edited after the Job of the master was created, but before that of the workers | The test fails with the reason `SpecChanged`, because the two Jobs would not match. Delete the `LocustTest` and create it again. |

The reason is in the condition `Ready`.

### Deleted Jobs and Services

The operator starts the load of a test once. If a Job is deleted before it has finished, the operator doesn't create it again. The test becomes `Failed` with the reason `JobDeleted`, and a warning event names the Job. To run the test again, delete the `LocustTest` and create it again.

If the operator wasn't running when the Job was deleted, it can't know how the Job ended. It then waits 10 seconds and fails the test with the reason `ResultUnknown`. The condition `JobsCreated` records which Jobs have been created. That is how the operator tells a deleted Job from one that it still has to create, also after a restart.

If the Service of the master is deleted while the test is running, the operator creates it again, if possible with the same IP. With another IP, workers that lose their connection can't find the master any more. If the Service can't be created, the test doesn't fail, and `Ready` is `False` with the reason until it can.

## Validation webhooks

The operator has a webhook that refuses a `LocustTest` with a mistake before it is stored. It is [off by default](helm_deploy.md#webhook-configuration-optional) in the Helm chart. It checks:

- **The name of the test.** The names of its resources, such as `<name>-worker`, must not be longer than 63 characters, the limit of Kubernetes.
- **Mount paths of Secrets and volumes.** They must not collide with reserved paths such as `/lotest/src`, where the test files are.
- **Names of volumes.** Names such as `secret-*` and `locust-lib` are reserved, and each entry in `volumeMounts` has to name a volume of the test.
- **OpenTelemetry.** If it is on, `endpoint` has to be set.
- **The start of the workers.** The policy has to be known. A timeout has to be above 0 and needs the policy `MasterReady`, which also needs the default port of the master.
- **Thresholds.** The master needs a `-f` argument that the operator can extend, and the test must not use the [names that thresholds need](how-to-guides/configuration/set-thresholds.md#good-to-know).

## More than one replica of the operator { #leader-election-high-availability }

The Helm chart runs two replicas. They compete for a Kubernetes Lease, and only the replica that holds it, the leader, handles tests. If its pod crashes or is evicted, the other replica takes over once the Lease has expired, after about 15 seconds. It carries on from the status of the `LocustTest` objects.

The chart, the OLM bundle and the manifests in `config/` set the flag `--leader-elect`. If the operator is started in another way, set it before running more than one replica, or they work against each other.

## Inside the operator

The operator is written in Go with [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime). It looks at a test again when the `LocustTest` is created, changed or deleted, when one of its Jobs completes or fails, and when a container exits or a pod can't be scheduled or started. The pods belong to the Jobs and not to the `LocustTest`, so the operator finds the test of a pod by the label `performance-test-name`.

Any number of tests can run at the same time. The operator works on up to 10 of them at once, so a slow answer of the API server in one namespace doesn't hold up the tests in others, unless 10 tests wait for it. In one namespace, it creates the resources of one test after the other, so that two tests created together don't each get half of what a quota allows. A quota over several namespaces, such as a `ClusterResourceQuota` of OpenShift, can still be split like that. Both tests then stay `Pending` until one is deleted or the quota grows.

Two events for a test can follow each other so quickly that the operator still has an old copy of it. If the API server refuses the new status for that reason, the operator reads the stored test again and derives the status from it, so a finished test stays finished.
