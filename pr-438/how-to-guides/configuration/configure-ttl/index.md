# Configure automatic cleanup with TTL

Automatically clean up finished master and worker jobs and their pods after tests complete using Kubernetes TTL (time-to-live).

## Prerequisites

- Kubernetes 1.29+ (operator minimum; the TTL controller itself is GA since Kubernetes 1.23)
- Locust Kubernetes Operator installed

## What gets cleaned up

When TTL is configured:

- ✓ **Cleaned up:** Master and worker Jobs and their Pods
- ✗ **Kept:** LocustTest CR, ConfigMaps, Secrets, Services

This allows you to review test results (via `kubectl get locusttest`) while automatically removing resource-consuming pods.

## Set TTL via Helm values

Configure TTL for all tests during operator installation:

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

All LocustTest resources will inherit this TTL value.

## Set TTL via CLI

Override TTL at installation time:

```bash
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --set locustPods.ttlSecondsAfterFinished=7200  # 2 hours
```

## Common TTL values

| Value        | Duration  | Use case                                                             |
| ------------ | --------- | -------------------------------------------------------------------- |
| `0`          | Immediate | When you only need the phase of the test. [Logs are lost](#ttl-of-0) |
| `300`        | 5 minutes | Quick tests where results are exported immediately                   |
| `3600`       | 1 hour    | Standard tests with manual result review                             |
| `7200`       | 2 hours   | Long tests with delayed result analysis                              |
| `86400`      | 24 hours  | Tests requiring extensive post-analysis                              |
| `""` (empty) | Never     | Development or when using external cleanup                           |

### TTL of 0

With `0`, Kubernetes deletes each job and its pods as soon as the job finishes. The operator still records whether the test succeeded: the notification about a deleted job carries its final state.

Know the limits before you use it:

- Pod logs are gone by the time you look for them.
- The operator reads the exit code and the termination message of Locust when the job finishes. If the pod is gone by then, the test only has the message `Test failed` or `Test completed successfully`, and a test with [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) fails, because its results are unknown.
- If a worker crashes, its pods are gone before the operator can say why. The test fails, and the message only says that `Job "my-test-worker" failed and was then deleted`, plus what the job itself reported.
- If the operator is not running at the moment a job is deleted, for example during an upgrade, it cannot know the result. It does not run the test again. The test becomes `Failed` with the reason `ResultUnknown`. The same can happen with any short TTL. A TTL that is longer than an operator restart avoids it.

## Disable TTL

To disable automatic cleanup:

```yaml
# values.yaml
locustPods:
  ttlSecondsAfterFinished: ""  # Empty string disables TTL
```

Or omit the field entirely:

```yaml
# values.yaml
locustPods:
  # ttlSecondsAfterFinished not set - no TTL
```

Without TTL, jobs and pods persist until manually deleted.

## Verify TTL configuration

Check that TTL is set on created jobs:

```bash
# Run a test
kubectl apply -f locusttest.yaml

# Check master job TTL
kubectl get job my-test-master -o yaml | grep ttlSecondsAfterFinished
```

Expected output:

```yaml
ttlSecondsAfterFinished: 3600
```

## Watch automatic cleanup

Monitor cleanup in action:

```bash
# List all jobs with timestamps
kubectl get jobs -o wide --watch

# After TTL expires, jobs transition to deleted
```

Verify cleanup occurred:

```bash
# Jobs should be gone after TTL
kubectl get jobs -l performance-test-name=my-test

# Pods should also be gone
kubectl get pods -l performance-test-name=my-test

# But CR still exists
kubectl get locusttest my-test
```

## Example: CI/CD with automatic cleanup

For CI/CD pipelines, use a short TTL to allow time for log collection:

```yaml
# values.yaml
locustPods:
  ttlSecondsAfterFinished: 60  # Clean up 60 seconds after completion
```

Avoid `ttlSecondsAfterFinished: 0` in CI/CD

Setting TTL to `0` creates a race condition: Kubernetes may delete the job and its pods before your pipeline can collect logs with `kubectl logs`. Use at least `60` seconds to give your pipeline time to retrieve results.

In your pipeline:

```bash
# Run the test
kubectl apply -f locusttest.yaml

# Wait until the test has passed or failed
kubectl wait --for=condition=TestCompleted \
  locusttest/ci-test --timeout=10m

# Collect results within the 60-second TTL window
kubectl logs job/ci-test-master > results.log

# Fail the pipeline unless the test passed
test "$(kubectl get locusttest ci-test -o jsonpath='{.status.phase}')" = "Succeeded"

# Jobs and pods will be cleaned up after the TTL expires
# CR persists for historical tracking
```

## Example: Development with manual cleanup

During development, disable TTL to inspect pods:

```yaml
# values.yaml
locustPods:
  ttlSecondsAfterFinished: ""  # Disable automatic cleanup
```

Clean up manually when done:

```bash
# Delete just the test
kubectl delete locusttest my-test

# Or delete all test resources
kubectl delete locusttest --all
```

## Backward compatibility

The Helm chart still reads the old configuration path:

```yaml
# Old path (deprecated)
config:
  loadGenerationJobs:
    ttlSecondsAfterFinished: 3600

# New path (recommended)
locustPods:
  ttlSecondsAfterFinished: 3600
```

If both are set, the new path wins. Move the value to the new path and delete the old one.

## How TTL works

Kubernetes TTL controller monitors finished jobs:

1. Test completes (phase: Succeeded or Failed)
1. Job transitions to finished state
1. TTL countdown starts
1. After TTL seconds, controller deletes job
1. Cascading deletion removes dependent pods

The phase of a finished test does not change when its jobs are deleted.

**Important:** TTL countdown starts when the job finishes, not when it starts.

## What's next

- **[Scale worker replicas](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md)** — Size tests appropriately to minimize wasted resources
- **[Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)** — Set resource limits to prevent cluster exhaustion
- **[Configure OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md)** — Export metrics before cleanup
