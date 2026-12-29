# LocustTest v1

`locust.io/v1` is the version from the 1.x operator. It is deprecated and will be removed in version 3.0 of the operator, so use [`locust.io/v2`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md>) for new tests. The [field mapping](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md#field-mapping-reference>) shows what each field became.

v1 only works with the [conversion webhook](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#webhook.enabled>), which is off by default. Without it, the API server accepts a v1 manifest, but the operator doesn't see its commands and its number of workers.

## Example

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

## Fields

### `spec.masterCommandSeed`

String. Required.

The options of Locust for the master.

### `spec.workerCommandSeed`

String. Required.

The options of Locust for the workers.

### `spec.workerReplicas`

Integer. Optional, default `1`. 1 to 500.

The number of worker pods.

### `spec.image`

String. Required.

The container image for the master and the workers.

### `spec.imagePullPolicy`

String. Optional, default `IfNotPresent`. One of `Always`, `IfNotPresent` and `Never`.

### `spec.imagePullSecrets`

List of strings. Optional.

The names of the Secrets with the login for a private registry. In v2, each item is an object with a `name`.

### `spec.configMap`

String. Optional.

The name of the ConfigMap with the test script.

### `spec.libConfigMap`

String. Optional.

The name of a ConfigMap with Python files that the test script can `import`.

### `spec.labels`

Object with the maps `master` and `worker`. Optional.

More labels for the pods.

### `spec.annotations`

Object with the maps `master` and `worker`. Optional.

More annotations for the pods.

### `spec.affinity`

Object. Optional.

Has only the field `nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution`, a map of the labels that a node must have.

### `spec.tolerations`

List of objects. Optional.

Each has a `key`, an `operator` (`Exists` or `Equal`), a `value` and an `effect` (`NoSchedule`, `PreferNoSchedule` or `NoExecute`). Only `value` is optional. There is no `tolerationSeconds`.

## Status

Since 2.4, a v1 object has the same [`status`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>) as the v2 object. Up to 2.3 it had none, and any write through `locust.io/v1` erased the status of the test.

`kubectl get locusttests.v1.locust.io` prints other columns than v2: the command of the master, the number of workers, the image and the age.

## Use v1 and v2 at the same time

With the conversion webhook, each test can be read and written in both versions. Kubernetes stores it as v2.

A write through v1 deletes every field that v1 doesn't have, and [simplifies the affinity](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md#lossy-conversion-details>). So don't change a test through v1 that was created as v2.
