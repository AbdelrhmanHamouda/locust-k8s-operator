# Configure automatic cleanup with TTL

Kubernetes can delete finished master and worker jobs, and their pods, after a time that you set (TTL, time-to-live). By default, the operator sets no TTL.

## What gets cleaned up

- **Deleted:** Master and worker Jobs and their Pods
- **Kept:** LocustTest CR, ConfigMaps, Secrets, Services

You can still review the status of the test with `kubectl get locusttest`. The phase of a finished test does not change when its jobs are deleted.

The countdown starts when the job finishes, not when it starts.

## Set TTL via Helm values

The value applies to all tests:

```yaml
# values.yaml
locustPods:
  ttlSecondsAfterFinished: 3600  # Clean up after 1 hour
```

Install or upgrade the operator:

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

## Common TTL values

| Value        | Duration  | Use case                                                                             |
| ------------ | --------- | ------------------------------------------------------------------------------------ |
| `0`          | Immediate | When you only need the phase of the test. [Logs are lost](#ttl-of-0)                 |
| `60`         | 1 minute  | The minimum for CI/CD, so that the pipeline can collect the logs with `kubectl logs` |
| `300`        | 5 minutes | Quick tests where results are exported immediately                                   |
| `3600`       | 1 hour    | Standard tests with manual result review                                             |
| `7200`       | 2 hours   | Long tests with delayed result analysis                                              |
| `86400`      | 24 hours  | Tests requiring extensive post-analysis                                              |
| `""` (empty) | Never     | Development or when using external cleanup                                           |

### TTL of 0

With `0`, Kubernetes deletes each job and its pods as soon as the job finishes. The operator still records whether the test succeeded: the notification about a deleted job carries its final state.

Know the limits before you use it:

- Pod logs are gone by the time you look for them.
- The operator reads the exit code and the termination message of Locust from the pod. If the pod disappears while the operator is not running, the test only has the message `Test failed` or `Test completed successfully`, and a test with [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) fails, because its results are unknown.
- If a worker crashes, its pods are gone before the operator can say why. The test fails, and the message only says that `Job "my-test-worker" failed and was then deleted`, plus what the job itself reported.
- If the operator is not running at the moment a job is deleted, for example during an upgrade, it cannot know the result. It does not run the test again. The test becomes `Failed` with the reason `ResultUnknown`. The same can happen with any short TTL. A TTL that is longer than an operator restart avoids it.

## Disable TTL

Leave the value empty, which is the default:

```yaml
# values.yaml
locustPods:
  ttlSecondsAfterFinished: ""
```

Jobs and pods then stay until you delete the test:

```bash
kubectl delete locusttest my-test
```

## Verify TTL configuration

```bash
kubectl get job my-test-master -o yaml | grep ttlSecondsAfterFinished
```

## Backward compatibility

The chart still reads the old path `config.loadGenerationJobs.ttlSecondsAfterFinished`. Move the value to `locustPods.ttlSecondsAfterFinished` and delete the old one. See [Backward Compatibility](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#backward-compatibility) for which one wins if both are set.
