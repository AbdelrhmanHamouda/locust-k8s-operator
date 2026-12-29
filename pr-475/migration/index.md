# Upgrade notes

Read the notes of every version between the installed one and the new one, then [upgrade the chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#upgrading-the-chart>), or [the bundle](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/index.md#upgrade>) if the operator was installed with OLM.

- [v2.3 → v2.4](<#v23-v24-test-lifecycle>): a deleted Job now fails its test, and old Helm values take effect again
- [v2.2 → v2.2.2](<#v22-v222-webhook-default-flip>): the webhooks are off by default
- [v1 → v2](<#v1-v2-javago-rewrite>): from the 1.x operator, written in Java, to the rewrite in Go, and back

## v2.3 → v2.4 (test lifecycle)

The operator now records which Jobs it has created for a test, and never starts the load of a test twice. Running tests carry on during the upgrade. A test now also fails if a worker fails or its master pod is evicted. The [release notes](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases>) have everything that is new.

### Before the upgrade

Check the tests in the cluster:

- **Tests that never started** can start after the upgrade. Delete those that aren't wanted any more.
- **Tests with a short TTL that are about to end** can end as `Failed`. Wait for them.
- **A Service or Job that somebody else created** with the name `<test-name>-master`, or a Job with the name `<test-name>-worker`, makes the test fail. Rename it.

Check the values file:

- **`config.*` values** take effect again. Charts 2.0.0 to 2.3.1 [ignored most of them](<#new-helm-values>).
- **Values that the chart doesn't know** make `helm upgrade` fail. Correct or delete them.
- **A TTL of `0`** now takes effect. Jobs and their logs are deleted as soon as they finish. See [TTL of 0](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md#ttl-of-0>).
- **`k8s.clusterRole.enabled: false` together with a ClusterRole that was granted by hand**: the operator now only handles its own namespace. Set the value to `true`, or delete the tests in other namespaces first, because [deleting them hangs](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#namespace-scoped-vs-cluster-scoped>) afterwards.

One object can stop the upgrade. The docs of 2.3.1 said to create a ServiceMonitor named `locust-operator-metrics`, and the chart now creates one with the same name if `metrics.serviceMonitor.enabled` is `true`. In the same namespace, Helm then stops with `invalid ownership metadata`. In another one, the operator can be scraped twice. Delete the old one first:

```bash
kubectl delete servicemonitor locust-operator-metrics -n <namespace>
```

### After the upgrade

Read this list before the upgrade too, because these changes apply to every test that is created afterwards.

- **Restarting a test by deleting its Jobs** no longer works, because it fails the test. Delete the LocustTest and create it again.
- **Writing through `locust.io/v1`** has to wait until the rollout has finished. Until then, a write can erase the status, and a finished test can run again.
- **Scripts that read messages in the status** have to change, because the messages have. Use the phase and the [reasons](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>).
- **`libConfigMapRef` with a `PYTHONPATH` from the image or from `env.configMapRefs`**: the operator now replaces that `PYTHONPATH`. [Set it in `env.variables`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.testFiles.libConfigMapRef>) instead.
- **OpenTelemetry**: `service.name` is now the name of the test instead of `locust`, and `service.namespace` is its namespace. In Prometheus, `job` becomes `<namespace>/<service.name>`, also if `OTEL_SERVICE_NAME` is set by hand. Adjust dashboards and alerts. If the image, a ConfigMap or a Secret sets `OTEL_SERVICE_NAME` or `OTEL_RESOURCE_ATTRIBUTES`, set it in [`extraEnvVars`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.observability.openTelemetry.extraEnvVars>) instead.
- **The new monitors of the chart** don't find tests that already existed. See [Tests from before the upgrade](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#tests-from-before-the-upgrade>).

### Go back to 2.3

First wait for two kinds of tests: those with a short TTL, because their load can run again, and those whose workers [wait for the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>), because the workers would never start. Other running tests carry on. Then find the revision to return to:

```bash
helm history locust-operator --namespace locust-system
helm rollback locust-operator <revision> --namespace locust-system
```

## v2.2 → v2.2.2 (webhook default flip)

A fresh install of 2.2.0 or 2.2.1 crashes with `open /tmp/k8s-webhook-server/serving-certs/tls.crt: no such file or directory` ([issue \#317](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/317>)). [Upgrade the chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#upgrading-the-chart>) to fix it. If `helm upgrade --wait` times out because the old pod isn't ready, restart the Deployment:

```bash
kubectl -n locust-system rollout restart deploy/locust-operator
```

With the chart there is nothing else to do. Installations that run the binary directly, or with an overlay of Kustomize or Argo CD, have to check these changes:

- **`--enable-webhooks` replaces `ENABLE_WEBHOOKS`.** The environment variable is [deprecated](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#deprecated-environment-variables>) but still works. An empty value is now ignored. Before, it turned the webhooks on. If both are set, the flag wins.
- **Webhooks are off by default.** Before, they were on if `ENABLE_WEBHOOKS` wasn't set. Pass `--enable-webhooks=true` to keep them.
- **`--webhook-cert-path` is mandatory with `--enable-webhooks=true`.** Without it, the operator exits at startup.
- **`--webhook-cert-wait-timeout` limits the wait for the certificate files.** The default is `2m`, then the operator exits with an error. Before, it waited without a limit. `0` still does that.

With the webhooks off, the operator accepts LocustTests that the [admission webhook](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#admission-webhook-defense-in-depth>) would refuse.

### Switching `webhook.enabled` from `true` to `false` (CRD downgrade)

Without the webhook, tests in the v1 format lose their commands, workers and ConfigMap. This applies to tests that are still **stored** as `v1`, and to v1 manifests that are applied later. So [convert the manifests](<#step-3-migrate-crs-to-v2-format-recommended>), and store the existing tests as v2.

Do this before setting `webhook.enabled` to `false`:

```bash
# 1. List the versions in which tests may be stored. If it is only "v2", stop here.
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

## v1 → v2 (Java/Go rewrite)

Version 1 of the operator was written in Java, version 2 is a rewrite in Go. The order of the steps matters, because existing tests don't carry over. Read this section to the end before starting.

What carries over, and what doesn't:

- **Manifests** in `locust.io/v1` work without changes, as long as the conversion webhook is on. v1 is deprecated and will be removed in version 3.
- **LocustTests in the cluster** have to be deleted before the upgrade. They fail or run again otherwise.
- **Helm values** below `config.*` still work but are deprecated.
- **Alerts** that name the Deployment of the operator need a change. It is called `locust-operator` now and runs two pods.
- **New in `locust.io/v2`** are [OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>), [environment variables from Secrets and ConfigMaps](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md>), [volumes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md>), and [separate resources for the master and the workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md>).

### Before You Begin

#### Prerequisites

- Kubernetes 1.29 or newer
- Helm 3
- `jq`, for the backup
- [cert-manager](<https://cert-manager.io/docs/installation/>) 1.14 or newer, for the conversion webhook. Install it before the upgrade.

The webhook is required to keep using v1 manifests. Without it, the API server still accepts them, but the operator doesn't see their commands and their number of workers. Such a test either doesn't start, or starts without its locustfile and without workers. The webhook is optional if all manifests are converted to v2 before they are applied again.

#### Backup Recommendations

Save the tests and the Helm values. Replace `<namespace>` with the namespace of the operator:

```bash
# Export all LocustTest CRs, without the fields the cluster added
kubectl get locusttests -A -o json \
  | jq '.items[] |= (del(.status) | .metadata |= with_entries(select(.key | IN("name", "namespace", "labels", "annotations"))))' \
  > locusttests-backup.json

# Export operator Helm values
helm get values locust-operator -n <namespace> -o yaml > values-backup.yaml
```

After the upgrade, create the tests from their own manifests where these exist. The backup is for the others.

> [!WARNING]
>
> **Don't restore a plain `kubectl get -o yaml` export**
>
> It contains the finalizer of the 1.x operator, which version 2 never removes, so a test restored from it hangs when it is deleted.

The `jq` filter above leaves the finalizer out. If only a plain export exists, remove `status` and everything under `metadata` except `name`, `namespace`, `labels` and `annotations`: `finalizers`, `ownerReferences`, `resourceVersion`, `uid`, `generation`, `creationTimestamp` and `managedFields`.

#### Delete the tests

The 1.x operator didn't record which Jobs belong to which test, so the operator of version 2 treats every existing LocustTest as a new one. Delete all of them while the 1.x operator is still running, because it has to clean up:

1. Wait until running tests have finished. `kubectl get pods` then shows their master pod as `1/2`, because only the metrics exporter still runs.
2. Save the logs that are still needed. They are deleted with the test.
3. Delete the tests in all namespaces, after the backup above:

   ```bash
   kubectl delete locusttests --all --all-namespaces
   ```
4. Check that no Job and no Service of a test is left, and delete those that are.

If a test is still there when the operator is replaced, one of two things happens:

- If a Job or the Service of the test still exists, the test becomes `Failed` with the reason `NameConflict` (from 2.4). A TTL removes only the Jobs, so the Service `<test-name>-master` is normally still there. Dots in the test name become dashes. Delete the leftover Jobs and the Service by hand.
- If the Jobs and the Service are all gone, **the load test runs again**.

Such tests also still carry the finalizer `locusttests.locust.io/finalizer`, so deleting them hangs. Turn on the conversion webhook, delete the test with `--wait=false`, then remove the finalizer:

```bash
kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'
```

### Step 1: Update Helm Chart

#### Upgrade Command

Copy `values-backup.yaml` to `values.yaml`. If it only contains `null`, empty the copy. If it sets `image.tag`, remove that, or the new chart runs the old image. To keep v1 manifests working, add:

```yaml
webhook:
  enabled: true
```

Use this file for every later upgrade as well. An upgrade with a values file that lacks the setting turns the webhook off, and v1 manifests [stop working](<#switching-webhookenabled-from-true-to-false-crd-downgrade>).

Then run these commands. Replace `<namespace>` with the namespace of the operator, and `locust-operator` if the Helm release has another name:

```bash
# This must not list any tests, see "Before You Begin"
kubectl get locusttests -A

# Update Helm repository
helm repo update locust-k8s-operator

# Hand the CRD of the 1.x chart over to the Helm release (needed once)
kubectl label crd locusttests.locust.io app.kubernetes.io/managed-by=Helm
kubectl annotate --overwrite crd locusttests.locust.io \
  meta.helm.sh/release-name=locust-operator \
  meta.helm.sh/release-namespace=<namespace> \
  helm.sh/resource-policy=keep

# Show the version that the next command installs
helm search repo locust-k8s-operator/locust-k8s-operator

# Upgrade to the latest release
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace <namespace> \
  -f values.yaml
```

The 1.x chart installed the CRD outside the Helm release. Without the `label` and `annotate` commands, the upgrade stops with `invalid ownership metadata`. Once the release owns the CRD, `helm upgrade` upgrades it as well.

The `keep` annotation stops a later `helm rollback` to 1.x from deleting the CRD, and with it every LocustTest in the cluster. `helm uninstall` still deletes the CRD and all tests.

Without `--version`, Helm installs the latest release. Add `--version <version>` to pin one that has been tested. Don't pick a version before 2.4.0 for this upgrade, because those run the load again even if the old Service is still there.

#### New Helm Values

The values below `config.*` have new names, and `micronaut.*` and `appPort` have no effect any more. The [Helm values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#backward-compatibility>) list every old name with its replacement, and say which one wins if both are set. Move each value to its new name and delete the old one.

The most important new values are [`webhook.enabled`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#webhook.enabled>) for the conversion and [`leaderElection.enabled`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#leaderElection.enabled>).

> [!WARNING]
>
> **Charts 2.0.0 to 2.3.1 ignored most of the old values**
>
> In those versions the chart defaults replaced the `config.*` values, except for `ttlSecondsAfterFinished`, so check a file that still has them: from chart 2.4.0 they take effect again wherever the new value is the default.

### Step 2: Create the tests again

Create the tests that are still needed, from their own manifests or from the backup. Each one starts its load, so first remove from the backup those that shouldn't run:

```bash
kubectl create -f locusttests-backup.json
```

In the first minute after the upgrade this can fail with `conversion webhook for locust.io/... failed`, because cert-manager needs a moment to add its CA to the CRD. Repeat the command then.

The webhook converts the v1 manifests when they are stored. Check that all tests are there and what they do:

```bash
# List all LocustTests
kubectl get locusttests -A

# Check a specific CR
kubectl describe locusttest <name> -n <namespace>
```

If the list shows the column `MASTER_CMD` instead of `PHASE`, `kubectl` still remembers the old version of the API. Run `kubectl get locusttests.v2.locust.io -A` once.

#### Verify Conversion

Read the command of a test that was created through v1:

```bash
kubectl get locusttests.v2.locust.io <name> -n <namespace> -o jsonpath='{.spec.master.command}'
```

This prints the `masterCommandSeed` of the v1 manifest. If it prints nothing, see [If the conversion doesn't work](<#conversion-webhook-not-working>). The deprecation warning of `kubectl` doesn't show whether the webhook works.

### Step 3: Convert the manifests to v2

v1 manifests keep working until version 3, but the new fields only exist in v2. Convert a manifest with the table below, delete the old test, then apply the new file under the same name. Changes to an existing test [are ignored](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#immutable-tests>).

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

#### Field Mapping Reference

| v1 field | v2 field |
| --- | --- |
| `masterCommandSeed` | `master.command` |
| `workerCommandSeed` | `worker.command` |
| `workerReplicas` | `worker.replicas` |
| `image` | `image` |
| `imagePullPolicy` | `imagePullPolicy` |
| `imagePullSecrets` | `imagePullSecrets`, where each item is an object with a `name` |
| `configMap` | `testFiles.configMapRef` |
| `libConfigMap` | `testFiles.libConfigMapRef` |
| `labels.master` | `master.labels` |
| `labels.worker` | `worker.labels` |
| `annotations.master` | `master.annotations` |
| `annotations.worker` | `worker.annotations` |
| `affinity.nodeAffinity` | `scheduling.affinity`, the Affinity of Kubernetes. See the [example](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md#node-affinity>) |
| `tolerations` | `scheduling.tolerations`, the Tolerations of Kubernetes. v1 has no `tolerationSeconds` |

The conversion sets `master.autostart` to `true` and `master.autoquit` to 60 seconds. These fields only exist in v2:

- `master.resources`, `worker.resources`: resources for each role
- `master.extraArgs`, `worker.extraArgs`: more arguments for Locust
- `master.autostart`, `master.autoquit`: when the load starts and Locust ends
- `worker.startup`: when the workers start
- `testFiles.srcMountPath`, `testFiles.libMountPath`: where the test files are mounted
- `scheduling.nodeSelector`, `scheduling.runtimeClassName`: node labels and the runtime class
- `env`: environment variables from ConfigMaps and Secrets, and files from Secrets
- `volumes`, `volumeMounts`: more volumes
- `security`: security contexts of the pods and the Locust container
- `observability`: OpenTelemetry
- `thresholds`: limits for the results of the test

#### What a write through v1 loses

A write through v1 deletes every field that only v2 has. Save the v2 manifests before writing through v1 or going back to 1.x.

The affinity is simplified too. From a v2 affinity, v1 only keeps required node affinity with the operator `In`, and only the first value of each expression. Pod affinity, pod anti-affinity and preferred rules are lost.

### What to tell the people who write tests

- Old files still work until version 3 of the operator. New ones should use `locust.io/v2`.
- `kubectl get locusttests` now shows whether a test is `Running`, `Succeeded` or `Failed`. If it still shows `MASTER_CMD`, run `kubectl get locusttests.v2.locust.io` once.
- `kubectl get locusttest` returns the v2 fields. Scripts that read v1 fields get nothing, without an error, until they ask for `locusttests.v1.locust.io`.
- Failed requests also make a test `Failed`, unless it [sets thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>).
- As before, applying a changed file over an existing test does nothing. Delete the test first.
- Test names no longer need a dot.

### If the conversion doesn't work

There are two signs of this:

- [The command of a v1 test is empty](<#verify-conversion>): the webhook is off.
- `conversion webhook for locust.io/... failed`: the API server can't reach the webhook or doesn't trust its certificate.

Check that cert-manager runs with `kubectl get pods -n cert-manager`. Then [turn the webhook on in the values file](<#upgrade-command>) and run the `helm upgrade` from there again.

If the command of a test is still empty after that, delete the test and create it again from its manifest. This runs the load again.

For a test without Jobs or without a status, see [The test has no status](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#no-status>).

### Go back to 1.x

Remove the 2.x release and its CRD, then install the 1.x chart again. `helm rollback` isn't enough. It leaves the 2.x CRD behind, or deletes it if it doesn't have the `keep` annotation, but never installs the 1.x CRD. That one can't be applied over the 2.x CRD, because Kubernetes refuses to remove the version `v2` while it is listed in `status.storedVersions`. After a `helm rollback`, run the upgrade again before the steps below.

> [!CAUTION]
>
> **This deletes every LocustTest in the cluster**
>
> Deleting the CRD deletes all LocustTests in all namespaces, together with their Jobs, pods and logs, and running tests stop.

Before starting:

- Save the logs and results that are still needed.
- Have `values-backup.yaml` ready, the file from [before the upgrade](<#backup-recommendations>) with the values of the 1.x chart.
- Make sure that the conversion webhook is on. Without it, the export has no usable `spec`. Use v1 manifests from elsewhere instead.

First export the tests as v1, while the 2.x operator and its webhook still run:

```bash
kubectl get locusttests.v1.locust.io -A -o json \
  | jq '.items[] |= (del(.status) | .metadata |= with_entries(select(.key | IN("name", "namespace", "labels", "annotations"))))' \
  > locusttests-v1.json
```

Check that the tests in this file have their commands, because the next step deletes them from the cluster. Then run these commands one by one:

```bash
# 1. Delete the tests while the 2.x operator still runs, or the deletion hangs
kubectl delete locusttests --all --all-namespaces

# 2. Repeat this until it finds no Jobs
kubectl get jobs -A -l managed-by=locust-k8s-operator

# 3. Remove the 2.x release and its CRD. The second command waits until the CRD is gone
helm uninstall locust-operator -n locust-system
kubectl delete crd locusttests.locust.io --ignore-not-found

# 4. Install 1.x, which brings its own CRD
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --version 1.1.1 \
  --namespace locust-system \
  -f values-backup.yaml

# 5. Create the tests that are still needed. Each one starts its load
kubectl create -f locusttests-v1.json
```

- 1.x only accepts test names with a dot, such as `team.test`. Rename the others in the export before step 5.
- The export doesn't contain the [fields that only v2 has](<#lossy-conversion-details>). Keep the v2 manifests for a later upgrade.
- The Secret `locust-operator-webhook-certs` and cert-manager stay. Delete them if nothing else needs them.
