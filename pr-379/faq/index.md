# Frequently Asked Questions

This page answers the most common questions about operating the Locust Kubernetes Operator in production. For step-by-step tutorials, see [Getting Started](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md). For advanced configuration, see [How-To Guides](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/index.md).

## Test Lifecycle

### Why can't I update a running test?

Tests are **immutable by design**. Once a LocustTest CR is created, the operator ignores all changes to the `spec` field and sets a `SpecDrifted` condition to indicate drift was detected.

This ensures predictable behavior — each test run uses exactly the configuration it was created with, with no mid-flight configuration changes. See [How Does It Work - Immutable Tests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#immutable-tests) for the design rationale.

To change test parameters, use the delete-and-recreate pattern:

```bash
kubectl delete locusttest my-test
# Edit your YAML with desired changes
kubectl apply -f locusttest.yaml
```

### How do I change test parameters?

Delete the LocustTest CR, edit your YAML file with the desired changes, and recreate it:

```bash
kubectl delete locusttest my-test
# Edit locusttest.yaml (change image, replicas, commands, etc.)
kubectl apply -f locusttest.yaml
```

The operator will create new Jobs with the updated configuration. Previous test results remain in your monitoring system (if using OpenTelemetry or metrics export).

### What happens if I edit a LocustTest CR after creation?

The operator detects spec changes but **ignores** them. It sets a `SpecDrifted` condition on the CR to indicate the spec has been modified:

```bash
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="SpecDrifted")]}'
```

The test continues running with its original configuration. To apply changes, delete and recreate the CR.

There is one exception. If you edit the spec after the operator has created the master Job but before the worker Job, the two would not match. The test then fails with the reason `SpecChanged`, and you have to delete and recreate it.

### How do I run the same test multiple times?

Delete and recreate the CR with the same YAML:

```bash
kubectl delete locusttest my-test
kubectl apply -f locusttest.yaml  # Same file
```

Or use unique names with a suffix to keep test history:

```bash
kubectl apply -f locusttest-run-01.yaml
# Later...
kubectl apply -f locusttest-run-02.yaml
```

## Scaling

### Can I scale workers during a running test?

No, due to immutability. The worker replica count (`worker.replicas`) is set at test creation time and cannot be changed while the test runs.

To run with different worker counts:

```bash
kubectl delete locusttest my-test
# Edit YAML to update worker.replicas
kubectl apply -f locusttest.yaml
```

Note: Locust's web UI shows real-time user distribution across connected workers regardless of the replica count.

### What's the maximum number of workers?

The CRD enforces a maximum of **500 workers** per LocustTest. This limit prevents accidental resource exhaustion.

For larger scales:

- Run multiple LocustTest CRs against the same target (each test independently generates load)
- Use fewer workers with more users per worker (adjust `--users` and `--spawn-rate` in `master.command`)

### How do I size worker resources?

Resource requirements depend on test complexity:

| Test Type         | CPU per Worker | Memory per Worker | Notes                                  |
| ----------------- | -------------- | ----------------- | -------------------------------------- |
| Light HTTP tests  | 250m           | 128Mi             | Simple GET/POST requests               |
| Medium complexity | 500m           | 256Mi             | JSON parsing, simple logic             |
| Heavy tests       | 1000m          | 512Mi-1Gi         | Complex business logic, large payloads |

Start conservative and observe resource usage via `kubectl top pods`. See [Configure resource limits and requests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) for detailed sizing guidance.

Resource Precedence

The operator applies resources in order of specificity: (1) CR spec resources (highest), (2) Helm role-specific resources (`masterResources`/`workerResources`), (3) Helm unified resources (`locustPods.resources`).

## Debugging

### My test is stuck in Pending phase

Check in this order:

1. **Check the Ready condition**: `kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="Ready")]}'`
   - `ResourceForbidden`: a quota on Jobs or Services, missing permissions or an admission policy refused a Job or the Service. The message says which. The operator keeps trying, so the test starts once the cause is gone.
   - `ResourceCreateFailed`: creating a Job or the Service failed for another reason, for example because an admission webhook is unreachable. The operator keeps trying here too.
   - `WaitingForDeletion`: resources of an earlier test with the same name are still being deleted. The test starts when they are gone.
1. **Check operator events**: `kubectl describe locusttest <test-name>` — look for errors in the Events section
1. **Check the operator**: if the test has no status at all, the operator is not running or does not watch this namespace

A test whose pods cannot start is `Running`, not `Pending`. The operator has a 2-minute grace period before reporting pod failures, allowing time for image pulls and startup.

### My test is Running, but there are no pods

A quota on CPU, memory or the number of pods, Pod Security admission or a `LimitRange` refuses the pods, not the Jobs. The operator sees no unhealthy pod, so the test stays `Running` with `PodsHealthy=True`. The events of the Jobs show the reason:

```bash
kubectl describe job <test-name>-master <test-name>-worker
```

Kubernetes keeps trying, so the pods appear once there is room for them.

### Why was my test not restarted after its Job was deleted?

The operator starts the load of a test once. A second run against your target could surprise you, and its results would be mixed with those of the first. If a Job is deleted before it has finished, the test becomes `Failed` with the reason `JobDeleted`. If the operator does not know how the Job ended, for example because its TTL expired while the operator was down, the reason is `ResultUnknown`. To run the test again, delete the LocustTest and create it again.

### My test shows Failed phase

Check the failure reason:

1. **Check conditions**: `kubectl describe locusttest <test-name>` — the Status section shows why it failed
1. **Check master logs**: `kubectl logs <test-name>-master-<hash>` — Locust errors appear here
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
1. **Check worker logs**: `kubectl logs <test-name>-worker-<hash>` — workers should show "Connected to master"
1. **Verify network connectivity**: Workers connect to the master on port 5557

Workers typically connect within 30-60 seconds after pod startup.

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

- Quit Locust on the master with SIGINT, since a plain `kill 1` fails a test with [thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md). The test then finishes like any other, and you can still read the logs:

  ```bash
  kubectl exec job/<test-name>-master -- sh -c 'kill -INT 1'
  ```

### ConfigMap not found error

Create ConfigMaps and Secrets **before** the LocustTest:

```bash
kubectl create configmap my-test-scripts --from-file=test.py=./test.py
kubectl apply -f locusttest.yaml
```

What happens if one is missing depends on how the test uses it:

- **Environment variables** (`env.configMapRefs`, `env.secretRefs`, `env.variables`): the pods cannot start. After the 2-minute grace period the test fails, and the `PodsHealthy` condition names the missing object. Delete the LocustTest, create the object, then create the LocustTest again. Don't create the object while the failed test still exists: its pods would start and send load, but the test stays `Failed`.
- **Mounted files** (`testFiles`, `env.secretMounts`, `volumes`): the pods wait in `ContainerCreating`, and the test stays `Running`. The operator does not report this. `kubectl describe pod` shows a `FailedMount` event. The pods start soon after you create the missing object.

## Installation

### Can I install this operator alongside locustio/k8s-operator?

No, use only one of them per cluster. [locustio/k8s-operator](https://github.com/locustio/k8s-operator) is a separate, Python-based operator from the Locust team. Both projects register a CRD with the same name, `locusttests.locust.io` (group `locust.io`, kind `LocustTest`), and a cluster can only hold one CRD with a given name.

The schemas aren't compatible either. locustio/k8s-operator serves a single `locust.io/v1` version with fields such as `spec.workers`, `spec.args` and `spec.locustfile`. This operator stores `locust.io/v2` and also serves its own, different `v1`. What happens if you try depends on the order:

- **locustio/k8s-operator first**: Installing this chart fails, because Helm doesn't take over a CRD that belongs to something else.
- **This operator first**: The other chart installs without an error, because Helm skips a CRD from a chart's `crds/` directory if it already exists. Both operators then act on the same `LocustTest` objects.

To check which one a cluster already has:

```bash
kubectl get crd locusttests.locust.io -o jsonpath='{.spec.names.shortNames}'
# ["lotest"]      -> this operator, any release
# ["locust","lt"] -> locustio/k8s-operator
```

To switch from one to the other, remove the current operator in this order. It deletes every `LocustTest` in the cluster, so save what you need first.

1. Delete all tests while the current operator is still running. Both operators put a finalizer on their tests, and without the operator nothing removes it, so the deletion would hang:

   ```bash
   kubectl delete locusttests --all --all-namespaces
   ```

1. Uninstall the current operator with `helm uninstall`.

1. Check that the CRD is gone. Uninstalling this chart [also removes the CRD](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#uninstalling-the-chart). The CRD of locustio/k8s-operator, and that of 1.x releases of this operator, stays and you have to delete it yourself:

   ```bash
   kubectl delete crd locusttests.locust.io
   ```

[Compare alternatives](https://abdelrhmanhamouda.github.io/locust-k8s-operator/comparison/index.md) covers how the two operators differ.

## Migration

### Can I use v1 and v2 CRs at the same time?

Yes, with the conversion webhook enabled. The operator automatically converts v1 CRs to v2 internally, allowing both versions to coexist.

v1 manifests continue to work with their existing configuration. Since 2.4 you can also read the status of a test through v1. See [Migration Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) for conversion details.

### Do I need to recreate existing v1 tests?

You don't have to rewrite your v1 manifests. They still work, as long as the conversion webhook is enabled. New features (OpenTelemetry integration, environment variable injection, volume mounts) need the v2 API, so migrate the manifests when you need those or when convenient.

`LocustTest` objects that the 1.x operator created are different. Delete them before you upgrade the operator, and create the ones you need again afterwards. If you leave them, the new operator treats them as new tests. They then fail with `NameConflict`, or run the load again. See [Before You Begin](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#before-you-begin).

If you are upgrading from 2.x, you can keep your tests. See [Migration Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) for the conversion process.

## Configuration

### How do I pass extra CLI arguments to Locust?

Use `master.extraArgs` and `worker.extraArgs` in the v2 API. These are appended after the command seed and operator-managed flags:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
spec:
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
    extraArgs:
      - "--loglevel"
      - "DEBUG"
  worker:
    command: "--locustfile /lotest/src/test.py"
    extraArgs:
      - "--loglevel"
      - "DEBUG"
    replicas: 5
```

Reserved Flags

The operator manages these flags automatically: `--master`, `--worker`, `--master-host`, `--master-port`, `--expect-workers`, `--autostart`, `--autoquit`. Do not set them manually.

`--expect-workers-max-wait` is not one of them. [Set it yourself](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join) if the master should give up when workers are missing.

### What resource precedence applies?

The operator applies resources in this order (first non-empty value wins):

1. **CR spec resources** (highest precedence): Set in `LocustTest.spec.master.resources` or `LocustTest.spec.worker.resources`
1. **Helm role-specific resources**: Set in `values.yaml` as `locustPods.masterResources` or `locustPods.workerResources`
1. **Helm unified resources**: Set in `values.yaml` as `locustPods.resources`

This allows global defaults with role-specific overrides and per-test customization.

## Observability

### Should I use OpenTelemetry or the metrics sidecar?

**Use OpenTelemetry for new deployments.** It provides traces and metrics without requiring a sidecar container, reducing resource overhead.

The metrics sidecar is maintained for legacy compatibility. Use it only if:

- Your monitoring stack doesn't support OTLP
- You have existing dashboards built on the Prometheus metrics format

See [Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) for configuration details.

## Operator Troubleshooting

### Operator pod crashes with `tls.crt: no such file or directory`

This is [issue #317](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/317), fixed in chart v2.2.2. If you see:

```text
ERROR setup problem running manager {"error": "open /tmp/k8s-webhook-server/serving-certs/tls.crt: no such file or directory"}
```

— upgrade the chart:

```bash
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --version 2.2.2 --namespace locust-system --reuse-values
```

Root cause: master defaulted the admission webhook ON whenever the `ENABLE_WEBHOOKS` env var was unset, and the operator unconditionally constructed a webhook server that then tried to load TLS certs that the default install does not provision. The fix introduces an explicit `--enable-webhooks` flag (default `false`) and only constructs the webhook plumbing when it's on.

### My operator is hanging waiting for cert files

If logs show:

```text
INFO setup Webhook certificate files not ready, polling
```

— and they never become ready, the most likely causes are:

1. **cert-manager is not installed.** `webhook.enabled=true` requires cert-manager (or a manually pre-created `<release>-webhook-certs` Secret with `tls.crt` and `tls.key` keys).
1. **The Certificate resource is not Ready.** Check `kubectl describe certificate -A` and `kubectl -n cert-manager logs deploy/cert-manager`.
1. **`webhook.certManager.enabled=false`** but no Secret was pre-created.

The operator bounds this wait at 2 minutes via `--webhook-cert-wait-timeout` and exits with an actionable error rather than hanging silently. Set the flag to `0` to wait indefinitely (not recommended).

### How do I disable the admission webhook?

Set `webhook.enabled=false` in your Helm values (this is the default for fresh installs since v2.2.2). The operator runs without admission validation and without a cert-manager dependency. Note: this disables both the v2 ValidatingWebhook (schema-checks LocustTest CRs) and the v1→v2 ConversionWebhook.

If you have any v1-encoded LocustTest objects in etcd, **read the [migration guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/#switching-webhookenabled-from-true-to-false-crd-downgrade) before flipping** — those objects become unreadable when the conversion route is removed, so migrate the data first.

### How do I monitor test progress programmatically?

Use the LocustTest status conditions for automation:

```bash
# Check if test is ready
kubectl get locusttest my-test -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}'

# Get current phase
kubectl get locusttest my-test -o jsonpath='{.status.phase}'

# Get the number of workers that became ready
kubectl get locusttest my-test -o jsonpath='{.status.connectedWorkers}/{.status.expectedWorkers}'
```

See [API Reference - Status Fields](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields) for all available status information.
