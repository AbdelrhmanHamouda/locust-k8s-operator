# Monitor test status and health

The operator reports the state of a test in the `.status` of the LocustTest: a phase, conditions, the number of workers, start and completion time, and for tests with [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) the results. The [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields) lists all fields, phases and conditions.

## Watch test progress

```bash
kubectl get locusttest my-test -w
```

```text
NAME      PHASE      WORKERS   CONNECTED   AGE
my-test   Pending    5                     2s
my-test   Running    5                     5s
my-test   Running    5         3           12s
my-test   Running    5         5           18s
my-test   Succeeded  5         5           5m32s
```

`CONNECTED` counts the worker pods that became ready, and is empty while there are none. The operator cannot see whether a worker has connected to the Locust master.

A test goes from `Pending` to `Running`, and ends as `Succeeded` or `Failed`. See [Phase Lifecycle](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#phase-lifecycle) for what each phase means.

`Failed` does not stop the load

Jobs that already exist stay, so that you can read the logs of their pods. The pods may keep running, and could even start their load later. Delete the LocustTest to stop them. See [Failed does not stop the load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#failed-does-not-stop-the-load).

Grace period

The operator waits up to 2 minutes after pod creation before it reports pod failures, so that image pulls and startup cause no false alarms. It reports them earlier if the test ends or a worker fails.

## Check status conditions

Conditions say more than the phase, and why something went wrong:

| Condition          | What it says                                                                             |
| ------------------ | ---------------------------------------------------------------------------------------- |
| `Ready`            | Whether the Service and the Jobs were created                                            |
| `WorkersConnected` | How many worker pods became ready                                                        |
| `PodsHealthy`      | Whether pods crash, can't be scheduled or can't pull their image                         |
| `TestCompleted`    | Whether the test has ended, and why                                                      |
| `JobsCreated`      | Which Jobs the operator has created                                                      |
| `SpecDrifted`      | Only there if somebody edited the spec after creation. The operator ignores such changes |

[Condition Types](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#condition-types) has all reasons and messages.

```bash
# All conditions
kubectl get locusttest my-test -o jsonpath='{.status.conditions}' | jq .

# One condition
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="PodsHealthy")]}'
```

## Detect pod failures

When `PodsHealthy=False`, the operator detected a problem with test pods.

**Failure message format:**

Messages follow the pattern: `{FailureType}: {N} pod(s) affected [{pod-names}]: {error-detail}`

The message names at most 5 pods, for example `[my-test-worker-abc12, ..., my-test-worker-xyz89 and 45 more]`. The error is that of the first one.

**Example failure messages:**

- `ImagePullError: 1 pod(s) affected [my-test-master-abc12]: Back-off pulling image "example/locust:typo": ErrImagePull: ...`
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
| Phase `Running` and `PodsHealthy=True`, but there are no pods | A quota on CPU, memory or pods, Pod Security or a `LimitRange` refuses the pods                         | Read the events of the Jobs: `kubectl describe job --show-events my-test-master my-test-worker`                                                    |
| `PodsHealthy=False` with `ImagePullError`                     | Wrong image name or missing imagePullSecret                                                             | Check image name in spec, verify secret exists                                                                                                     |
| `PodsHealthy=False` with `ConfigurationError`                 | Missing ConfigMap or Secret                                                                             | Verify referenced resources exist: `kubectl get configmap,secret`. Delete the LocustTest, create what is missing, then create the LocustTest again |
| `Ready=False` with `ThresholdsInvalid`                        | The test has `thresholds`, but the master has no `-f` argument                                          | Add `-f` to `master.command`, then delete the LocustTest and create it again                                                                       |
| Phase transitions to `Failed` immediately                     | Master pod crashed on startup                                                                           | Check master logs for Python errors in locustfile                                                                                                  |
| All worker pods are ready, but the load does not start        | Network policy or firewall between workers and master                                                   | Check the master logs, and that workers can reach the master service on port 5557                                                                  |

## CI/CD integration

Use `kubectl wait` to block until the test has ended:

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

[CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md) has a complete GitHub Actions workflow.

## Check worker progress

If `CONNECTED` stays low, or Locust keeps waiting for workers although all pods are ready:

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

See also [If some workers never join](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join).
