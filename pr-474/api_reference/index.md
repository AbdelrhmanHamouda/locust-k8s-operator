# API Reference

## Overview

| Property       | Value                             |
| -------------- | --------------------------------- |
| **Group**      | `locust.io`                       |
| **Kind**       | `LocustTest`                      |
| **Versions**   | v2 (recommended), v1 (deprecated) |
| **Short Name** | `lotest`                          |
| **Scope**      | Namespaced                        |

______________________________________________________________________

## LocustTest v2 (Recommended)

### Spec Fields

#### Root Fields

| Field              | Type                                          | Required | Default        | Description                                                                    |
| ------------------ | --------------------------------------------- | -------- | -------------- | ------------------------------------------------------------------------------ |
| `image`            | string                                        | **Yes**  | -              | Container image for Locust pods (e.g., `locustio/locust:2.43.3`)               |
| `imagePullPolicy`  | string                                        | No       | `IfNotPresent` | Image pull policy: `Always`, `IfNotPresent`, `Never`                           |
| `imagePullSecrets` | []LocalObjectReference                        | No       | -              | Secrets for pulling from private registries (specify as `- name: secret-name`) |
| `master`           | [MasterSpec](#masterspec)                     | **Yes**  | -              | Master pod configuration                                                       |
| `worker`           | [WorkerSpec](#workerspec)                     | **Yes**  | -              | Worker pod configuration                                                       |
| `testFiles`        | [TestFilesConfig](#testfilesconfig)           | No       | -              | ConfigMap references for test files                                            |
| `scheduling`       | [SchedulingConfig](#schedulingconfig)         | No       | -              | Affinity, tolerations, nodeSelector                                            |
| `env`              | [EnvConfig](#envconfig)                       | No       | -              | Environment variable injection                                                 |
| `volumes`          | []corev1.Volume                               | No       | -              | Additional volumes to mount                                                    |
| `volumeMounts`     | [][TargetedVolumeMount](#targetedvolumemount) | No       | -              | Volume mounts with target filtering                                            |
| `security`         | [SecurityConfig](#securityconfig)             | No       | -              | Pod and container security context configuration                               |
| `observability`    | [ObservabilityConfig](#observabilityconfig)   | No       | -              | OpenTelemetry configuration                                                    |
| `thresholds`       | [ThresholdsConfig](#thresholdsconfig)         | No       | -              | Limits for the results. The test fails if one is exceeded                      |

#### MasterSpec

| Field         | Type                              | Required | Default                        | Description                                                                                                                                                                                           |
| ------------- | --------------------------------- | -------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `command`     | string                            | **Yes**  | -                              | Locust command seed (e.g., `--locustfile /lotest/src/test.py --host https://example.com`). See [quoting](#quoting-in-command).                                                                        |
| `resources`   | corev1.ResourceRequirements       | No       | From operator config           | CPU/memory requests and limits                                                                                                                                                                        |
| `labels`      | map[string]string                 | No       | -                              | Additional labels for master pod. See [reserved labels](#reserved-labels).                                                                                                                            |
| `annotations` | map[string]string                 | No       | -                              | Additional annotations for master pod. See [reserved names](#thresholdsconfig) for tests with thresholds.                                                                                             |
| `autostart`   | bool                              | No       | `true`                         | Start test automatically when workers connect. If `false`, you [start and end it yourself](https://abdelrhmanhamouda.github.io/locust-k8s-operator/faq/#how-do-i-control-a-test-from-the-web-ui).     |
| `autoquit`    | [AutoquitConfig](#autoquitconfig) | No       | `{enabled: true, timeout: 60}` | Auto-quit behavior after test completion. Ignored if `autostart` is `false`, even if you set it, unless you pass `--autostart` yourself.                                                              |
| `extraArgs`   | []string                          | No       | -                              | Additional command-line arguments, for example [`--expect-workers-max-wait`](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join) |

#### WorkerSpec

| Field         | Type                                        | Required | Default              | Description                                                                                         |
| ------------- | ------------------------------------------- | -------- | -------------------- | --------------------------------------------------------------------------------------------------- |
| `command`     | string                                      | **Yes**  | -                    | Locust command seed (e.g., `--locustfile /lotest/src/test.py`). See [quoting](#quoting-in-command). |
| `replicas`    | int32                                       | **Yes**  | -                    | Number of worker replicas (1-500)                                                                   |
| `resources`   | corev1.ResourceRequirements                 | No       | From operator config | CPU/memory requests and limits                                                                      |
| `labels`      | map[string]string                           | No       | -                    | Additional labels for worker pods. See [reserved labels](#reserved-labels).                         |
| `annotations` | map[string]string                           | No       | -                    | Additional annotations for worker pods                                                              |
| `extraArgs`   | []string                                    | No       | -                    | Additional command-line arguments                                                                   |
| `startup`     | [WorkerStartupConfig](#workerstartupconfig) | No       | -                    | When the workers start                                                                              |

#### WorkerStartupConfig

See [Start workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).

| Field     | Type     | Required | Default    | Description                                                                                                                                                                                                               |
| --------- | -------- | -------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `policy`  | string   | No       | `Parallel` | `Parallel` starts the workers together with the master. `MasterReady` starts them once the master accepts connections                                                                                                     |
| `timeout` | duration | No       | `5m`       | How long the workers wait for the master, above 0. Can only be set with the policy `MasterReady`. It counts from the start of the master container. The workers start when it has passed, even if the master is not ready |

#### Quoting in `command`

`command` is split into arguments at whitespace. Put an argument that contains spaces in single or double quotes, for example `--tags "smoke test"` or `--tags="smoke test"`. The quotes are removed.

A quote only has this effect at the start of an argument or directly after a `=`. Anywhere else it is an ordinary character, so `don't` and `{"user":"a"}` are passed on unchanged. JSON that contains spaces needs quotes around it: `--payload '{"user": "a"}'`.

There is no shell: backslashes and `#` are passed on as they are. If a quote is not closed, quotes are kept as ordinary characters and the command is split at whitespace only. To pass an argument with no splitting at all, use `extraArgs`.

#### Reserved labels

The operator sets `performance-test-name`, `performance-test-pod-name` and `managed-by` on every pod, and `locust.io/test-uid` on the master pod. It relies on them. Values for these keys in `labels` are ignored.

Known issue: the `app` label

Every pod of a test also gets the label `app: <test-name>`. If a Service in the same namespace selects on that value, it sends traffic to the Locust pods too. Give the test another name than your application, or set your own `app` value in the `labels` of the master and the worker. If you need this changed, please [open an issue](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues).

#### AutoquitConfig

| Field     | Type  | Required | Default | Description                                     |
| --------- | ----- | -------- | ------- | ----------------------------------------------- |
| `enabled` | bool  | No       | `true`  | Enable auto-quit after test completion          |
| `timeout` | int32 | No       | `60`    | Seconds to wait before quitting after test ends |

#### TestFilesConfig

| Field             | Type   | Required | Default           | Description                                                                                                                                                                                                                                                         |
| ----------------- | ------ | -------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `configMapRef`    | string | No       | -                 | ConfigMap containing test files                                                                                                                                                                                                                                     |
| `libConfigMapRef` | string | No       | -                 | ConfigMap containing library files, which the test script can `import`. The operator sets `PYTHONPATH` to `libMountPath` for this. If your image or `env.configMapRefs` sets `PYTHONPATH`, that value is replaced. Set the whole path in `env.variables` to keep it |
| `srcMountPath`    | string | No       | `/lotest/src`     | Mount path for test files                                                                                                                                                                                                                                           |
| `libMountPath`    | string | No       | `/opt/locust/lib` | Mount path for library files. Only on `PYTHONPATH` if `libConfigMapRef` is set                                                                                                                                                                                      |

#### SchedulingConfig

| Field              | Type                | Required | Default | Description                                                                                                                                                                                                                                                                    |
| ------------------ | ------------------- | -------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `affinity`         | corev1.Affinity     | No       | -       | Standard Kubernetes affinity rules                                                                                                                                                                                                                                             |
| `tolerations`      | []corev1.Toleration | No       | -       | Standard Kubernetes tolerations                                                                                                                                                                                                                                                |
| `nodeSelector`     | map[string]string   | No       | -       | Node selector labels                                                                                                                                                                                                                                                           |
| `runtimeClassName` | string              | No       | -       | Pod `runtimeClassName` for master and worker pods (e.g. `gvisor`). Omit it to inherit the operator-wide default (`DEFAULT_RUNTIME_CLASS_NAME` / Helm `locustPods.runtimeClassName`); set it to `""` to explicitly opt out of that default and use the cluster default runtime. |

Sandboxed runtimes (gVisor / Kata)

Set `scheduling.runtimeClassName` to run Locust master and worker pods under a sandboxed container runtime. The named [RuntimeClass](https://kubernetes.io/docs/concepts/containers/runtime-class/) must already exist in the cluster. Example:

```yaml
spec:
  scheduling:
    runtimeClassName: gvisor
```

The operator-wide default is not an enforcement boundary. Any CR author can override it or opt out with `runtimeClassName: ""`. Enforce mandatory sandboxing with a cluster policy engine instead. See [Use a runtime class](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md).

#### EnvConfig

| Field           | Type                                        | Required | Default | Description                                   |
| --------------- | ------------------------------------------- | -------- | ------- | --------------------------------------------- |
| `configMapRefs` | [][ConfigMapEnvSource](#configmapenvsource) | No       | -       | ConfigMaps to inject as environment variables |
| `secretRefs`    | [][SecretEnvSource](#secretenvsource)       | No       | -       | Secrets to inject as environment variables    |
| `variables`     | []corev1.EnvVar                             | No       | -       | Individual environment variables              |
| `secretMounts`  | [][SecretMount](#secretmount)               | No       | -       | Secrets to mount as files                     |

#### ConfigMapEnvSource

| Field    | Type   | Required | Default | Description                              |
| -------- | ------ | -------- | ------- | ---------------------------------------- |
| `name`   | string | **Yes**  | -       | ConfigMap name                           |
| `prefix` | string | No       | -       | Prefix to add to all keys (e.g., `APP_`) |

#### SecretEnvSource

| Field    | Type   | Required | Default | Description               |
| -------- | ------ | -------- | ------- | ------------------------- |
| `name`   | string | **Yes**  | -       | Secret name               |
| `prefix` | string | No       | -       | Prefix to add to all keys |

#### SecretMount

| Field       | Type   | Required | Default | Description              |
| ----------- | ------ | -------- | ------- | ------------------------ |
| `name`      | string | **Yes**  | -       | Secret name              |
| `mountPath` | string | **Yes**  | -       | Path to mount the secret |
| `readOnly`  | bool   | No       | `true`  | Mount as read-only       |

#### TargetedVolumeMount

| Field       | Type   | Required | Default | Description                                    |
| ----------- | ------ | -------- | ------- | ---------------------------------------------- |
| `name`      | string | **Yes**  | -       | Volume name (must match a volume in `volumes`) |
| `mountPath` | string | **Yes**  | -       | Path to mount the volume                       |
| `subPath`   | string | No       | -       | Sub-path within the volume                     |
| `readOnly`  | bool   | No       | `false` | Mount as read-only                             |
| `target`    | string | No       | `both`  | Target pods: `master`, `worker`, or `both`     |

#### SecurityConfig

| Field                      | Type                      | Required | Default                          | Description                                                                                                                                                                                     |
| -------------------------- | ------------------------- | -------- | -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `podSecurityContext`       | corev1.PodSecurityContext | No       | `seccompProfile: RuntimeDefault` | Pod-level security context applied to all containers in the pod. When set, this completely overrides the operator's default. On OpenShift, leave unset or configure it to comply with your SCC. |
| `containerSecurityContext` | corev1.SecurityContext    | No       | -                                | Security context applied to the Locust container in each pod                                                                                                                                    |

See [Configure pod security settings](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md) for the default security posture and hardening examples.

#### ObservabilityConfig

| Field           | Type                                        | Required | Default | Description                 |
| --------------- | ------------------------------------------- | -------- | ------- | --------------------------- |
| `openTelemetry` | [OpenTelemetryConfig](#opentelemetryconfig) | No       | -       | OpenTelemetry configuration |

#### OpenTelemetryConfig

| Field          | Type              | Required            | Default | Description                                                                                                                                                                                                    |
| -------------- | ----------------- | ------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `enabled`      | bool              | No                  | `false` | Enable OpenTelemetry integration. Needs an [image with the OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites) |
| `endpoint`     | string            | Required if enabled | -       | URL of the OTel collector (e.g., `http://otel-collector:4317`)                                                                                                                                                 |
| `protocol`     | string            | No                  | `grpc`  | Protocol: `grpc` or `http/protobuf`                                                                                                                                                                            |
| `insecure`     | bool              | No                  | `false` | Connect without TLS. Only for `grpc` and an endpoint without a scheme                                                                                                                                          |
| `extraEnvVars` | map[string]string | No                  | -       | Additional OTel environment variables. By default, `OTEL_SERVICE_NAME` is the name of the test, and `OTEL_RESOURCE_ATTRIBUTES` starts with `service.namespace=<namespace>`                                     |

#### ThresholdsConfig

At least one field is required. See [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) for what else makes such a test fail.

| Field          | Type     | Required | Default | Description                                                                                                                                              |
| -------------- | -------- | -------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `p50`          | duration | No       | -       | Limit for the median response time, at least `1ms`, in `h`, `m`, `s` or `ms` (e.g., `200ms`)                                                             |
| `p95`          | duration | No       | -       | Limit for the 95th percentile of the response time, as above (e.g., `500ms`)                                                                             |
| `p99`          | duration | No       | -       | Limit for the 99th percentile of the response time, as above (e.g., `1.5s`)                                                                              |
| `failureRatio` | string   | No       | -       | Limit for the share of requests that failed, `0%` to `100%` with up to 4 decimals (e.g., `0.5%`). Without it, failed requests alone do not fail the test |

A test with thresholds only succeeds if the operator could read its results from the master pod. It needs Locust 2.11.0 or later and a `-f` or `--locustfile` argument in `master.command` or `master.extraArgs`. It cannot use the volume name `locust-operator`, paths below `/locust-operator`, or the annotations `locust.io/thresholds` and `locust.io/thresholds-script` on the master.

### Status Fields

| Field                | Type                        | Description                                                          |
| -------------------- | --------------------------- | -------------------------------------------------------------------- |
| `phase`              | string                      | Current lifecycle phase: `Pending`, `Running`, `Succeeded`, `Failed` |
| `observedGeneration` | int64                       | Most recent generation observed by the controller                    |
| `expectedWorkers`    | int32                       | Number of expected worker replicas (from spec)                       |
| `connectedWorkers`   | int32                       | Number of worker pods that became ready                              |
| `startTime`          | metav1.Time                 | When the test transitioned to Running                                |
| `completionTime`     | metav1.Time                 | When the test reached Succeeded or Failed                            |
| `results`            | [TestResults](#testresults) | Figures of a finished test. Only for tests with `thresholds`         |
| `conditions`         | []metav1.Condition          | Standard Kubernetes conditions (see below)                           |

Note

`connectedWorkers` counts worker pods that became ready. The operator cannot see whether a worker has connected to the Locust master. The number does not go down when workers end, so a finished test still shows how many there were.

#### TestResults

The figures cover all requests of the test together. The response times are left out if no request had one.

| Field               | Type   | Description                                         |
| ------------------- | ------ | --------------------------------------------------- |
| `requests`          | int64  | Number of requests                                  |
| `failures`          | int64  | Number of requests that failed                      |
| `failureRatio`      | string | Share of requests that failed, for example `0.12%`  |
| `requestsPerSecond` | string | Average over the whole test, for example `160.7`    |
| `p50Milliseconds`   | int64  | Median response time, rounded to whole milliseconds |
| `p95Milliseconds`   | int64  | 95th percentile of the response time                |
| `p99Milliseconds`   | int64  | 99th percentile of the response time                |

#### Phase Lifecycle

```
stateDiagram-v2
    [*] --> Pending: CR Created
    Pending --> Running: Both Jobs created, workers started
    Running --> Succeeded: Master Job completed
    Running --> Failed: Master or worker Job failed
    Running --> Failed: Pod health check failed (after grace period)
    Running --> Failed: Job deleted
    Pending --> Failed: Resource invalid, name taken or spec changed
    Pending --> Failed: Master Job failed or deleted, or its pod unhealthy
```

| Phase       | Meaning                                                                                                                                                                                                      | What to do                                                                                                                                                       |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Pending`   | Resources are being created (Service, master Job, worker Job). Initial state after CR creation. Workers with the startup policy `MasterReady` wait for the master in this phase. A test never returns to it. | If the test stays here, check the `Ready` condition.                                                                                                             |
| `Running`   | Both Jobs exist and the workers do not wait for the master. The pods may still be starting. `startTime` is set on this transition.                                                                           | Monitor worker connections and test progress.                                                                                                                    |
| `Succeeded` | Master Job completed successfully (exit code 0). `completionTime` is set.                                                                                                                                    | Collect results. CR can be deleted or kept for records.                                                                                                          |
| `Failed`    | A Job failed, pod health checks detected persistent failures after the 2-minute grace period, a Job was deleted, or a resource could not be created. `completionTime` is set.                                | Check the `Ready` and `PodsHealthy` conditions, pod logs and events. The pods may still be sending load. Delete the test to stop them, and recreate it to retry. |

`Succeeded` and `Failed` are final. The operator does not change a finished test and does not run it again.

`Failed` does not stop the load

Jobs that already exist stay, and their pods may keep running or start later. Delete the LocustTest to stop them. See [Failed does not stop the load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#failed-does-not-stop-the-load).

The operator waits up to 2 minutes after pod creation before reporting pod health failures. This prevents false alarms during normal startup activities like image pulling, volume mounting, and scheduling.

#### Condition Types

**Ready**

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
| `False` | `MasterDisrupted`        | The master was stopped before Locust ended by itself, for example because its pod was evicted or deleted. The test has failed                                                                                                                  |
| `False` | `ThresholdsInvalid`      | The operator cannot check the thresholds of this test. It has failed without running. The message says what to change                                                                                                                          |
| `False` | `ThresholdsFailed`       | A result is above its [threshold](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md). The test has failed                                                                            |
| `False` | `ThresholdsNotEvaluated` | Nobody knows whether the thresholds were met, for example because the master pod was gone before its results could be read. The test has failed. The message says why                                                                          |

With `ResourceForbidden`, `ResourceCreateFailed` and `WaitingForDeletion` the test stays `Pending`. The first two also appear if workers that waited for the master can't be started. The exception is a master Service that was deleted while the test is `Running` and can't be recreated. Whatever the reason, that doesn't fail the test. `Ready` becomes `True` again when the Service is back.

**WorkersConnected**

| Status  | Reason                | Meaning                                                             |
| ------- | --------------------- | ------------------------------------------------------------------- |
| `True`  | `AllWorkersConnected` | All expected worker pods became ready                               |
| `False` | `WaitingForWorkers`   | Initial state, waiting for worker pods                              |
| `False` | `WaitingForMaster`    | The workers have not been started, because they wait for the master |
| `False` | `WorkersMissing`      | Some worker pods have not become ready (message shows N/M count)    |

**TestCompleted**

| Status  | Reason                   | Meaning                                                                                                                                        |
| ------- | ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `True`  | `TestSucceeded`          | Test completed successfully                                                                                                                    |
| `True`  | `TestFailed`             | Test completed with failure                                                                                                                    |
| `True`  | `MasterDisrupted`        | The master was stopped before Locust ended by itself. The test counts as failed                                                                |
| `True`  | `ThresholdsInvalid`      | The operator cannot check the thresholds. The test has failed without running                                                                  |
| `True`  | `ThresholdsFailed`       | A result is above its [threshold](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) |
| `True`  | `ThresholdsNotEvaluated` | Nobody knows whether the thresholds were met. The test counts as failed                                                                        |
| `False` | `TestInProgress`         | Test has not finished                                                                                                                          |

When the test has ended, the message says why, as far as the operator knows:

| Message                                                                                             | Meaning                                                                                                                                                                                                                                                                                   |
| --------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Locust exited with code 1: p95 910 ms is above 800 ms`                                             | Locust failed. The text after the code is what your test script wrote to `/dev/termination-log`. See [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/#step-5-add-rules-of-your-own)                                               |
| `Locust exited with code 1`                                                                         | Locust failed and left no text. By default it exits with 1 if a single request failed. Errors such as a broken test script have the same code, so check the logs                                                                                                                          |
| `Locust exited with code 137 (OOMKilled, out of memory)`                                            | The master container ran out of memory                                                                                                                                                                                                                                                    |
| `Test completed successfully`                                                                       | Locust exited with code 0. Text from the test script follows after a colon                                                                                                                                                                                                                |
| `Test failed. The pod failed with reason OutOfcpu: ...`                                             | Kubernetes refused or ended the master pod, and there is no exit code. The reason is that of the pod, or of its `DisruptionTarget` condition. If a node is lost, the test fails 1 minute after the grace period of the pod. Kubernetes only deletes such a pod after 5 minutes by default |
| `Test failed, but Locust exited with code 0. The pod failed with reason EvictionByEvictionAPI: ...` | The master pod was evicted or preempted, or its node was drained, while Locust ran. Locust stopped early, so the test does not count as passed                                                                                                                                            |
| `... The pod was deleted before Locust ended`                                                       | Somebody deleted the master pod                                                                                                                                                                                                                                                           |
| `Test failed: Job has reached the specified backoff limit`                                          | The master Job failed and the operator could not find out more, usually because it was not running when the pod disappeared. The text after the colon is that of the Job                                                                                                                  |

Tests with thresholds have [messages of their own](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/#read-the-results).

If a test fails for another reason, such as a crashed worker or a deleted Job, the message describes that.

If the worker Job has failed as well, `The worker Job also failed: ...` follows. Either failure can be the cause of the other, so read both.

The operator shortens each text that comes from Kubernetes or a container to 1024 characters.

**PodsHealthy**

| Status  | Reason                | Meaning                                                                                                                                                                                            |
| ------- | --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `True`  | `PodsHealthy`         | All pods are ready, or none has failed after the grace period. `Locust ended with an error, see TestCompleted` means that the test failed on the master, for example because of a missed threshold |
| `True`  | `PodsStarting`        | Within the 2-minute grace period, and not all pods are ready. Failures are not reported yet                                                                                                        |
| `False` | `ImagePullError`      | One or more pods cannot pull container image                                                                                                                                                       |
| `False` | `ConfigurationError`  | ConfigMap or Secret for an environment variable not found                                                                                                                                          |
| `False` | `SchedulingError`     | Pod cannot be scheduled (node affinity, resources)                                                                                                                                                 |
| `False` | `CrashLoopBackOff`    | A container exited with an error or was killed, for example because it ran out of memory. Locust itself is never restarted                                                                         |
| `False` | `InitializationError` | Init container failed                                                                                                                                                                              |
| `False` | `MasterDisrupted`     | The master pod is being stopped, or was, before Locust ended. The message says why. The test fails once the pod has ended                                                                          |

**JobsCreated**

Appears once the master Job has been created.

| Status  | Reason                | Meaning                                                                              |
| ------- | --------------------- | ------------------------------------------------------------------------------------ |
| `True`  | `JobsCreated`         | The master and worker Jobs have been created. It stays `True` after they are deleted |
| `False` | `WorkerJobNotCreated` | The master Job has been created, the worker Job has not                              |

**SpecDrifted**

| Status | Reason              | Meaning                                                                                 |
| ------ | ------------------- | --------------------------------------------------------------------------------------- |
| `True` | `SpecChangeIgnored` | CR spec was modified after creation. Changes are ignored. Delete and recreate to apply. |

The `SpecDrifted` condition only appears if the CR spec was edited before the test finished.

#### Events

The operator emits these events on the LocustTest:

| Type    | Reason                                                                                                                                                                                            | When                                                                                |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Normal  | `Created`                                                                                                                                                                                         | A Service or Job was created                                                        |
| Normal  | `TestStarted`                                                                                                                                                                                     | The test became `Running`                                                           |
| Normal  | `TestCompleted`                                                                                                                                                                                   | The test became `Succeeded`                                                         |
| Warning | `TestFailed`                                                                                                                                                                                      | The test became `Failed`. The message says why, as in the `TestCompleted` condition |
| Warning | `PodFailure`                                                                                                                                                                                      | The pod health check found a problem                                                |
| Warning | `JobDeleted`, `ResultUnknown`, `NameConflict`, `SpecChanged`, `ResourceInvalid`, `ResourceForbidden`, `ResourceCreateFailed`, `ThresholdsInvalid`, `WorkerStartupInvalid`, `WorkerStartupTimeout` | The `Ready` condition got this reason                                               |
| Warning | `ResourceDeleted`                                                                                                                                                                                 | The master Service was deleted and has been created again                           |
| Normal  | `Deleted`                                                                                                                                                                                         | The master Job was deleted, because the worker Job can never be created             |
| Normal  | `Deleting`                                                                                                                                                                                        | The LocustTest is being deleted                                                     |

#### Checking Status

```bash
# Quick status overview
kubectl get locusttest my-test

# Detailed status with conditions
kubectl get locusttest my-test -o jsonpath='{.status}' | jq .

# Watch phase changes in real-time
kubectl get locusttest my-test -w

# Check specific condition
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}'

# Check how many worker pods became ready
kubectl get locusttest my-test -o jsonpath='{.status.connectedWorkers}/{.status.expectedWorkers}'
```

#### CI/CD Integration

`kubectl wait` works with the conditions above. See [Monitor test status](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) and the [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md) tutorial, which has a complete GitHub Actions workflow. To decide what counts as a failure, use [`thresholds`](#thresholdsconfig).

### Complete v2 Example

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: comprehensive-test
spec:
  image: locustio/locust-otel:2.48.0  # Contains the OpenTelemetry packages
  imagePullPolicy: IfNotPresent

  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com --users 1000 --spawn-rate 50 --run-time 10m"
    resources:
      requests:
        memory: "256Mi"
        cpu: "100m"
      limits:
        memory: "512Mi"
        cpu: "500m"
    labels:
      role: master
    autostart: true
    autoquit:
      enabled: true
      timeout: 120

  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 10
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"
        cpu: "1000m"
    labels:
      role: worker

  testFiles:
    configMapRef: my-test-scripts
    libConfigMapRef: my-lib-files

  scheduling:
    runtimeClassName: gvisor
    nodeSelector:
      node-type: performance
    tolerations:
      - key: "dedicated"
        operator: "Equal"
        value: "performance"
        effect: "NoSchedule"

  env:
    secretRefs:
      - name: api-credentials
        prefix: "API_"
    configMapRefs:
      - name: app-config
    variables:
      - name: LOG_LEVEL
        value: "INFO"

  volumes:
    - name: test-data
      persistentVolumeClaim:
        claimName: test-data-pvc

  volumeMounts:
    - name: test-data
      mountPath: /data
      target: both

  observability:
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"
      protocol: "grpc"
      extraEnvVars:
        OTEL_METRIC_EXPORT_INTERVAL: "10000"
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"

  thresholds:
    p95: 500ms
    p99: 1.5s
    failureRatio: "1%"
```

______________________________________________________________________

## LocustTest v1 (Deprecated)

Deprecated

The v1 API is deprecated and will be removed in v3.0. Use v2 for new deployments. See the [Migration Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) for upgrade instructions.

### Spec Fields (v1)

| Field               | Type                   | Required | Default        | Description                                 |
| ------------------- | ---------------------- | -------- | -------------- | ------------------------------------------- |
| `masterCommandSeed` | string                 | **Yes**  | -              | Command seed for master pod                 |
| `workerCommandSeed` | string                 | **Yes**  | -              | Command seed for worker pods                |
| `workerReplicas`    | int32                  | **Yes**  | -              | Number of worker replicas (1-500)           |
| `image`             | string                 | **Yes**  | -              | Container image                             |
| `imagePullPolicy`   | string                 | No       | `IfNotPresent` | Image pull policy                           |
| `imagePullSecrets`  | []string               | No       | -              | Pull secrets                                |
| `configMap`         | string                 | No       | -              | ConfigMap for test files                    |
| `libConfigMap`      | string                 | No       | -              | ConfigMap for library files                 |
| `labels`            | PodLabels              | No       | -              | Labels with `master` and `worker` maps      |
| `annotations`       | PodAnnotations         | No       | -              | Annotations with `master` and `worker` maps |
| `affinity`          | LocustTestAffinity     | No       | -              | Custom affinity structure                   |
| `tolerations`       | []LocustTestToleration | No       | -              | Custom toleration structure                 |

### Status (v1)

Since 2.4 a v1 object has the same `status` as the v2 object, see [Status Fields](#status-fields). Up to 2.3 it had none, and any write through `locust.io/v1` erased the status of the test.

### v1 Example

```yaml
apiVersion: locust.io/v1
kind: LocustTest
metadata:
  name: basic-test
spec:
  image: locustio/locust:2.43.3
  masterCommandSeed: "--locustfile /lotest/src/test.py --host https://example.com"
  workerCommandSeed: "--locustfile /lotest/src/test.py"
  workerReplicas: 3
  configMap: test-scripts
```

______________________________________________________________________

## Printer Columns

`kubectl get locusttests` (short: `kubectl get lotest`) shows these columns. Priority columns need `-o wide`:

| Column    | Description                                                                       |
| --------- | --------------------------------------------------------------------------------- |
| NAME      | Resource name                                                                     |
| PHASE     | Current phase (Pending/Running/Succeeded/Failed)                                  |
| WORKERS   | Requested worker count                                                            |
| CONNECTED | Number of worker pods that became ready                                           |
| P95(ms)   | 95th percentile of the response time, for tests with thresholds (priority column) |
| FAILURES  | Share of failed requests, for tests with thresholds (priority column)             |
| IMAGE     | Container image (priority column)                                                 |
| AGE       | Time since creation                                                               |

______________________________________________________________________

## Operator Binary Flags

These flags configure the operator pod itself (not LocustTest CRs). The Helm chart sets some of them in `deployment.yaml` and has no value for extra flags. If you run the binary directly or through your own kustomize overlay, pass them on the command line.

| Flag                          | Default   | Description                                                                                                                                                                                |
| ----------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `--enable-webhooks`           | `false`   | Enable conversion + validation webhooks. When `true`, `--webhook-cert-path` is required. Chart binding: `webhook.enabled`.                                                                 |
| `--webhook-cert-path`         | `""`      | Directory holding `tls.crt` / `tls.key`. Chart binding: hardcoded to `/tmp/k8s-webhook-server/serving-certs`.                                                                              |
| `--webhook-cert-name`         | `tls.crt` | Filename of the TLS certificate.                                                                                                                                                           |
| `--webhook-cert-key`          | `tls.key` | Filename of the TLS key.                                                                                                                                                                   |
| `--webhook-cert-wait-timeout` | `2m`      | Maximum time to wait for cert files to appear. Set to `0` to wait indefinitely (not recommended).                                                                                          |
| `--metrics-bind-address`      | `0`       | Metrics endpoint bind address (`0` disables, `:8080` HTTP, `:8443` HTTPS).                                                                                                                 |
| `--metrics-secure`            | `true`    | Serve metrics over HTTPS with TLS.                                                                                                                                                         |
| `--metrics-cert-path`         | `""`      | Directory holding metrics TLS files.                                                                                                                                                       |
| `--metrics-cert-name`         | `tls.crt` | Filename of the metrics TLS certificate.                                                                                                                                                   |
| `--metrics-cert-key`          | `tls.key` | Filename of the metrics TLS key.                                                                                                                                                           |
| `--health-probe-bind-address` | `:8081`   | Health probe endpoint bind address.                                                                                                                                                        |
| `--watch-namespace`           | `""`      | The only namespace in which the operator handles LocustTests. Empty means all namespaces. Chart binding: the release namespace if `k8s.clusterRole.enabled` is `false`, otherwise not set. |
| `--leader-elect`              | `false`   | Enable leader election for HA deployments.                                                                                                                                                 |
| `--enable-http2`              | `false`   | Enable HTTP/2 for metrics + webhook servers. Off by default to avoid the Rapid Reset CVE class.                                                                                            |
| `--zap-log-level`             | `info`    | Log level: `debug`, `info`, `error`, `panic`, or a number above 0 for more detail than `debug`.                                                                                            |
| `--zap-stacktrace-level`      | `error`   | Level from which log entries have a stack trace: `info`, `error` or `panic`.                                                                                                               |

### Deprecated environment variables

| Variable          | Replacement         | Removal          |
| ----------------- | ------------------- | ---------------- |
| `ENABLE_WEBHOOKS` | `--enable-webhooks` | A future release |

When both are set, the explicit flag wins. Empty `ENABLE_WEBHOOKS=""` is ignored. Valid values are those accepted by Go's `strconv.ParseBool`.
