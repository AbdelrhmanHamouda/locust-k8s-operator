---
title: Clean up finished tests
description: Let Kubernetes delete the Jobs and pods of finished Locust tests after a set time (TTL), and know what is lost with a very short one.
---

# Clean up finished tests

By default, the Jobs and pods of a finished test stay until the LocustTest is deleted. With a TTL (time to live), Kubernetes deletes them some time after they have finished.

The LocustTest itself stays, and so do its Service and its ConfigMaps and Secrets. `kubectl get locusttest` still shows the result, because the phase of a finished test doesn't change when its Jobs are deleted. Only the logs are gone.

## Set the TTL { #set-ttl-via-helm-values }

The value is in seconds and applies to all tests:

```yaml title="values.yaml"
locustPods:
  ttlSecondsAfterFinished: 3600  # 1 hour
```

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

The countdown starts when a Job finishes, not when it starts. To check that the Jobs of a new test have the value:

```bash
kubectl get job checkout-master -o yaml | grep ttlSecondsAfterFinished
```

To keep Jobs and pods again, set `ttlSecondsAfterFinished: ""`, which is the default. They then stay until somebody deletes the test:

```bash
kubectl delete locusttest checkout
```

## Choose a value { #common-ttl-values }

| Value | Duration | Use case |
|-------|----------|----------|
| `0` | At once | Only the phase of the test is needed. [Logs are lost](#ttl-of-0) |
| `60` | 1 minute | The minimum for CI/CD, so that the pipeline can collect the logs with `kubectl logs` |
| `300` | 5 minutes | Quick tests whose results are exported at once |
| `3600` | 1 hour | Tests whose results somebody looks at |
| `7200` | 2 hours | Long tests whose results are looked at later |
| `86400` | 24 hours | Tests that need a thorough analysis |
| `""` | Never | Development, or if something else cleans up |

### TTL of 0

With `0`, Kubernetes deletes each Job and its pods as soon as the Job finishes. The operator still records whether the test succeeded, because the notification about a deleted Job carries its final state. This has limits:

- Pod logs are gone before anybody can read them.
- The operator reads the exit code and the termination message of Locust from the pod. If the pod disappears while the operator is not running, the test only has the message `Test failed` or `Test completed successfully`, and a test with [thresholds](set-thresholds.md) fails, because its results are unknown.
- If a worker crashes, its pods are gone before the operator can say why. The test fails, and the message only says that `Job "checkout-worker" failed and was then deleted`, plus what the Job itself reported.
- If the operator is not running at the moment a Job is deleted, for example during an upgrade, it cannot know the result. It does not run the test again. The test becomes `Failed` with the reason `ResultUnknown`.

The last one can happen with any short TTL. One that is longer than a restart of the operator avoids it.

## The old value path { #backward-compatibility }

The chart still reads `config.loadGenerationJobs.ttlSecondsAfterFinished`. Move the value to `locustPods.ttlSecondsAfterFinished` and delete the old one. [Helm values](../../reference/helm-values.md#backward-compatibility) says which one wins if both are set.
