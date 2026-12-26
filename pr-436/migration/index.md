# Upgrade Notes

Per-release upgrade and migration notes, newest first.

- [v2.3 → v2.4 (test lifecycle)](#v23-v24-test-lifecycle) — a deleted Job fails the test instead of running it again, new failure reasons, status in `locust.io/v1`, TTL of 0
- [v2.2 → v2.2.2 (webhook default flip)](#v22-v222-webhook-default-flip) — `ENABLE_WEBHOOKS` deprecation, `--enable-webhooks` flag, mandatory `--webhook-cert-path`
- [v1 → v2 (Java/Go rewrite)](#v1-v2-javago-rewrite) — full rewrite walkthrough, including the CRD storedVersions caveat for downgrades

______________________________________________________________________

## v2.3 → v2.4 (test lifecycle)

- **A deleted Job is no longer created again.** Before, the operator ran the load a second time. Now the test becomes `Failed` with the reason `JobDeleted`, or `ResultUnknown` if the operator doesn't know how the Job ended. If you deleted Jobs to restart a test, delete and recreate the LocustTest instead.
- **Writes through `locust.io/v1` keep the status.** Up to 2.3 any v1 write erased it, and a finished test could run again. `kubectl get -o yaml` of a v1 object now shows the status too. Don't write to tests through `locust.io/v1` until the rollout of the new version has finished, because until then such a write can still erase the status.
- **The phase only moves forward.** `Running` no longer switches back to `Pending`, and the operator emits a `TestStarted` event.
- **More tests fail early with a reason.** A resource with a field that the API server rejects (`ResourceInvalid`), or whose name belongs to something else (`NameConflict`), fails the test. Before, the test stayed `Pending`, or used the resources that were already there. If you have a Service named `<test-name>-master`, or a Job named `<test-name>-master` or `<test-name>-worker`, that the operator didn't create, recreate it under another name before you upgrade. See [When a Resource Cannot Be Created](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#when-a-resource-cannot-be-created).
- **Waiting tests say why they wait.** The `Ready` condition has the reason `ResourceForbidden` (a quota on Jobs or Services, permissions, an admission policy), `ResourceCreateFailed` (any other error) or `WaitingForDeletion` (resources of an earlier test with the same name). The operator keeps trying.
- **An edit while the Jobs are being created fails the test.** If the spec changes after the master Job was created but before the worker Job, the reason is `SpecChanged`. Delete the test and create it again. Later edits are still ignored.
- **A failed worker Job fails the test at once**, whether or not the Job still exists. Before, a worker that crashed in the first 2 minutes was only noticed after them, so a short test could still become `Succeeded`.
- **A Service that can't be recreated doesn't fail a running test.** `Ready` is `False` until it works.
- **The operator deletes a master Job that has no use.** This happens when the worker Job can never be created (`NameConflict`, `ResourceInvalid` or `SpecChanged`). In all other cases `Failed` doesn't stop the load, and you have to delete the LocustTest. See [Failed Does Not Stop the Load](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#failed-does-not-stop-the-load).
- **A numeric TTL of `0` takes effect.** The chart used to drop it. If `locustPods.ttlSecondsAfterFinished` or the old `config.loadGenerationJobs.ttlSecondsAfterFinished` is `0` in your values, Jobs and their logs are now deleted as soon as they finish. See [TTL of 0](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/#ttl-of-0).
- **`CONNECTED` counts ready workers.** Before, it counted worker pods that were pending or pulling an image, so `WorkersConnected` could be `True` before any worker ran. Now a pod has to become ready first, and the number does not go down when workers end. The message is `5/5 workers became ready` instead of `5/5 workers connected`. Names and reasons are the same. A test that is running during the upgrade keeps the number it had if that is higher.
- **The status says why a test ended.** The message of the `TestCompleted` condition was always `Test failed` when Locust or a pod failed. Now it has the exit code and the termination message, for example `Locust exited with code 1: p95 910 ms is above 800 ms`, or it names the failed pods (at most 5). If the worker Job has failed as well as the master, it names both. The `Ready` condition and the `TestFailed` event have the same text. If a script compares these messages, use the phase or the reasons instead. See [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/#step-5-add-rules-of-your-own) for how to write such a message.
- **An evicted master pod fails the test.** Before, a test could end as `Succeeded` with partial data if its master pod was evicted or preempted, or its node was drained, while Locust ran. Now it is `Failed` with the new reason `MasterDisrupted` if Kubernetes recorded in the pod why it ended. Without thresholds, a few cases can [still look like a pass](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/#good-to-know).
- **A hand-made ServiceMonitor can block the upgrade.** The docs of 2.3.1 had you create `locust-operator-metrics` yourself, and the chart can now create one with that name. Delete yours before you turn on `metrics.serviceMonitor`. See [ServiceMonitor](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#servicemonitor-prometheus-operator).
- **The new monitors don't find older tests.** Tests that 2.3.1 or older created lack the labels and the pod port name that the chart's monitors look for. See [Tests from before the upgrade](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#tests-from-before-the-upgrade).
- **Tests can have thresholds.** With the new field `thresholds`, a test fails if it is too slow or has too many errors, and its figures are in `status.results`. Tests without the field run as before. A test with thresholds but without `failureRatio` does not fail because of failed requests. The new reasons are `ThresholdsFailed`, `ThresholdsNotEvaluated` and `ThresholdsInvalid`. See [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md).
- **Workers can wait for the master.** With `worker.startup.policy: MasterReady`, the worker pods are created once the master accepts connections. The default is as before. The operator needs the additional permission to `patch` Jobs for this. The Helm chart grants it. If you manage the operator's role yourself, add it before you use `MasterReady`. See [Start workers after the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master).
- **`k8s.clusterRole.enabled: false` works.** In 2.0 to 2.3 the operator still watched all namespaces, which its Role does not allow, so it never started a test. Now it handles the tests in its own namespace, and only those, even if you gave it a ClusterRole yourself to get around this. In that case, set the value to `true` to keep all namespaces, or delete the tests in the other namespaces before the upgrade. Afterwards, [deleting them hangs](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#namespace-scoped-vs-cluster-scoped).

Tests that are running during the upgrade carry on. If a Job finishes and its TTL deletes it while the operator is being replaced, the test becomes `Failed` with the reason `ResultUnknown`. To avoid this, upgrade when no test with a short TTL is about to end.

______________________________________________________________________

## v2.2 → v2.2.2 (webhook default flip)

### Recovering from a crashlooping v2.2.0 / v2.2.1 install

If your operator pod is currently in `CrashLoopBackOff` with this error:

```text
ERROR setup problem running manager {"error": "open /tmp/k8s-webhook-server/serving-certs/tls.crt: no such file or directory"}
```

— this is [issue #317](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/317). A `helm upgrade` to v2.2.2 fixes it:

```bash
helm repo update
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --version 2.2.2 \
  --namespace locust-system \
  --reuse-values
```

If `helm upgrade --wait` times out because the old pod is not Ready, force a new ReplicaSet rollout: `kubectl -n locust-system rollout restart deploy/locust-operator`.

### Webhook configuration: env var → flag

The operator binary previously gated webhook registration on the `ENABLE_WEBHOOKS` environment variable, which the Helm chart set from `.Values.webhook.enabled`. As of v2.2.2 this is replaced by an explicit `--enable-webhooks` command-line flag. The chart's `deployment.yaml` now passes `--enable-webhooks={{ .Values.webhook.enabled }}` directly.

**For chart users**: no action required. `helm upgrade` rolls out the new flag automatically.

**For users running the binary directly or with custom Kustomize / ArgoCD overlays that set `ENABLE_WEBHOOKS`**: the env var still works as a deprecated alias, and the binary logs a deprecation warning each time it starts. Migrate to `--enable-webhooks=true|false`, because a future release will remove the env var. Empty values (`ENABLE_WEBHOOKS=""`) are now ignored — the prior `envVal != "false"` check would have silently enabled webhooks on a typo. Valid values are those accepted by Go's `strconv.ParseBool`: `1`/`t`/`T`/`TRUE`/`true`/`True` and the matching false forms. Anything else is logged and ignored.

When both are set, the explicit flag wins.

### Breaking: `--enable-webhooks` default is now `false`

The binary default flipped from on (the master `os.Getenv("ENABLE_WEBHOOKS") != "false"` check defaulted to enabled when the env var was unset) to off (the new flag default is `false`). The Helm chart was already explicit, so chart users see no behaviour change.

This affects you only if you run the binary **directly** (no chart) or via **kustomize without the webhook overlay** — your install loses admission webhooks unless you pass `--enable-webhooks=true` (or set the env var).

### Breaking: `--webhook-cert-path` is now mandatory when webhooks are on

If you pass `--enable-webhooks=true` (or `ENABLE_WEBHOOKS=true`) without `--webhook-cert-path`, the binary now exits at startup with:

```text
--webhook-cert-path is required when --enable-webhooks=true
```

Master silently fell back to controller-runtime's default temp dir, which is the regression vector behind issue #317. The chart already passes `--webhook-cert-path=/tmp/k8s-webhook-server/serving-certs` whenever `webhook.enabled=true`, so chart users are unaffected.

### Security posture: admission webhook is off by default

The v2 ValidatingWebhook enforces invariants the reconciler does **not** re-check. With `webhook.enabled=false` (the default), CR authors can submit resources that bypass those checks. See [Security → Admission Webhook](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#admission-webhook-defense-in-depth) for the invariants enforced and when to enable the webhook.

### New flag: `--webhook-cert-wait-timeout`

When webhooks are enabled, the operator polls for the cert files mounted by cert-manager. Previously this poll was unbounded — a misconfigured cert-manager would cause the operator to hang silently with no health probe registered yet. The new `--webhook-cert-wait-timeout` flag (default `2m`) bounds the wait and exits with a clear error message if certs never appear. Set to `0` to wait indefinitely (not recommended; a misconfigured cert path will hang the pod forever).

### Switching `webhook.enabled` from `true` to `false` (CRD downgrade)

The CRD's `spec.conversion` block is rendered only when `webhook.enabled=true`. If you upgrade an installation from `webhook.enabled=true` to `webhook.enabled=false`, Helm removes that block on the next upgrade. Any `LocustTest` objects whose **stored** apiVersion is still `v1` then become unreadable because the apiserver no longer has a conversion route to `v2`.

**Before flipping `webhook.enabled` to `false`:**

```bash
# 1. Inspect the CRD's storedVersions — these are the on-disk encodings the
#    apiserver still maintains. If "v1" is listed, real v1-encoded objects
#    exist in etcd and would become unreadable after the flip.
kubectl get crd locusttests.locust.io \
  -o jsonpath='{.status.storedVersions}'

# 2. If "v1" is in the output, force every existing object to be re-stored
#    at v2 by reading and re-applying it (apiserver writes back at the
#    storage version):
kubectl get locusttests.locust.io -A -o yaml \
  | kubectl replace --force -f -

# 3. Then drop "v1" from storedVersions (kubectl can't do this directly;
#    use a strategic-merge patch on /status):
kubectl patch crd locusttests.locust.io --subresource status --type=merge \
  -p '{"status":{"storedVersions":["v2"]}}'

# 4. Re-check storedVersions — should print ["v2"] only.
kubectl get crd locusttests.locust.io \
  -o jsonpath='{.status.storedVersions}'
```

Only after `storedVersions` contains `v2` alone is it safe to flip `webhook.enabled` to `false`.

______________________________________________________________________

## v1 → v2 (Java/Go rewrite)

This guide helps existing users of the Locust Kubernetes Operator upgrade from v1 to v2. The v2 release is a complete rewrite in Go, bringing significant performance improvements and new features.

### Overview

#### Why We Rewrote in Go

The v2 operator was rewritten from Java to Go for several key reasons:

| Aspect                  | Java (v1)         | Go (v2)                           |
| ----------------------- | ----------------- | --------------------------------- |
| **Memory footprint**    | ~256MB            | ~64MB                             |
| **Startup time**        | ~60 seconds       | \<1 second                        |
| **Framework**           | Java Operator SDK | Operator SDK / controller-runtime |
| **Ecosystem alignment** | Minority          | Majority of K8s operators         |

#### What Changes for Users

- **API Version:** New `locust.io/v2` API with grouped configuration
- **Backward Compatibility:** v1 CRs continue to work via automatic conversion
- **New Features:** OpenTelemetry, secret injection, volume mounting, separate resource specs
- **Helm Chart:** Updated values structure (the old `config.*` keys still work)

#### Compatibility Guarantees

- **v1 API:** Fully supported via conversion webhook (deprecated, will be removed in v3)
- **Existing manifests:** Work without modification
- **Existing LocustTests in the cluster:** Don't carry over. [Delete them before the upgrade](#before-you-begin), or they fail or run again
- **Helm Values:** Old `config.*` keys still work unless the new key is set (deprecated)

______________________________________________________________________

### Before You Begin

#### Prerequisites

- Kubernetes 1.29+
- Helm 3.x
- cert-manager v1.14+ (required for conversion webhook)

#### Backup Recommendations

Before upgrading, back up your existing resources:

```bash
# Export all LocustTest CRs, without the fields the cluster added
kubectl get locusttests -A -o json \
  | jq '.items[] |= (del(.status) | .metadata |= with_entries(select(.key | IN("name", "namespace", "labels", "annotations"))))' \
  > locusttests-backup.json

# Export operator Helm values
helm get values locust-operator -n <namespace> -o yaml > values-backup.yaml
```

After the upgrade, create your tests from your own manifests if you have them. The backup is for those you don't.

Don't restore a plain `kubectl get -o yaml` export

Such an export contains the finalizer of the 1.x operator, `locusttests.locust.io/finalizer`, in `metadata.finalizers`. The v2 operator never removes it, so a test restored with it hangs when you delete it. The `jq` filter above leaves it out. If you already have a plain export, remove `status` and everything under `metadata` except `name`, `namespace`, `labels` and `annotations`: `finalizers`, `ownerReferences`, `resourceVersion`, `uid`, `generation`, `creationTimestamp` and `managedFields`.

Critical: Webhook Required for v1 API Compatibility

If you have existing v1 `LocustTest` CRs, the conversion webhook is **required** for them to continue working after upgrading to v2. Without it, the API server still accepts them, but the operator doesn't see their commands and worker count. Such a test starts without your locustfile and without workers.

You **must**:

1. Install [cert-manager](https://cert-manager.io/docs/installation/) before upgrading
1. Enable the webhook during upgrade: `--set webhook.enabled=true`
1. Verify the webhook is running after upgrade

If you only use v2 CRs (or are starting fresh), the webhook is optional.

Delete your LocustTests before you replace the 1.x operator

The 1.x operator didn't record which Jobs belong to which test, so the v2 operator treats every existing `LocustTest` as a new one:

- If a Job or the Service of the test still exists, the test becomes `Failed` with the reason `NameConflict` (from 2.4). A TTL removes only the Jobs, so the Service `<test-name>-master` is normally still there (dots in the test name become dashes). You have to delete the leftover Jobs and the Service yourself.
- If the Jobs and the Service are all gone, **the load test runs again**.

Wait until running tests have finished and take the backup above. Then, while the 1.x operator is still running so that it can clean up, delete the tests with `kubectl delete locusttests --all -n <namespace>`. Create the ones you need again after the upgrade.

If you have already replaced the operator, the old tests still carry the 1.x finalizer, and deleting them hangs. Remove it with `kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'` after you have deleted the test. The conversion webhook has to be enabled for this.

______________________________________________________________________

### Step 1: Update Helm Chart

#### Upgrade Command

```bash
# Update Helm repository
helm repo update locust-k8s-operator

# Hand the CRD of the 1.x chart over to the Helm release (needed once)
kubectl label crd locusttests.locust.io app.kubernetes.io/managed-by=Helm
kubectl annotate crd locusttests.locust.io \
  meta.helm.sh/release-name=locust-operator \
  meta.helm.sh/release-namespace=locust-system \
  helm.sh/resource-policy=keep

# See which version you are about to install
helm search repo locust-k8s-operator/locust-k8s-operator

# Upgrade to the latest release (with webhook for v1 CR compatibility)
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values-backup.yaml \
  --set webhook.enabled=true

# If you don't need v1 API compatibility, you can omit --set webhook.enabled=true
```

The 1.x chart installed the CRD outside the Helm release. Without the first two commands the upgrade stops with `invalid ownership metadata`. Use the name and namespace of your own release. The `keep` annotation stops a later `helm rollback` to 1.x from deleting the CRD, and with it every LocustTest in the cluster. `helm uninstall` still deletes both.

If `values-backup.yaml` sets `image.tag`, remove it, or the new chart runs the old image.

Without `--version`, Helm installs the latest release. Add `--version <version>` to pin the one you have tested. Don't pick a version before 2.4.0 for this upgrade: those run the load again even if the old Service is still there.

CRD Upgrade

Once the release owns the CRD, `helm upgrade` upgrades it as well. The v2 CRD includes conversion webhook configuration when webhooks are enabled, allowing the API server to convert between v1 and v2 formats transparently.

#### New Helm Values

The v2 chart introduces a cleaner structure. Key changes:

| Old Path (v1)                                                  | New Path (v2)                        | Notes                          |
| -------------------------------------------------------------- | ------------------------------------ | ------------------------------ |
| `config.loadGenerationJobs.ttlSecondsAfterFinished`            | `locustPods.ttlSecondsAfterFinished` | Deprecated, still works        |
| `config.loadGenerationPods.resource.*`                         | `locustPods.resources.*`             | Deprecated, still works        |
| `config.loadGenerationPods.affinity.enableCrInjection`         | `locustPods.affinityInjection`       | Deprecated, still works        |
| `config.loadGenerationPods.taintTolerations.enableCrInjection` | `locustPods.tolerationsInjection`    | Deprecated, still works        |
| `config.loadGenerationPods.metricsExporter.*`                  | `locustPods.metricsExporter.*`       | Deprecated, still works        |
| `config.loadGenerationPods.kafka.*`                            | `kafka.*`                            | Deprecated, still works        |
| `micronaut.*`                                                  | N/A                                  | Removed (Java-specific)        |
| `appPort`                                                      | N/A                                  | Fixed at 8081                  |
| N/A                                                            | `webhook.enabled`                    | New: Enable conversion webhook |
| N/A                                                            | `leaderElection.enabled`             | New: Enable leader election    |

The [Helm guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#backward-compatibility) lists every old key with its replacement.

If you set both an old and a new key, the new key wins. The exception is a new key set to its default value: the chart can't tell that from one that is not set, so the old key still applies. Move each value to its new key and delete the old one. `helm install` and `helm upgrade` print a warning that lists the old keys you set, their replacements, and which old keys are ignored. An old key set to `null` or `""` counts as not set.

The v1 chart had no `kafka.enabled` switch. Setting `config.loadGenerationPods.kafka.bootstrapServers` or `config.loadGenerationPods.kafka.acl.enabled` turns the Kafka settings on.

Charts 2.0.0 to 2.3.1 ignored most of these keys

In those versions the chart defaults replaced the `config.*` values, except for `ttlSecondsAfterFinished`. If your values file still has `config.*` keys, check them before you upgrade: from chart 2.4.0 they take effect again wherever the new key has its default value.

#### Operator Resource Defaults

The Go operator controller requires significantly fewer resources than the Java version:

```yaml
resources:
  limits:
    memory: 256Mi
    cpu: 500m
  requests:
    memory: 64Mi
    cpu: 10m
```

______________________________________________________________________

### Step 2: Verify Existing CRs

Create the tests you need again, from your own manifests or with `kubectl create -f locusttests-backup.json`. Each one starts its load, so remove those you don't want to run from the backup first.

The conversion webhook automatically converts v1 CRs to v2 format when stored. Verify that they work:

```bash
# List all LocustTests
kubectl get locusttests -A

# Check a specific CR
kubectl describe locusttest <name>
```

#### Verify Conversion

You can read a v1 CR as v2 to verify conversion:

```bash
# Read as v2 (even if created as v1)
kubectl get locusttest <name> -o yaml | grep "apiVersion:"
# Should show: apiVersion: locust.io/v2
```

Deprecation Warning

When using the v1 API, you'll see a deprecation warning in kubectl output. This is expected and indicates the conversion webhook is working.

______________________________________________________________________

### Step 3: Migrate CRs to v2 Format (Recommended)

While v1 CRs continue to work, migrating to v2 format is recommended to access new features.

#### Field Mapping Reference

| v1 Field                | v2 Field                    | Notes                                                      |
| ----------------------- | --------------------------- | ---------------------------------------------------------- |
| `masterCommandSeed`     | `master.command`            | Direct mapping                                             |
| `workerCommandSeed`     | `worker.command`            | Direct mapping                                             |
| `workerReplicas`        | `worker.replicas`           | Direct mapping                                             |
| `image`                 | `image`                     | No change                                                  |
| `imagePullPolicy`       | `imagePullPolicy`           | No change                                                  |
| `imagePullSecrets`      | `imagePullSecrets`          | No change                                                  |
| `configMap`             | `testFiles.configMapRef`    | Grouped under testFiles                                    |
| `libConfigMap`          | `testFiles.libConfigMapRef` | Grouped under testFiles                                    |
| `labels.master`         | `master.labels`             | Grouped under master                                       |
| `labels.worker`         | `worker.labels`             | Grouped under worker                                       |
| `annotations.master`    | `master.annotations`        | Grouped under master                                       |
| `annotations.worker`    | `worker.annotations`        | Grouped under worker                                       |
| `affinity.nodeAffinity` | `scheduling.affinity`       | Uses native K8s Affinity ⚠️[1](#fn:1)                      |
| `tolerations`           | `scheduling.tolerations`    | Uses native K8s Tolerations                                |
| N/A                     | `master.resources`          | New: Separate resource specs for master                    |
| N/A                     | `worker.resources`          | New: Separate resource specs for worker                    |
| N/A                     | `master.extraArgs`          | New: Additional CLI arguments for master                   |
| N/A                     | `worker.extraArgs`          | New: Additional CLI arguments for worker                   |
| N/A                     | `master.autostart`          | Auto-added during conversion (default: true)               |
| N/A                     | `master.autoquit`           | Auto-added during conversion (enabled: true, timeout: 60s) |

#### Example Transformation

```yaml
apiVersion: locust.io/v1
kind: LocustTest
metadata:
  name: example-test
spec:
  image: locustio/locust:2.43.3
  masterCommandSeed: --locustfile /lotest/src/test.py --host https://example.com
  workerCommandSeed: --locustfile /lotest/src/test.py
  workerReplicas: 5
  configMap: test-scripts
  labels:
    master:
      team: platform
    worker:
      team: platform
```

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: example-test
spec:
  image: locustio/locust:2.43.3
  master:
    command: "--locustfile /lotest/src/test.py --host https://example.com"
    labels:
      team: platform
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
    labels:
      team: platform
  testFiles:
    configMapRef: test-scripts
```

#### Lossy Conversion Details

V2-Only Fields Not Preserved in V1

When reading v2 CRs as v1 (or during rollback to v1), the following v2-exclusive fields **will be lost**:

**Master/Worker Configuration:**

- `master.resources` - Separate resource specs for master pod
- `worker.resources` - Separate resource specs for worker pod
- `master.extraArgs` - Additional CLI arguments for master
- `worker.extraArgs` - Additional CLI arguments for worker
- `master.autostart` - Autostart configuration
- `master.autoquit` - Autoquit configuration
- `worker.startup` - When the workers start

**Test Files:**

- `testFiles.srcMountPath` - Custom mount path for test files
- `testFiles.libMountPath` - Custom mount path for library files

**Scheduling:**

- `scheduling.nodeSelector` - Node selector (v1 only supports nodeAffinity)
- Complex affinity rules (see warning above)

**Environment & Secrets:**

- `env.configMapRefs` - ConfigMap environment injection
- `env.secretRefs` - Secret environment injection
- `env.variables` - Individual environment variables
- `env.secretMounts` - Secret file mounts

**Volumes:**

- `volumes` - Volume definitions
- `volumeMounts` - Volume mounts with target selection

**Observability:**

- `observability.openTelemetry` - OpenTelemetry configuration

**Thresholds:**

- `thresholds` - Limits for the results of the test

**Recommendation**: Before rolling back from v2 to v1, backup your v2 CRs to preserve this configuration.

______________________________________________________________________

### Step 4: Leverage New Features

After migrating to v2, you can use new features:

#### OpenTelemetry Support

```yaml
spec:
  observability:
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"
      protocol: "grpc"
```

The Locust image needs the [OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites).

[Learn more about OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md)

#### Secret & ConfigMap Injection

```yaml
spec:
  env:
    secretRefs:
      - name: api-credentials
        prefix: "API_"
    configMapRefs:
      - name: app-config
    variables:
      - name: TARGET_HOST
        value: "https://api.example.com"
```

[Learn more about Environment Injection](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md)

#### Volume Mounting

```yaml
spec:
  volumes:
    - name: test-data
      persistentVolumeClaim:
        claimName: test-data-pvc
  volumeMounts:
    - name: test-data
      mountPath: /data
      target: both  # master, worker, or both
```

[Learn more about Volume Mounting](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md)

#### Separate Resource Specs

```yaml
spec:
  master:
    resources:
      requests:
        memory: "256Mi"
        cpu: "100m"
  worker:
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
```

[Learn more about Separate Resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md)

______________________________________________________________________

### Troubleshooting

#### Common Issues

##### Conversion Webhook Not Working

**Symptom:** v1 CRs fail with schema validation errors

**Solution:** Ensure cert-manager is installed and the webhook is enabled:

```bash
# Check cert-manager
kubectl get pods -n cert-manager

# Enable webhook in Helm
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values-backup.yaml \
  --set webhook.enabled=true
```

##### Resources Not Created

**Symptom:** LocustTest CR created but no Jobs/Services appear

**Solution:** Check operator logs:

```bash
kubectl logs -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
```

##### Status Not Updating

**Symptom:** LocustTest status remains empty

**Solution:** Verify RBAC permissions include `locusttests/status`:

```bash
kubectl auth can-i update locusttests/status --as=system:serviceaccount:locust-system:locust-operator
```

#### How to Get Help

- [GitHub Issues](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues)

______________________________________________________________________

### Rollback Procedure

To return to 1.x, remove the 2.x release and its CRD, then install the 1.x chart again.

`helm rollback` is not enough. It leaves the 2.x CRD behind, or deletes it if it doesn't have the `keep` annotation. Either way it doesn't install the 1.x CRD. You can't apply that one over the 2.x CRD, because Kubernetes refuses to remove the version `v2` while it is listed in `status.storedVersions`.

This deletes every LocustTest in the cluster

Deleting the CRD deletes all LocustTests in all namespaces, together with their Jobs, pods and logs. Running tests stop. Save the logs and results you need first.

```bash
# 1. Export the tests as v1, while the 2.x operator and its webhook still run
kubectl get locusttests.v1.locust.io -A -o json \
  | jq '.items[] |= (del(.status) | .metadata |= with_entries(select(.key | IN("name", "namespace", "labels", "annotations"))))' \
  > locusttests-v1.json

# 2. Delete the tests while the 2.x operator still runs, or the deletion hangs
kubectl delete locusttests --all --all-namespaces

# 3. Repeat this until it finds no Jobs
kubectl get jobs -A -l managed-by=locust-k8s-operator

# 4. Remove the 2.x release and its CRD. The second command waits until the CRD is gone
helm uninstall locust-operator -n locust-system
kubectl delete crd locusttests.locust.io --ignore-not-found

# 5. Install 1.x, which brings its own CRD
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --version 1.1.1 \
  --namespace locust-system \
  -f values-backup.yaml

# 6. Create the tests you need again. Each one starts its load
kubectl create -f locusttests-v1.json
```

- `values-backup.yaml` is the file from [before the upgrade](#backup-recommendations), with the values of the 1.x chart.
- Step 1 needs the conversion webhook. Without it, the export has no usable `spec`. Use your own v1 manifests instead. Check the file before you go on, because step 2 deletes the tests.
- The export doesn't contain the [fields that only v2 has](#lossy-conversion-details). Keep your v2 manifests if you want to upgrade again later.
- 1.x only accepts test names with a dot, such as `team.test`. Rename the others in the export.

______________________________________________________________________

1. **Affinity Conversion Note**: When converting v2 → v1, complex affinity rules may be simplified. Only `NodeSelectorOpIn` operators are preserved, and only the first value from multi-value expressions is kept. Pod affinity/anti-affinity and preferred scheduling rules are not preserved in v1. [↩](#fnref:1 "Jump back to footnote 1 in the text")
