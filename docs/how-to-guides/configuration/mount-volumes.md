---
title: Mount volumes
description: Mount test data, certificates and configuration files into Locust master and worker pods from a PersistentVolumeClaim, ConfigMap, Secret or emptyDir.
---

# Mount volumes

`spec.volumes` and `spec.volumeMounts` bring files into the Locust pods, such as test data, TLS certificates or configuration. They take the same volumes as a pod, and each mount can be limited to the master or the workers.

This needs version 2.0 or later of the operator and the API `locust.io/v2`.

## Test data from a PersistentVolumeClaim { #mount-a-persistentvolumeclaim }

A PersistentVolumeClaim (PVC) shares large files between all pods of a test. Create it in the namespace of the test:

```yaml title="pvc.yaml"
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: test-data-pvc
spec:
  accessModes:
    - ReadOnlyMany  # Not every StorageClass supports this
  resources:
    requests:
      storage: 10Gi
```

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 3
  volumes:
    - name: test-data
      persistentVolumeClaim:
        claimName: test-data-pvc
  volumeMounts:
    - name: test-data
      mountPath: /data
      target: both
```

```bash
kubectl apply -f pvc.yaml
kubectl apply -f checkout.yaml
```

Check the files in a worker pod:

```bash
WORKER_POD=$(kubectl get pod -l performance-test-pod-name=checkout-worker -o jsonpath='{.items[0].metadata.name}')
kubectl exec $WORKER_POD -- ls -la /data
```

## Configuration from a ConfigMap { #mount-a-configmap }

Each key of the ConfigMap becomes a file:

```bash
kubectl create configmap app-config \
  --from-file=config.json \
  --from-file=settings.yaml
```

Only these fields differ from the manifest above:

```yaml
spec:
  volumes:
    - name: config-files
      configMap:
        name: app-config
  volumeMounts:
    - name: config-files
      mountPath: /config
      target: both
```

The test script reads the file as usual:

```python
import json

with open('/config/config.json') as f:
    config = json.load(f)
```

## Certificates from a Secret { #mount-a-secret }

```bash
kubectl create secret generic tls-secret \
  --from-file=tls.crt=cert.pem \
  --from-file=tls.key=key.pem
```

```yaml
spec:
  volumes:
    - name: tls-certs
      secret:
        secretName: tls-secret
  volumeMounts:
    - name: tls-certs
      mountPath: /certs
      readOnly: true
      target: both
```

This request uses them as client certificates:

```python
import requests

response = requests.get(
    'https://api.example.com',
    cert=('/certs/tls.crt', '/certs/tls.key')
)
```

`env.secretMounts` does the same with fewer lines, see [Inject secrets](../security/inject-secrets.md#method-4-secret-file-mounts).

## Temporary storage with emptyDir { #use-emptydir-for-temporary-storage }

An `emptyDir` belongs to one pod and is deleted with it. The containers of the pod share it, but each worker pod has its own:

```yaml
spec:
  volumes:
    - name: cache
      emptyDir: {}
  volumeMounts:
    - name: cache
      mountPath: /tmp/cache
      target: worker
```

## Limit a mount to the master or the workers { #target-specific-pod-types }

`target` is `master`, `worker` or `both`, which is the default. A test can have several volumes with different targets:

```yaml
spec:
  volumes:
    - name: shared-data
      persistentVolumeClaim:
        claimName: shared-pvc
    - name: worker-cache
      emptyDir: {}
  volumeMounts:
    - name: shared-data
      mountPath: /data
      target: both
    - name: worker-cache
      mountPath: /cache
      target: worker
```

## Reserved mount paths

Don't mount volumes at these paths, or above or below them:

| Path | Purpose | Can be changed |
|------|---------|--------------|
| `/lotest/src` | Test script | Yes, with `testFiles.srcMountPath` |
| `/opt/locust/lib` | Libraries | Yes, with `testFiles.libMountPath` |
| `/locust-operator` | Script of the operator, only in tests with [thresholds](set-thresholds.md#good-to-know) | No |

If a test sets other paths for the script and the libraries, those are reserved instead. If `testFiles` names only one of the two ConfigMaps, only the path of that one is reserved. Without `testFiles`, both are.

The [validation webhook](../../reference/helm-values.md#webhook-configuration-optional) rejects a test that uses a reserved path, but it is off by default. Without it, the operator only checks `/locust-operator`.

## Reserved volume names

The operator uses these names for its own volumes, so give others to the volumes of a test:

| Name | Purpose |
|---------|---------|
| `<test-name>-master` | ConfigMap of the master |
| `<test-name>-worker` | ConfigMap of the workers |
| `locust-lib` | ConfigMap with the libraries |
| `secret-*` | Secrets from `env.secretMounts` |
| `locust-operator` | Script of the operator, only in tests with thresholds |
