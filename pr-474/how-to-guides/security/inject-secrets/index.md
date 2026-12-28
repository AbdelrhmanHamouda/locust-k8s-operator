# Inject secrets and configuration into test pods

Inject credentials and configuration into Locust test pods without hardcoding them in test files. The operator provides four methods for injecting data.

## Method 1: ConfigMap environment variables

Inject all keys from a ConfigMap as environment variables with an optional prefix.

**Create a ConfigMap:**

```bash
kubectl create configmap app-config \
  --from-literal=TARGET_HOST=https://api.example.com \
  --from-literal=LOG_LEVEL=INFO \
  --from-literal=TIMEOUT=30
```

**Reference in LocustTest CR:**

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: configmap-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 3
  env:
    configMapRefs:
      - name: app-config          # ConfigMap name
        prefix: "APP_"            # Prefix for all keys (optional)
```

**Result:** ConfigMap keys become environment variables with the prefix:

- `TARGET_HOST` → `APP_TARGET_HOST`
- `LOG_LEVEL` → `APP_LOG_LEVEL`
- `TIMEOUT` → `APP_TIMEOUT`

**Access in your locustfile:**

```python
import os

target_host = os.getenv('APP_TARGET_HOST')
log_level = os.getenv('APP_LOG_LEVEL', 'INFO')
timeout = int(os.getenv('APP_TIMEOUT', '30'))
```

## Method 2: Secret environment variables

Inject all keys from a Secret as environment variables with an optional prefix.

**Create a Secret:**

```bash
kubectl create secret generic api-credentials \
  --from-literal=API_TOKEN=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9... \
  --from-literal=LOGIN_PASSWORD=test-password \
  --from-literal=DB_PASSWORD=secure-password-here
```

**Reference in LocustTest CR.** Only this block differs from the manifest above:

```yaml
spec:
  env:
    secretRefs:
      - name: api-credentials     # Secret name
        # No prefix, so the keys are used as they are
```

**Access in your locustfile**, for example to log in:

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

Who can read the values

The pod spec holds only the reference to the Secret, not its values. The values are in the environment of the container, so anyone who can run `kubectl exec` in the pod can read them. Use RBAC to restrict that.

## Method 3: Individual variables

Define individual environment variables with literal values or references to ConfigMap/Secret keys. This gives you fine-grained control over which keys to inject.

**Create sources:**

```bash
kubectl create configmap app-settings --from-literal=api-url=https://api.example.com
kubectl create secret generic auth --from-literal=token=secret-token-here
```

**Reference in LocustTest CR:**

```yaml
spec:
  env:
    variables:
      # Literal value
      - name: ENVIRONMENT
        value: "staging"

      # Reference to Secret key
      - name: API_TOKEN
        valueFrom:
          secretKeyRef:
            name: auth                    # Secret name
            key: token                    # Key within Secret

      # Reference to ConfigMap key
      - name: API_URL
        valueFrom:
          configMapKeyRef:
            name: app-settings            # ConfigMap name
            key: api-url                  # Key within ConfigMap
```

## Method 4: Secret file mounts

Mount secrets as files in the container filesystem. This is useful for:

- TLS certificates
- Credential files (JSON key files, kubeconfig, etc.)
- Configuration files that must be read from disk

**Create a Secret from files:**

```bash
kubectl create secret generic tls-certs \
  --from-file=ca.crt=path/to/ca.crt \
  --from-file=client.crt=path/to/client.crt \
  --from-file=client.key=path/to/client.key
```

**Reference in LocustTest CR:**

```yaml
spec:
  env:
    secretMounts:
      - name: tls-certs                   # Secret name
        mountPath: /etc/locust/certs      # Mount path in container
        readOnly: true                    # Mount as read-only (recommended)
```

**Result:** Secret keys become files at mount path:

- `/etc/locust/certs/ca.crt`
- `/etc/locust/certs/client.crt`
- `/etc/locust/certs/client.key`

**Access in your locustfile:**

```python
import ssl

# Create SSL context with mounted certificates
ssl_context = ssl.create_default_context(cafile='/etc/locust/certs/ca.crt')
ssl_context.load_cert_chain(
    certfile='/etc/locust/certs/client.crt',
    keyfile='/etc/locust/certs/client.key'
)

# Use in HTTP client
# (implementation depends on your HTTP library)
```

### Reserved paths

You can't mount secrets at the paths of the test script and the libraries, by default `/lotest/src` and `/opt/locust/lib`. See [Reserved mount paths](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/#reserved-mount-paths).

A test can use all four methods together. Each one has its own field in `spec.env`.

## Verification

### Check environment variables

```bash
# Get a pod name
POD=$(kubectl get pods -l performance-test-name=<test-name> -o jsonpath='{.items[0].metadata.name}')

# Check all environment variables
kubectl exec $POD -- printenv | sort

# Check specific variable
kubectl exec $POD -- printenv API_TOKEN
```

### Check file mounts

```bash
kubectl exec $POD -- ls -la /etc/locust/certs/
```

### Troubleshooting

| Problem                                | Symptom                                                                         | Solution                                                                                        |
| -------------------------------------- | ------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| Pod shows `CreateContainerConfigError` | `ConfigurationError` in the `PodsHealthy` condition, test fails after 2 minutes | Delete the LocustTest, create the missing ConfigMap or Secret, then create the LocustTest again |
| Pod stuck in `ContainerCreating`       | `FailedMount` event on the pod                                                  | Create the missing Secret. The pod then starts by itself                                        |
| Environment variable missing           | Variable not in `printenv` output                                               | Check spelling of ConfigMap/Secret name and key                                                 |
| File mount empty                       | Directory exists but no files                                                   | Verify Secret exists and has data: `kubectl get secret <name> -o yaml`                          |
| Permission denied reading file         | `cat` fails with permission error                                               | Check `readOnly: true` and Secret file permissions                                              |

**Check PodsHealthy condition:**

```bash
kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="PodsHealthy")]}'
```

If `status=False` with reason `ConfigurationError`, the error message shows which ConfigMap or Secret is missing.

## Security best practices

- **Use Secrets for sensitive data.** Never use ConfigMaps for passwords, tokens, or keys.
- **Use RBAC to restrict Secret access.** Users should not have direct Secret access. The operator does not need it either: the kubelet loads Secrets into the test pods.
- **Prefer file mounts for certificates.** They are harder to log by accident than environment variables.
- **Rotate secrets regularly.** A running test keeps the old values in its environment variables. See [Secret Rotation](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#secret-rotation).
- **Sync secrets from an external vault** with the External Secrets Operator. See [External Secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#external-secrets-integration).

## Related guides

- [Mount volumes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md): mount PVCs, ConfigMaps and emptyDir volumes
- [API Reference: EnvConfig](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#envconfig): all fields of `spec.env`
