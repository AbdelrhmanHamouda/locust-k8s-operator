---
title: Inject secrets
description: Pass passwords, tokens, certificates and settings to Locust pods on Kubernetes from Secrets and ConfigMaps, as environment variables or as files.
---

# Inject secrets

Passwords and tokens don't belong in the test script, because it ends up in a ConfigMap. Keep them in a Secret and let `spec.env` pass them to the master and the workers. The same works for settings from a ConfigMap.

| To pass | Use |
|---------|-----|
| All keys of a ConfigMap as environment variables | [Method 1](#method-1-configmap-environment-variables), `configMapRefs` |
| All keys of a Secret as environment variables | [Method 2](#method-2-secret-environment-variables), `secretRefs` |
| Single keys, under a name of choice, or fixed values | [Method 3](#method-3-individual-variables), `variables` |
| Certificates and other files | [Method 4](#method-4-secret-file-mounts), `secretMounts` |

A test can use all four together. The Secrets and ConfigMaps must be in the namespace of the test, and must exist before it starts.

## Method 1: ConfigMap environment variables

```bash
kubectl create configmap app-config \
  --from-literal=TARGET_HOST=https://api.example.com \
  --from-literal=LOG_LEVEL=INFO \
  --from-literal=TIMEOUT=30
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
    command: "--locustfile /lotest/src/checkout_test.py --host https://example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 3
  env:
    configMapRefs:
      - name: app-config
        prefix: "APP_"  # Optional
```

The operator puts the prefix in front of each key, so the test script reads `TARGET_HOST` as `APP_TARGET_HOST`:

```python
import os

target_host = os.getenv('APP_TARGET_HOST')
log_level = os.getenv('APP_LOG_LEVEL', 'INFO')
timeout = int(os.getenv('APP_TIMEOUT', '30'))
```

## Method 2: Secret environment variables

```bash
kubectl create secret generic api-credentials \
  --from-literal=API_TOKEN=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9... \
  --from-literal=LOGIN_PASSWORD=test-password \
  --from-literal=DB_PASSWORD=secure-password-here
```

Only this block differs from the manifest above. Without a `prefix`, the keys are used as they are:

```yaml
spec:
  env:
    secretRefs:
      - name: api-credentials
```

This script logs in with the password once for each user:

```python
import os

from locust import HttpUser, between, task

PASSWORD = os.environ["LOGIN_PASSWORD"]  # Fails at the start if it is missing

class ShopUser(HttpUser):
    wait_time = between(1, 2)

    def on_start(self):
        login = {"username": "loadtest", "password": PASSWORD}
        response = self.client.post("/login", json=login, timeout=10)
        self.client.headers["Authorization"] = f"Bearer {response.json()['token']}"

    @task
    def view_orders(self):
        self.client.get("/orders", timeout=10)
```

!!! warning "Who can read the values"
    The pod spec only names the Secret, but anyone who can run `kubectl exec` in the pod can read the values from its environment, so restrict that with RBAC.

## Method 3: Individual variables

```bash
kubectl create configmap app-settings --from-literal=api-url=https://api.example.com
kubectl create secret generic auth --from-literal=token=secret-token-here
```

```yaml
spec:
  env:
    variables:
      # A fixed value
      - name: ENVIRONMENT
        value: "staging"

      # One key of a Secret
      - name: API_TOKEN
        valueFrom:
          secretKeyRef:
            name: auth
            key: token

      # One key of a ConfigMap
      - name: API_URL
        valueFrom:
          configMapKeyRef:
            name: app-settings
            key: api-url
```

## Method 4: Secret file mounts

Use this for anything that is read from disk, such as TLS certificates, JSON key files or a kubeconfig.

```bash
kubectl create secret generic tls-certs \
  --from-file=ca.crt=path/to/ca.crt \
  --from-file=client.crt=path/to/client.crt \
  --from-file=client.key=path/to/client.key
```

```yaml
spec:
  env:
    secretMounts:
      - name: tls-certs
        mountPath: /etc/locust/certs
        readOnly: true
```

Each key of the Secret becomes a file below `mountPath`:

```python
import ssl

ssl_context = ssl.create_default_context(cafile='/etc/locust/certs/ca.crt')
ssl_context.load_cert_chain(
    certfile='/etc/locust/certs/client.crt',
    keyfile='/etc/locust/certs/client.key'
)

# How to pass ssl_context on depends on the HTTP library
```

The paths of the test script and the libraries can't be used, by default `/lotest/src` and `/opt/locust/lib`. See [Reserved mount paths](../configuration/mount-volumes.md#reserved-mount-paths).

## Check what the pods got { #verification }

```bash
POD=$(kubectl get pods -l performance-test-name=checkout -o jsonpath='{.items[0].metadata.name}')

# Environment variables. This prints the secret values too
kubectl exec $POD -- printenv | sort

# Files
kubectl exec $POD -- ls -la /etc/locust/certs/
```

## If a value is missing { #troubleshooting }

| Symptom | Cause and fix |
|---------|----------|
| `CreateContainerConfigError` on the pod, `ConfigurationError` in the `PodsHealthy` condition, and the test fails after 2 minutes | A ConfigMap, a Secret or a key for an environment variable is missing. Delete the LocustTest, create what is missing, then create the LocustTest again |
| The pod stays in `ContainerCreating` with a `FailedMount` event | A Secret from `secretMounts` is missing. Create it. The pod then starts by itself |
| `printenv` doesn't show a variable | Check the spelling of the ConfigMap or Secret and of the key |
| The directory exists, but has no files | Check that the Secret has data: `kubectl get secret <name> -o yaml` |
| Reading a file fails with a permission error | Check `readOnly: true` and the file permissions of the Secret |

The message of the `PodsHealthy` condition names the missing object:

```bash
kubectl get locusttest checkout -o jsonpath='{.status.conditions[?(@.type=="PodsHealthy")]}'
```

## Handle secrets safely { #security-best-practices }

- **Never put passwords, tokens or keys into a ConfigMap.** Use a Secret.
- **Don't give users direct access to Secrets.** The operator doesn't need it either, because the kubelet loads them into the test pods.
- **Prefer files for certificates.** They are harder to log by accident than environment variables.
- **Rotate secrets regularly.** A running test keeps the old values in its environment variables, see [Secret rotation](../../security.md#secret-rotation).
- **Sync secrets from an external vault** with the External Secrets Operator, see [External Secrets](../../security.md#external-secrets-integration).
