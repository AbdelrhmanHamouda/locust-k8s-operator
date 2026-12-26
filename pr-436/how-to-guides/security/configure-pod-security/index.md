# Configure pod security settings

The operator applies security settings to all test pods by default. This guide explains the default security posture, RBAC requirements, and network isolation options.

## Default security context

The operator automatically applies a security context to all Locust test pods (master and worker). The operator meets the **baseline** profile because it does not use any restricted fields (hostNetwork, hostPID, privileged, etc.). The seccomp RuntimeDefault profile is an additional hardening measure toward **restricted** profile compliance.

### Security settings applied

```yaml
# Applied to all test pods by default
securityContext:
  seccompProfile:
    type: RuntimeDefault                # Use runtime's default seccomp profile
```

**Why this default:**

- **seccompProfile: RuntimeDefault** — Uses the container runtime's default seccomp profile to restrict system calls.

Non-root execution

The official Locust image (`locustio/locust`) runs as a non-root user by default (UID 1000), but the operator does not explicitly set `runAsNonRoot: true` on the pod security context. To enforce it, set `runAsUser: 1000` as well. The image names its user instead of giving the UID, so Kubernetes can't tell that it isn't root and refuses to start the container. See the [restricted profile section](#pod-security-standards-compliance).

### Why NOT readOnlyRootFilesystem

The operator does NOT set `readOnlyRootFilesystem: true` because:

- Locust needs to write to `/tmp` for temporary files
- Python pip may need cache directories for plugin installation
- The locustfile may write temporary data during test execution

If your test doesn't require write access, you can customize the security context (see below).

## Customizing security context

The v2 API exposes a `security` field on the LocustTest CR for configuring pod and container security contexts on managed test pods. The `podSecurityContext` and `containerSecurityContext` Helm values apply to the **operator deployment only** — test pods are configured via the CR.

### Pod security context

Set `spec.security.podSecurityContext` to override the operator's default. This is a **complete override** — the operator's default `seccompProfile: RuntimeDefault` is replaced entirely by your configuration.

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: my-test
spec:
  # ...
  security:
    podSecurityContext:
      runAsNonRoot: true
      runAsUser: 1000  # The locust user of the official image
      seccompProfile:
        type: RuntimeDefault
```

### Container security context

Set `spec.security.containerSecurityContext` to apply a security context to the main Locust container:

```yaml
spec:
  security:
    containerSecurityContext:
      allowPrivilegeEscalation: false
      capabilities:
        drop: ["ALL"]
      readOnlyRootFilesystem: false  # Locust needs /tmp write access
```

Metrics exporter sidecar

The container security context applies only to the Locust container. The metrics exporter sidecar has its own hardcoded security context (`allowPrivilegeEscalation: false`, `drop ALL`, `readOnlyRootFilesystem: true`).

### OpenShift compatibility

On OpenShift, omit `runAsUser` to let the SCC assign a UID from the namespace's allocated range:

```yaml
spec:
  security:
    podSecurityContext:
      runAsNonRoot: true
```

## RBAC best practices

### Operator RBAC

The operator's service account needs permissions to manage LocustTest resources and create test infrastructure.

**What the operator needs:**

| Resource                 | Verbs                                   | Purpose                                                                                                                                                                                                                                          |
| ------------------------ | --------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `locusttests`            | get, list, watch, update, patch         | Watch CRs and reconcile state                                                                                                                                                                                                                    |
| `locusttests/status`     | get, update, patch                      | Report test status                                                                                                                                                                                                                               |
| `locusttests/finalizers` | update                                  | Manage deletion lifecycle                                                                                                                                                                                                                        |
| `services`               | get, list, watch, create, delete        | Master service for worker communication                                                                                                                                                                                                          |
| `pods`                   | get, list, watch                        | Monitor pod health for status reporting                                                                                                                                                                                                          |
| `events`                 | create, patch                           | Report status changes and errors                                                                                                                                                                                                                 |
| `jobs`                   | get, list, watch, create, patch, delete | Master and worker pods (immutable pattern). `patch` is only used to resume a worker Job that [waits for the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master) |

No direct access to ConfigMaps or Secrets

The operator can't read ConfigMaps or Secrets through the Kubernetes API. It writes their names into the pod spec, and the kubelet loads them when the pod starts. Users manage Secret creation and rotation.

This does not protect Secrets from people who can create a `LocustTest`: a test pod can mount any Secret in its namespace. The operator creates Jobs, so its own service account could do the same in every namespace it manages.

**ClusterRole vs Role:**

The operator supports two RBAC modes (configured via Helm):

| Mode                  | Scope                                                                     | Use case                                             |
| --------------------- | ------------------------------------------------------------------------- | ---------------------------------------------------- |
| ClusterRole (default) | All namespaces                                                            | Multi-tenant platform, centralized operator          |
| Role                  | The operator's own namespace. LocustTests in other namespaces are ignored | Security-sensitive environments, namespace isolation |

Configure in Helm values:

```yaml
# values.yaml
k8s:
  clusterRole:
    enabled: false  # Restrict to operator namespace only
```

The chart installs the cluster-scoped CRD in both modes. See [Namespace-Scoped vs Cluster-Scoped](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#namespace-scoped-vs-cluster-scoped).

### Test pod RBAC

The user that test pods run as depends on the image and on `spec.security`. Test pods use the namespace's default service account, and Kubernetes mounts its token into them. Normally that account has no permissions beyond those of every authenticated user. If the test doesn't need the token, set `automountServiceAccountToken: false` on the default service account.

Least privilege

Only grant the minimum permissions your test needs. Avoid `cluster-admin` or broad wildcard permissions.

### User RBAC for test creators

Users who create and manage LocustTest CRs need different permissions than the operator.

**Minimal test creator role:**

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: locusttest-creator
  namespace: performance-testing
rules:
  # Create and manage LocustTest CRs
  - apiGroups: ["locust.io"]
    resources: ["locusttests"]
    verbs: ["get", "list", "watch", "create", "delete"]

  # Create ConfigMaps for test files
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["get", "list", "create", "update", "delete"]

  # View pods for debugging
  - apiGroups: [""]
    resources: ["pods", "pods/log"]
    verbs: ["get", "list"]

  # View events for status monitoring
  - apiGroups: [""]
    resources: ["events"]
    verbs: ["get", "list", "watch"]
```

**Verify user permissions:**

```bash
# Check if user can create LocustTest
kubectl auth can-i create locusttests --as jane.doe

# Check if user can read secrets (should be "no")
kubectl auth can-i get secrets --as jane.doe
```

## Network isolation

Use NetworkPolicies to restrict traffic to/from test pods.

### Allow only necessary traffic

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: locust-test-isolation
  namespace: performance-testing
spec:
  podSelector:
    matchLabels:
      performance-test-name: my-test    # Apply to specific test
  policyTypes:
    - Ingress
    - Egress

  ingress:
    # Allow communication between pods in the same test
    - from:
        - podSelector:
            matchLabels:
              performance-test-name: my-test
      ports:
        - port: 5557                    # Worker -> Master (communication)
          protocol: TCP
        - port: 5558                    # Worker -> Master (data)
          protocol: TCP

    # Allow Prometheus to scrape the metrics exporter
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring    # Namespace of your Prometheus
      ports:
        - port: 9646                    # Metrics exporter
          protocol: TCP

  egress:
    # Allow worker -> master communication
    - to:
        - podSelector:
            matchLabels:
              performance-test-name: my-test
      ports:
        - port: 5557                    # Worker -> Master (communication)
          protocol: TCP
        - port: 5558                    # Worker -> Master (data)
          protocol: TCP

    # Allow DNS resolution
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
      ports:
        - port: 53
          protocol: UDP

    # Allow traffic to target system under test
    - to:
        - podSelector: {}               # All pods in this namespace. Use an ipBlock for an external target
      ports:                            # Ports of the target pods, not of their Service
        - port: 80
          protocol: TCP
        - port: 443
          protocol: TCP

    # Allow traffic to OTel Collector (if using OpenTelemetry)
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring
          podSelector:
            matchLabels:
              app: otel-collector
      ports:
        - port: 4317                    # OTLP gRPC
          protocol: TCP
```

**What this policy allows:**

- **Ingress:** Only communication between pods in the same test (master ↔ workers), and Prometheus on the metrics port
- **Egress:** Master and workers of the same test, DNS, pods in the same namespace on ports 80 and 443, OTel Collector

**What this policy blocks:**

- Cross-test communication
- External egress except explicitly allowed
- Ingress from outside the test, except from Prometheus

### Verification

**Check if NetworkPolicy is active:**

```bash
kubectl get networkpolicy -n performance-testing
```

**Test connectivity from a worker pod:**

```bash
# Get a worker pod
POD=$(kubectl get pods -n performance-testing -l performance-test-pod-name=my-test-worker -o jsonpath='{.items[0].metadata.name}')

# The Locust image has neither curl nor nc, but it has Python
check() {
  kubectl exec -n performance-testing "$POD" -- python -c \
    "import socket; socket.create_connection(('$1', $2), 5); print('ok')"
}

# Target system in the same namespace
check my-target 80

# Master
check my-test-master 5557

# Blocked traffic (should fail)
check example.com 443
```

### NetworkPolicy best practices

1. **Start with allow-all, then restrict:** Test your application first, then add NetworkPolicies gradually.
1. **Allow DNS:** Always allow egress to `kube-system` namespace port 53 for DNS resolution.
1. **Test-specific policies:** Use `performance-test-name` label to isolate individual tests.
1. **Monitor denied traffic:** Use a CNI that logs dropped packets (Calico, Cilium) to identify blocked traffic.
1. **Document exceptions:** If you must allow broad egress, document why in the NetworkPolicy annotations.

## Verification

### Check pod security context

```bash
# Get pod security context
kubectl get pod -l performance-test-name=my-test -o jsonpath='{.items[0].spec.securityContext}' | jq .
```

**Expected output:**

```json
{
  "seccompProfile": {
    "type": "RuntimeDefault"
  }
}
```

### Verify non-root execution

```bash
# Check which user the pod runs as
POD=$(kubectl get pods -l performance-test-pod-name=my-test-master -o jsonpath='{.items[0].metadata.name}')
kubectl exec $POD -- id
```

**Expected output:**

```text
uid=1000(locust) gid=1000(locust) groups=1000(locust)
```

If you see `uid=0(root)`, the pod is running as root (violation of security policy).

### Verify RBAC permissions

```bash
# Check operator service account permissions
# Replace <namespace> and <sa-name> with your installation's values
kubectl auth can-i --list --as=system:serviceaccount:<namespace>:<sa-name>

# Check what the test pods may do with the token of the default service account
kubectl auth can-i --list -n <test-namespace> --as=system:serviceaccount:<test-namespace>:default
```

## Pod Security Standards compliance

The operator's default security settings meet these Pod Security Standards profiles:

| Profile        | Compliant | Notes                                                                                                                                         |
| -------------- | --------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| **Baseline**   | Yes       | No restricted fields used (hostNetwork, hostPID, privileged, etc.)                                                                            |
| **Restricted** | Partial   | Missing: `runAsNonRoot`, `allowPrivilegeEscalation=false`, `capabilities drop ALL`. Seccomp RuntimeDefault is present as a hardening measure. |
| **Privileged** | Yes       | No restrictions                                                                                                                               |

**To meet "restricted" profile:**

Configure the LocustTest CR `security` field with the required settings:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: my-test
spec:
  # ...
  security:
    podSecurityContext:
      runAsNonRoot: true
      runAsUser: 1000  # The locust user of the official image
      seccompProfile:
        type: RuntimeDefault
    containerSecurityContext:
      allowPrivilegeEscalation: false
      capabilities:
        drop: ["ALL"]
      # Note: readOnlyRootFilesystem is omitted because Locust needs /tmp write access
```

## Related guides

- [Inject secrets and configuration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md) — Manage credentials for test pods
- [Security Best Practices](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md) — Complete security guide (RBAC, secrets, external integrations)
- [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md) — LocustTest CR specification
