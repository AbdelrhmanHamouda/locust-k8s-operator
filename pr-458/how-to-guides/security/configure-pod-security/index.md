# Configure pod security settings

The operator applies a security context to all test pods by default. This guide shows how to change it, and how to restrict network access.

## Default security context

Master and worker pods get this pod security context:

```yaml
# Applied to all test pods by default
securityContext:
  seccompProfile:
    type: RuntimeDefault                # Use runtime's default seccomp profile
```

Non-root execution

The official Locust image (`locustio/locust`) runs as a non-root user by default (UID 1000), but the operator does not explicitly set `runAsNonRoot: true` on the pod security context. To enforce it, set `runAsUser: 1000` as well. The image names its user instead of giving the UID, so Kubernetes can't tell that it isn't root and refuses to start the container. See the [restricted profile section](#pod-security-standards-compliance).

### Why NOT readOnlyRootFilesystem

The operator does NOT set `readOnlyRootFilesystem: true` because:

- Locust needs to write to `/tmp` for temporary files
- Python pip may need cache directories for plugin installation
- The locustfile may write temporary data during test execution

If your test doesn't require write access, you can customize the security context (see below).

## Customizing security context

The v2 API has a `security` field on the LocustTest CR for the security contexts of the test pods. The `podSecurityContext` and `containerSecurityContext` Helm values apply to the **operator deployment only**.

### Pod security context

`spec.security.podSecurityContext` is a **complete override**: it replaces the operator's default `seccompProfile: RuntimeDefault` entirely, so repeat that if you want to keep it. See the [example below](#pod-security-standards-compliance).

### Container security context

`spec.security.containerSecurityContext` applies to the main Locust container only. The metrics exporter sidecar has its own hardcoded security context (`allowPrivilegeEscalation: false`, `drop ALL`, `readOnlyRootFilesystem: true`).

### OpenShift compatibility

On OpenShift, omit `runAsUser` to let the SCC assign a UID from the namespace's allocated range:

```yaml
spec:
  security:
    podSecurityContext:
      runAsNonRoot: true
```

## Pod Security Standards compliance

The defaults meet the **baseline** profile. For the **restricted** profile, add the settings that are missing:

```yaml
spec:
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
      # readOnlyRootFilesystem is omitted because Locust needs /tmp write access
```

## RBAC best practices

### Operator RBAC

See [What the Operator Needs](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#what-the-operator-needs) for the permissions of the operator, and [Namespace-Scoped vs Cluster-Scoped](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#namespace-scoped-vs-cluster-scoped) for how to limit it to its own namespace.

### Test pod RBAC

The user that test pods run as depends on the image and on `spec.security`. Test pods use the namespace's default service account, and Kubernetes mounts its token into them. Normally that account has no permissions beyond those of every authenticated user. If the test doesn't need the token, set `automountServiceAccountToken: false` on the default service account.

Least privilege

Only grant the minimum permissions your test needs. Avoid `cluster-admin` or broad wildcard permissions.

### User RBAC for test creators

See [User RBAC for Test Creators](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/#user-rbac-for-test-creators) for the roles. To check them:

```bash
# Check if user can create LocustTest
kubectl auth can-i create locusttests -n performance-testing --as jane.doe

# Check if user can read secrets (should be "no")
kubectl auth can-i get secrets -n performance-testing --as jane.doe
```

## Network isolation

This NetworkPolicy lets test pods talk to each other, to DNS, to pods in the same namespace on ports 80 and 443, and to an OTel Collector. Only Prometheus can connect from outside the test:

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
              kubernetes.io/metadata.name: monitoring    # Namespace of your collector
          podSelector:
            matchLabels:
              app: otel-collector    # The chart's collector has app.kubernetes.io/component: otel-collector
      ports:
        - port: 4317                    # OTLP gRPC
          protocol: TCP
```

Test the connectivity from a worker pod:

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

If a connection is blocked and you don't know why, use a CNI that logs dropped packets, such as Calico or Cilium.

## Verification

### Check pod security context

```bash
kubectl get pod -l performance-test-name=my-test -o jsonpath='{.items[0].spec.securityContext}' | jq .
```

Unless you changed it, this shows the `RuntimeDefault` seccomp profile.

### Verify non-root execution

```bash
# Check which user the pod runs as
POD=$(kubectl get pods -l performance-test-pod-name=my-test-master -o jsonpath='{.items[0].metadata.name}')
kubectl exec $POD -- id
```

The official image shows `uid=1000(locust)`. With `uid=0(root)`, the pod runs as root.

### Verify RBAC permissions

```bash
# Check operator service account permissions
# Replace <namespace> and <sa-name> with your installation's values
kubectl auth can-i --list --as=system:serviceaccount:<namespace>:<sa-name>

# Check what the test pods may do with the token of the default service account
kubectl auth can-i --list -n <test-namespace> --as=system:serviceaccount:<test-namespace>:default
```

## Related guides

- [Inject secrets and configuration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md): credentials for test pods
- [Security Best Practices](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md): RBAC, secrets, and the security of the operator itself
