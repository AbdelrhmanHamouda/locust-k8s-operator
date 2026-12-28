# Frequently Asked Questions

## Test Lifecycle

### Why can't I update a running test?

Tests are [immutable by design](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#immutable-tests), so that each run uses exactly the configuration it was created with. If you edit the `spec`, for example `worker.replicas`, the test carries on with its original configuration, and the operator sets a `SpecDrifted` condition. To apply a change, delete the test and create it again:

```bash
kubectl delete locusttest my-test
# Edit locusttest.yaml
kubectl apply -f locusttest.yaml
```

There is one exception. If you edit the spec after the operator has created the master Job but before the worker Job, the two would not match. The test then fails with the reason `SpecChanged`.

### How do I run the same test multiple times?

Delete the LocustTest and apply the same file again. To keep the earlier runs, give each one its own name instead, for example `my-test-01` and `my-test-02`.

If you changed the test script, [update its ConfigMap first](#i-changed-my-locustfile-but-the-test-runs-the-old-one).

### I changed my locustfile, but the test runs the old one

The pods read the script from the ConfigMap, not from your file. Update the ConfigMap, then delete the test and create it again:

```bash
kubectl create configmap my-test-scripts --from-file=test.py=./test.py \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl delete locusttest my-test
kubectl apply -f locusttest.yaml
```

Repeat `--from-file` for every file in the ConfigMap, also for those that you didn't change. Otherwise they are removed from it. The first time, `kubectl` can warn about a missing annotation, which is harmless. If a `kubectl port-forward` to the old test is open, start it again.

## Scaling

### What's the maximum number of workers?

The CRD enforces a maximum of **500 workers** per LocustTest. For larger tests:

- Run multiple LocustTest CRs against the same target (each test independently generates load)
- Use fewer workers with more users per worker (adjust `--users` and `--spawn-rate` in `master.command`)

### How do I size worker resources?

See the [table with values to start with](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/#resource-sizing-guidelines). Then check the actual usage with `kubectl top pods`. If a setting has no effect, look at the [order in which they apply](#what-resource-precedence-applies).

## Debugging

### My test is stuck in Pending phase

Check in this order:

1. **Check the Ready condition**: `kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="Ready")]}'`
   - `ResourceForbidden`: a quota on Jobs or Services, missing permissions or an admission policy refused a Job or the Service. The message says which. The operator keeps trying, so the test starts once the cause is gone.
   - `ResourceCreateFailed`: creating a Job or the Service failed for another reason, for example because an admission webhook is unreachable. The operator keeps trying here too.
   - `WaitingForDeletion`: resources of an earlier test with the same name are still being deleted. The test starts when they are gone.
   - `WaitingForMaster`: the test has the startup policy `MasterReady`, and the master does not accept connections yet. Check the master pod. See [Start workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).
1. **Check operator events**: `kubectl describe locusttest <test-name>`. Look for errors in the Events section
1. **Check the operator**: if the test has no status at all, the operator is not running or does not watch this namespace

Apart from that last case, a test whose pods cannot start is `Running`, not `Pending`. The operator has a 2-minute grace period before reporting pod failures, allowing time for image pulls and startup.

### My test is Running, but there are no pods

A quota on CPU, memory or the number of pods, Pod Security admission or a `LimitRange` refuses the pods, not the Jobs. The operator sees no unhealthy pod, so the test stays `Running` with `PodsHealthy=True`. The events of the Jobs show the reason:

```bash
kubectl describe job --show-events <test-name>-master <test-name>-worker
```

Kubernetes keeps trying, so the pods appear once there is room for them.

### Why was my test not restarted after its Job was deleted?

The operator starts the load of a test once. A second run against your target could surprise you, and its results would be mixed with those of the first. If a Job is deleted before it has finished, the test becomes `Failed` with the reason `JobDeleted`. If the operator does not know how the Job ended, for example because its TTL expired while the operator was down, the reason is `ResultUnknown`. To run the test again, delete the LocustTest and create it again.

### My test shows Failed phase

Check the failure reason:

1. **Check conditions**: `kubectl describe locusttest <test-name>`. The Status section shows why it failed
1. **Check master logs**: `kubectl logs <test-name>-master-<hash>`. Locust errors appear here
1. **Common causes**:
   - **Failed requests**: The message is `Locust exited with code 1`. By default, Locust does this if a single request failed. To set your own limits, see [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md)
   - **Thresholds**: The `TestCompleted` condition has the reason `ThresholdsFailed`, and its message says which limit was exceeded. Without `failureRatio`, failed requests alone do not fail a test with thresholds
   - **Locustfile syntax error**: Python errors in your test script
   - **Target host unreachable**: Network connectivity issues
   - **ConfigMap not found**: Missing test files
   - **Image pull failure**: Invalid image name or missing pull secrets
   - **Job deleted**: The `Ready` condition has the reason `JobDeleted`
   - **Name conflict**: The `Ready` condition has the reason `NameConflict`. Tests such as `a.b` and `a-b` use the same resource names

### Does a failed test stop sending load?

No. When a test becomes `Failed`, the operator leaves its Jobs in place so that you can read the logs. Their pods may keep running, and could even start their load later. Delete the LocustTest to stop them:

```bash
kubectl logs job/<test-name>-master > master.log  # if you need the logs
kubectl delete locusttest <test-name>
```

The exception is a test whose worker Job can never be created (`NameConflict`, `ResourceInvalid` or `SpecChanged`). The operator then deletes the waiting master Job itself.

### Workers show 0/N connected

The `connectedWorkers` field counts the worker pods that became ready. Pods need time to be scheduled and to pull images. The operator cannot see whether a ready worker has connected to the Locust master, but the master logs show it.

Check the workers:

1. **Verify worker pods are running**: `kubectl get pods -l performance-test-pod-name=<test-name>-worker`
1. **Verify master service exists**: `kubectl get svc <test-name>-master`
1. **Check the master logs**: `kubectl logs job/<test-name>-master`. Locust logs `reported as ready` for each worker that has connected. The workers log a successful connection only at debug level
1. **Verify network connectivity**: Workers connect to the master on port 5557

Workers typically connect within 30-60 seconds after pod startup.

Sometimes a worker connects between 30 seconds and more than 2 minutes late, because its first connection attempt got lost while the cluster was still setting up the master Service. This happens mostly when you delete a test and create it again with the same name. The test then starts by itself, unless `--expect-workers-max-wait` is shorter. To avoid this, [start the workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).

Locust does not start the load before all workers have connected. By default, it waits without a limit. See [If some workers never join](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join).

### How do I access the Locust web UI?

Port-forward to the master job:

```bash
kubectl port-forward job/<test-name>-master 8089:8089
```

Then visit <http://localhost:8089> in your browser.

Autostart Behavior

If `autostart: true` (default), the test starts automatically and the web UI shows the running test. Set `autostart: false` to [control the test from the web UI](#how-do-i-control-a-test-from-the-web-ui).

### How do I control a test from the web UI?

Set `master.autostart` to `false`. Locust then waits until you start the test in the web UI. It doesn't check that all workers have connected, so look at the number of workers in the web UI first.

Such a test doesn't end by itself. **Stop** in the web UI, or a run time that is over, only stops the load. The web UI can't quit Locust, and `master.autoquit` is ignored, because Locust only accepts it together with autostart. The LocustTest stays `Running` and its pods keep their resources until you do one of these:

- Delete the LocustTest. Its pods and their logs go with it, so download the report from the web UI first if you need it.

- Quit Locust on the master. The test then finishes like any other, and you can still read the logs:

  ```bash
  kubectl exec job/<test-name>-master -- sh -c 'kill 1'
  ```

  If the test has [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) or writes a report with `--html`, use `kill -INT 1`, because `kill 1` fails the first and skips the second. Locust can miss `kill -INT 1`, so repeat it if the test is still `Running` after a minute.

### ConfigMap not found error

Create ConfigMaps and Secrets **before** the LocustTest:

```bash
kubectl create configmap my-test-scripts --from-file=test.py=./test.py
kubectl apply -f locusttest.yaml
```

What happens if one is missing depends on how the test uses it:

- **Environment variables** (`env.configMapRefs`, `env.secretRefs`, `env.variables`): the pods cannot start. After the 2-minute grace period the test fails, and the `PodsHealthy` condition names the missing object. Delete the LocustTest, create the object, then create the LocustTest again. Don't create the object while the failed test still exists: its pods would start and send load, but the test stays `Failed`.
- **Mounted files** (`testFiles`, `env.secretMounts`, `volumes`): the pods wait in `ContainerCreating`, and the test stays `Running`. The operator does not report this. `kubectl describe pod` shows a `FailedMount` event. The pods start soon after you create the missing object.

## Migration

### Can I use v1 and v2 CRs at the same time?

Yes, with the conversion webhook enabled. It converts v1 CRs to v2. Since 2.4 you can also read the status of a test through v1. See [Migration Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) for conversion details.

### Do I need to recreate existing v1 tests?

You don't have to rewrite your v1 manifests. They still work, as long as the conversion webhook is enabled. New features (OpenTelemetry integration, environment variable injection, volume mounts) need the v2 API, so migrate the manifests when you need those or when convenient.

`LocustTest` objects that the 1.x operator created are different. Delete them before you upgrade the operator, and create the ones you need again afterwards. If you leave them, the new operator treats them as new tests. They then fail with `NameConflict`, or run the load again. See [Before You Begin](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#before-you-begin).

If you are upgrading from 2.x, you can keep your tests.

## Configuration

### How do I pass extra CLI arguments to Locust?

Use `master.extraArgs` and `worker.extraArgs` in the v2 API. They are appended after the command and the flags that the operator adds:

```yaml
spec:
  master:
    extraArgs:
      - "--loglevel"
      - "DEBUG"
```

Reserved Flags

The operator manages these flags automatically: `--master`, `--worker`, `--master-host`, `--master-port`, `--expect-workers`, `--autostart`, `--autoquit`, `--otel`, `--enable-rebalancing`, `--only-summary`. Do not set them manually.

`--expect-workers-max-wait` is not one of them. [Set it yourself](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join) if the master should give up when workers are missing.

### What resource precedence applies?

The first of these that is set wins:

1. `spec.master.resources` or `spec.worker.resources` of the LocustTest. They replace the Helm values completely
1. The Helm values `locustPods.masterResources` or `locustPods.workerResources`. Fields that they leave out come from the next level
1. The Helm value `locustPods.resources`

See [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) for examples.

## Observability

### Should I use OpenTelemetry or the metrics sidecar?

**Use the sidecar, which is the default.** It exports Locust's own statistics for Prometheus, such as the number of users and the failures. Its response time percentiles are always 0, so take those from Locust's own report or from OpenTelemetry. See [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#locust-test-metrics).

Use OpenTelemetry if you need traces of the requests that `HttpUser` makes, or [percentiles in Prometheus](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#percentiles). It needs a collector and another Locust image. See [Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) for the set-up.

## Operator Troubleshooting

### My operator is hanging waiting for cert files

If logs show:

```text
INFO setup Webhook certificate files not ready, polling
```

and they never become ready, the most likely causes are:

1. **cert-manager is not installed.** `webhook.enabled=true` requires cert-manager (or a manually pre-created Secret with `tls.crt` and `tls.key` keys, named `locust-operator-webhook-certs` unless you changed `fullnameOverride`).
1. **The Certificate resource is not Ready.** Check `kubectl describe certificate -A` and `kubectl -n cert-manager logs deploy/cert-manager`.
1. **`webhook.certManager.enabled=false`** but no Secret was pre-created.

The operator bounds this wait at 2 minutes via `--webhook-cert-wait-timeout` and then exits with an error. Set the flag to `0` to wait indefinitely (not recommended).

### How do I disable the admission webhook?

Set `webhook.enabled=false` in your Helm values (this is the default for fresh installs since v2.2.2). The operator runs without admission validation and without a cert-manager dependency. This turns off [validation](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#validation-webhooks) and the conversion between v1 and v2.

If the webhook was on, first [make sure that no LocustTest is still stored as v1](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#switching-webhookenabled-from-true-to-false-crd-downgrade). Such tests lose their commands, workers and ConfigMap.
