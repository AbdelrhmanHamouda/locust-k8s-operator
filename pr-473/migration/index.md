# Upgrade Notes

Newest first:

- [v2.3 → v2.4 (test lifecycle)](#v23-v24-test-lifecycle)
- [v2.2 → v2.2.2 (webhook default flip)](#v22-v222-webhook-default-flip): `ENABLE_WEBHOOKS` deprecation, `--enable-webhooks` flag, mandatory `--webhook-cert-path`
- [v1 → v2 (Java/Go rewrite)](#v1-v2-javago-rewrite): moving from the Java operator, and back

______________________________________________________________________

## v2.3 → v2.4 (test lifecycle)

Running tests carry on. Before you upgrade, check whether one of these applies to you:

- **You have tests that never started.** They can start after the upgrade. Delete those you no longer want.
- **You delete Jobs to restart a test.** This now fails the test. Delete the LocustTest and create it again.
- **You have your own Service or Job named `<test-name>-master`, or a Job named `<test-name>-worker`.** Rename it, or the test fails.
- **Your values file still has `config.*` keys.** They take effect again. [Check them](#new-helm-values).
- **Your TTL is `0`.** It now takes effect: Jobs and their logs are deleted as soon as they finish. See [TTL of 0](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/#ttl-of-0).
- **You set `k8s.clusterRole.enabled: false` and gave the operator a ClusterRole yourself.** It now only handles its own namespace. Set the value to `true`, or delete the tests in other namespaces first. Afterwards, [deleting them hangs](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#namespace-scoped-vs-cluster-scoped).
- **Your values file has keys that the chart doesn't know.** `helm upgrade` now refuses them. Correct or delete them.
- **You use `libConfigMapRef`, and your image or `env.configMapRefs` sets `PYTHONPATH`.** The operator now replaces it. [Set it in `env.variables`](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#testfilesconfig) instead.
- **A script reads messages in the status.** They have changed. Use the phase and the reasons.
- **You write to tests through `locust.io/v1`.** Wait until the rollout has finished. Until then, a write can erase the status, and a finished test can run again.
- **Tests with a short TTL are about to end.** Wait for them, or they can end as `Failed`.
- **You use OpenTelemetry.** `service.name` is now the name of the test instead of `locust`, and `service.namespace` its namespace. In Prometheus, `job` becomes `<namespace>/<service.name>`, also if you set `OTEL_SERVICE_NAME` yourself. Adjust your dashboards and alerts. If your image, a ConfigMap or a Secret sets `OTEL_SERVICE_NAME` or `OTEL_RESOURCE_ATTRIBUTES`, set it in [`extraEnvVars`](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#opentelemetryconfig) instead.

A test now also fails if a worker fails or its master pod is evicted. Everything that is new is in the [release notes](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases).

To go back to 2.3, first wait for tests with a short TTL, or their load can run again, and for tests whose workers [wait for the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master), or those workers never start. Then run `helm rollback` with the revision you had, which `helm history` lists. Other running tests carry on.

______________________________________________________________________

## v2.2 → v2.2.2 (webhook default flip)

A fresh install of 2.2.0 or 2.2.1 crashes with `open /tmp/k8s-webhook-server/serving-certs/tls.crt: no such file or directory` ([issue #317](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/317)). [Upgrade the chart](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#upgrading-the-chart) to fix it. If `helm upgrade --wait` times out because the old pod is not Ready, run `kubectl -n locust-system rollout restart deploy/locust-operator`.

With the chart there is nothing else to do. The following only matters if you run the binary directly or with your own Kustomize or Argo CD overlays:

- **`--enable-webhooks` replaces `ENABLE_WEBHOOKS`.** The environment variable is [deprecated](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#deprecated-environment-variables) but still works. An empty value is now ignored. Before, it turned the webhooks on. If you set both, the flag wins.
- **Webhooks are off by default.** Before, they were on if `ENABLE_WEBHOOKS` was not set. Pass `--enable-webhooks=true` to keep them.
- **`--webhook-cert-path` is mandatory with `--enable-webhooks=true`.** Without it, the operator exits at startup.
- **`--webhook-cert-wait-timeout` limits the wait for the certificate files.** The default is `2m`, then the operator exits with an error. Before, it waited without a limit. `0` still does that.

With the webhooks off, the operator accepts LocustTests that the admission webhook would refuse. See [Admission Webhook](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#admission-webhook-defense-in-depth) for what it checks and when to turn it on.

### Switching `webhook.enabled` from `true` to `false` (CRD downgrade)

Without the webhook, tests in the v1 format lose their commands, workers and ConfigMap. This applies to tests that are still **stored** as `v1`, and to v1 manifests that you apply later. So [convert your manifests](#step-3-migrate-crs-to-v2-format-recommended), and store the existing tests as v2.

**Before you set `webhook.enabled` to `false`:**

```bash
# 1. List the versions in which tests may be stored. If it's only "v2", you're done.
kubectl get crd locusttests.locust.io \
  -o jsonpath='{.status.storedVersions}'

# 2. Write every test back unchanged, which stores it as v2.
#    Don't add --force: it recreates the tests and runs the load again.
kubectl get locusttests.locust.io -A -o yaml \
  | kubectl replace -f -

# 3. Only if step 2 printed no error: remove "v1" from the list.
#    After a "Conflict", repeat step 2. Correct or delete tests that are refused.
kubectl patch crd locusttests.locust.io --subresource status --type=merge \
  -p '{"status":{"storedVersions":["v2"]}}'
```

With Helm 4, add `--server-side=false` to the `helm upgrade` that turns the webhook off. Without it, the upgrade can fail with `webhookClientConfig: Forbidden`.

______________________________________________________________________

## v1 → v2 (Java/Go rewrite)

Version 1 of the operator was written in Java. Version 2 is a rewrite in Go.

### Overview

#### What Changes for Users

- **API Version:** New `locust.io/v2` API with grouped configuration
- **Backward Compatibility:** v1 CRs continue to work via automatic conversion
- **New Features:** [OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md), [environment variables from Secrets and ConfigMaps](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md), [volume mounting](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md), [separate resources for master and workers](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)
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

If you have existing v1 `LocustTest` CRs, the conversion webhook is **required** for them to continue working after upgrading to v2. Without it, the API server still accepts them, but the operator doesn't see their commands and worker count. Such a test either doesn't start, or starts without your locustfile and without workers.

You **must**:

1. Install [cert-manager](https://cert-manager.io/docs/installation/) before upgrading
1. Enable the webhook in the values file that you upgrade with, see [step 1](#step-1-update-helm-chart)
1. [Verify the conversion](#verify-conversion) after the upgrade

If you only use v2 CRs (or are starting fresh), the webhook is optional.

Delete your LocustTests before you replace the 1.x operator

The 1.x operator didn't record which Jobs belong to which test, so the v2 operator treats every existing `LocustTest` as a new one:

- If a Job or the Service of the test still exists, the test becomes `Failed` with the reason `NameConflict` (from 2.4). A TTL removes only the Jobs, so the Service `<test-name>-master` is normally still there (dots in the test name become dashes). You have to delete the leftover Jobs and the Service yourself.
- If the Jobs and the Service are all gone, **the load test runs again**.

Wait until running tests have finished: `kubectl get pods` then shows their master pod as `1/2`, because only the metrics exporter still runs. The logs are deleted with the test, so save those you need. Take the backup above. Then, while the 1.x operator is still running so that it can clean up, delete the tests with `kubectl delete locusttests --all -n <namespace>`. Create the ones you need again after the upgrade.

If you have already replaced the operator, the old tests still carry the 1.x finalizer, and deleting them hangs. Remove it with `kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'` after you have deleted the test. The conversion webhook has to be enabled for this.

______________________________________________________________________

### Step 1: Update Helm Chart

#### Upgrade Command

Copy `values-backup.yaml` to `values.yaml`. If it only contains `null`, empty the copy. If it sets `image.tag`, remove that, or the new chart runs the old image. To keep v1 manifests working, add:

```yaml
webhook:
  enabled: true
```

Use this file for every later upgrade as well. An upgrade with a values file that lacks the setting turns the webhook off, and v1 manifests [stop working](#switching-webhookenabled-from-true-to-false-crd-downgrade).

```bash
# This must not list any tests, see "Before You Begin"
kubectl get locusttests -A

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

# Upgrade to the latest release
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

The 1.x chart installed the CRD outside the Helm release. Without the first two commands the upgrade stops with `invalid ownership metadata`. Use the name and namespace of your own release. The `keep` annotation stops a later `helm rollback` to 1.x from deleting the CRD, and with it every LocustTest in the cluster. `helm uninstall` still deletes both.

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

Read the command of a test that you created through v1:

```bash
kubectl get locusttests.v2.locust.io <name> -o jsonpath='{.spec.master.command}'
```

This prints the `masterCommandSeed` of your v1 manifest. If it prints nothing, see [Conversion Webhook Not Working](#conversion-webhook-not-working). The deprecation warning of `kubectl` doesn't show whether the webhook works.

______________________________________________________________________

### Step 3: Migrate CRs to v2 Format (Recommended)

While v1 CRs continue to work, migrating to v2 format is recommended to access new features.

Delete the old test before you apply the new file under the same name. Changes to an existing test [are ignored](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#immutable-tests).

#### Field Mapping Reference

| v1 Field                | v2 Field                                           | Notes                                                                                                                                                              |
| ----------------------- | -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `masterCommandSeed`     | `master.command`                                   | Direct mapping                                                                                                                                                     |
| `workerCommandSeed`     | `worker.command`                                   | Direct mapping                                                                                                                                                     |
| `workerReplicas`        | `worker.replicas`                                  | Direct mapping                                                                                                                                                     |
| `image`                 | `image`                                            | No change                                                                                                                                                          |
| `imagePullPolicy`       | `imagePullPolicy`                                  | No change                                                                                                                                                          |
| `imagePullSecrets`      | `imagePullSecrets`                                 | No change                                                                                                                                                          |
| `configMap`             | `testFiles.configMapRef`                           | Grouped under testFiles                                                                                                                                            |
| `libConfigMap`          | `testFiles.libConfigMapRef`                        | Grouped under testFiles                                                                                                                                            |
| `labels.master`         | `master.labels`                                    | Grouped under master                                                                                                                                               |
| `labels.worker`         | `worker.labels`                                    | Grouped under worker                                                                                                                                               |
| `annotations.master`    | `master.annotations`                               | Grouped under master                                                                                                                                               |
| `annotations.worker`    | `worker.annotations`                               | Grouped under worker                                                                                                                                               |
| `affinity.nodeAffinity` | `scheduling.affinity`                              | Uses native K8s Affinity ⚠️[1](#fn:1). See the [example](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) |
| `tolerations`           | `scheduling.tolerations`                           | Uses native K8s Tolerations. v1 has no `tolerationSeconds`                                                                                                         |
| N/A                     | `master.resources`                                 | New: Separate resource specs for master                                                                                                                            |
| N/A                     | `worker.resources`                                 | New: Separate resource specs for worker                                                                                                                            |
| N/A                     | `master.extraArgs`                                 | New: Additional CLI arguments for master                                                                                                                           |
| N/A                     | `worker.extraArgs`                                 | New: Additional CLI arguments for worker                                                                                                                           |
| N/A                     | `worker.startup`                                   | New: When the workers start                                                                                                                                        |
| N/A                     | `master.autostart`                                 | Auto-added during conversion (default: true)                                                                                                                       |
| N/A                     | `master.autoquit`                                  | Auto-added during conversion (enabled: true, timeout: 60s)                                                                                                         |
| N/A                     | `testFiles.srcMountPath`, `testFiles.libMountPath` | New: Mount paths of the test files and libraries                                                                                                                   |
| N/A                     | `scheduling.nodeSelector`                          | New: Node selector                                                                                                                                                 |
| N/A                     | `scheduling.runtimeClassName`                      | New: Runtime class of the pods                                                                                                                                     |
| N/A                     | `env`                                              | New: Environment variables from ConfigMaps and Secrets, and files from Secrets                                                                                     |
| N/A                     | `volumes`, `volumeMounts`                          | New: Additional volumes                                                                                                                                            |
| N/A                     | `security`                                         | New: Security contexts of the pods and the Locust container                                                                                                        |
| N/A                     | `observability`                                    | New: OpenTelemetry                                                                                                                                                 |
| N/A                     | `thresholds`                                       | New: Limits for the results of the test                                                                                                                            |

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

A write through v1 deletes every field that v1 doesn't have (`N/A` in the [field mapping](#field-mapping-reference)). Back up your v2 manifests before you write through v1 or roll back to 1.x.

______________________________________________________________________

### What to Tell Your Teams

- Your old files still work until version 3 of the operator. New ones should use `locust.io/v2`.
- `kubectl get locusttests` now shows whether a test is `Running`, `Succeeded` or `Failed`. Failed requests also make it `Failed`, unless you [set thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md).
- As before, applying a changed file over an existing test does nothing. Delete the test first.
- Test names no longer need a dot.

______________________________________________________________________

### Troubleshooting

#### Common Issues

##### Conversion Webhook Not Working

**Symptom:** One of these:

- [The command of a v1 test is empty](#verify-conversion): the webhook is off.
- `conversion webhook for locust.io/... failed`: the API server can't reach the webhook or doesn't trust its certificate.

**Solution:** Check that cert-manager runs with `kubectl get pods -n cert-manager`. Then [turn the webhook on in your values file](#upgrade-command) and run the `helm upgrade` from there again.

If the command of a test is still empty after that, create the test again from your manifest. This runs the load again.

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
kubectl auth can-i update locusttests --subresource=status -n locust-system --as=system:serviceaccount:locust-system:locust-operator
```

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
- The Secret `locust-operator-webhook-certs` and cert-manager stay. Delete them if nothing else needs them.
- 1.x only accepts test names with a dot, such as `team.test`. Rename the others in the export.

______________________________________________________________________

1. **Affinity Conversion Note**: When converting v2 → v1, complex affinity rules may be simplified. Only `NodeSelectorOpIn` operators are preserved, and only the first value from multi-value expressions is kept. Pod affinity/anti-affinity and preferred scheduling rules are not preserved in v1. [↩](#fnref:1 "Jump back to footnote 1 in the text")
