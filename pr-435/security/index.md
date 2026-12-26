# Security Best Practices

This guide covers security best practices for deploying and operating the Locust Kubernetes Operator in production environments. It provides practical examples for RBAC configuration, secret management, and security hardening.

## Admission Webhook (Defense in Depth)

The operator ships a v2 ValidatingWebhookConfiguration that enforces invariants the reconciler does **not** re-check, including:

- **Reserved secret-mount path conflicts** (`/lotest/src`, `/opt/locust/lib`) — prevents a CR author from shadowing operator-injected paths with arbitrary cluster Secrets.
- **Reserved volume name prefixes** (`secret-*`, `locust-lib`, `<cr>-master`, `<cr>-worker`) — prevents overriding operator-managed volume mounts.
- **DNS-label length** on the CR name.
- **OpenTelemetry config** validation.

### Off by default

As of chart v2.2.2 the webhook is **disabled by default** (`webhook.enabled=false`). The default install does not require cert-manager and does not enforce the checks above. If you operate a multi-tenant cluster where users have LocustTest write permissions but you do not fully trust them, enable the webhook:

```yaml
# values.yaml
webhook:
  enabled: true
  certManager:
    enabled: true   # cert-manager must be pre-installed cluster-wide
```

This requires cert-manager. See [Helm Deploy → Webhook Configuration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#webhook-configuration-optional) for the full set-up.

### When defaults are sufficient

With a small, trusted set of LocustTest writers, the default (webhook-off) posture is reasonable and saves the cert-manager dependency.

## Operator RBAC Permissions

### What the Operator Needs

The operator follows least-privilege principles. It requires specific permissions to manage LocustTest resources and create load test infrastructure.

| Resource                 | Verbs                                   | Purpose                                                                                                                                                                                                                                          |
| ------------------------ | --------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `locusttests`            | get, list, watch, update, patch         | Watch CRs and reconcile state                                                                                                                                                                                                                    |
| `locusttests/status`     | get, update, patch                      | Report test status                                                                                                                                                                                                                               |
| `locusttests/finalizers` | update                                  | Manage deletion lifecycle                                                                                                                                                                                                                        |
| `services`               | get, list, watch, create, delete        | Master service for worker communication                                                                                                                                                                                                          |
| `pods`                   | get, list, watch                        | Monitor pod health for status reporting                                                                                                                                                                                                          |
| `events`                 | create, patch                           | Report status changes and errors                                                                                                                                                                                                                 |
| `jobs`                   | get, list, watch, create, patch, delete | Master and worker pods (immutable pattern). `patch` is only used to resume a worker Job that [waits for the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#start-workers-after-the-master) |
| `leases`                 | get, list, watch, create, update, patch | Leader election (only when HA enabled)                                                                                                                                                                                                           |
| `tokenreviews`           | create                                  | Check who scrapes the metrics (only with `metrics.secure`)                                                                                                                                                                                       |
| `subjectaccessreviews`   | create                                  | Check if the caller may read the metrics (only with `metrics.secure`)                                                                                                                                                                            |

No direct access to ConfigMaps or Secrets

The operator can't read ConfigMaps or Secrets through the Kubernetes API. It writes their names into the pod spec, and the kubelet loads them when the pod starts. Users manage Secret creation and rotation.

This does not protect Secrets from people who can create a `LocustTest`: a test pod can mount any Secret in its namespace. The operator creates Jobs, so its own service account could do the same in every namespace it manages.

### Namespace-Scoped vs Cluster-Scoped

The operator supports two RBAC modes:

**ClusterRole** (`k8s.clusterRole.enabled: true`, default)

- Operator manages LocustTest CRs in **all namespaces**
- Use when multiple teams share one operator deployment
- Typical for platform teams managing centralized performance testing

**Role** (`k8s.clusterRole.enabled: false`)

- Operator limited to its **deployment namespace**. It ignores LocustTests in other namespaces
- Use for single-tenant deployments or strict namespace isolation
- Typical for security-sensitive environments

Configure the mode in Helm values:

```yaml
# values.yaml
k8s:
  clusterRole:
    enabled: false  # Restrict to operator namespace only
```

This limits the operator, not the installation. The chart installs the CRD in both modes, and a CRD is cluster-scoped. Whoever installs the chart therefore needs cluster-wide rights, and the CRD can belong to only one Helm release per cluster.

Before you switch from `true` to `false`

Delete the LocustTests in all other namespaces while the operator still manages them. Each test it has handled carries its finalizer, `locust.io/cleanup`. After the switch nothing removes it: deleting such a test hangs, and its Jobs can keep running.

If you have already switched, set `k8s.clusterRole.enabled` back to `true`, and the operator finishes the deletions. Or remove the finalizer yourself after you have deleted the test:

```bash
kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'
```

### User RBAC for Test Creators

Users who create and manage LocustTest CRs need different permissions than the operator itself. Here are minimal RBAC examples:

**Test Creator Role** (create and manage performance tests):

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
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: locusttest-creator-binding
  namespace: performance-testing
subjects:
  - kind: User
    name: jane.doe
    apiGroup: rbac.authorization.k8s.io
roleRef:
  kind: Role
  name: locusttest-creator
  apiGroup: rbac.authorization.k8s.io
```

**Test Viewer Role** (read-only access for monitoring):

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: locusttest-viewer
  namespace: performance-testing
rules:
  # View LocustTest CRs
  - apiGroups: ["locust.io"]
    resources: ["locusttests"]
    verbs: ["get", "list", "watch"]
  # View pods and logs
  - apiGroups: [""]
    resources: ["pods", "pods/log", "events"]
    verbs: ["get", "list", "watch"]
```

Users with this role can monitor test status and view logs but cannot create or modify tests.

## Secret Management

### Injecting Secrets into Tests

The operator provides three approaches for injecting secrets into Locust test pods:

| Method                                                                      | Best For                              | Configuration                                           |
| --------------------------------------------------------------------------- | ------------------------------------- | ------------------------------------------------------- |
| **Secret environment variables** (`env.secretRefs`)                         | API keys, tokens, passwords           | Mounts all keys from a Secret as environment variables  |
| **Secret file mounts** (`env.secretMounts`)                                 | Certificates, key files, config files | Mounts Secret keys as files in the container filesystem |
| **Individual secret references** (`env.variables[].valueFrom.secretKeyRef`) | Specific keys from a secret           | Fine-grained control over which keys to inject          |

**Quick Example** (secret environment variables):

```yaml
apiVersion: locust.io/v2
kind: LocustTest
spec:
  image: locustio/locust:2.43.3
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
  env:
    secretRefs:
      - name: api-credentials  # All keys become env vars
```

See [Inject secrets and configuration into test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md) for detailed examples of all three approaches.

### Secret Rotation

Because tests are immutable, running tests continue to use the secret values they started with. Secret rotation requires recreating the test.

**Rotation Process:**

1. **Update the Secret** in Kubernetes with new credentials:

   ```bash
   kubectl create secret generic api-credentials \
     --from-literal=API_TOKEN=new-token-value \
     --dry-run=client -o yaml | kubectl apply -f -
   ```

1. **Delete the LocustTest CR**:

   ```bash
   kubectl delete locusttest my-test
   ```

1. **Recreate the LocustTest CR** — new pods pick up updated secret values:

   ```bash
   kubectl apply -f locusttest.yaml
   ```

Scheduled Rotation

For automated secret rotation, integrate with external secrets management tools (see next section) that synchronize secrets on a schedule.

### External Secrets Integration

The operator works seamlessly with [External Secrets Operator](https://external-secrets.io/) for automatic secret synchronization from external secrets managers (AWS Secrets Manager, HashiCorp Vault, Google Secret Manager, Azure Key Vault, etc.).

**Example** (AWS Secrets Manager integration):

```yaml
# ExternalSecret syncs from AWS Secrets Manager to a K8s Secret
apiVersion: external-secrets.io/v1beta1
kind: ExternalSecret
metadata:
  name: load-test-credentials
  namespace: performance-testing
spec:
  refreshInterval: 1h  # Sync every hour
  secretStoreRef:
    name: aws-secretsmanager
    kind: ClusterSecretStore
  target:
    name: load-test-credentials  # K8s Secret name
  data:
    - secretKey: API_TOKEN
      remoteRef:
        key: /perf-testing/api-token
    - secretKey: DB_PASSWORD
      remoteRef:
        key: /perf-testing/db-password
---
# LocustTest references the synced Secret
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: my-test
spec:
  image: locustio/locust:2.43.3
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
  env:
    secretRefs:
      - name: load-test-credentials  # Uses synced Secret
```

Secret Source Agnostic

The operator doesn't care how Secrets are created. You can use External Secrets Operator, Sealed Secrets, Vault Agent, manual `kubectl create secret`, or any other method.

## Pod Security

### Operator Pod Security

The operator deployment runs with a hardened security context by default, meeting Kubernetes Pod Security Standards **"restricted"** profile:

```yaml
# From values.yaml (default configuration)
podSecurityContext:
  runAsNonRoot: true
  seccompProfile:
    type: RuntimeDefault

containerSecurityContext:
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
  readOnlyRootFilesystem: true
```

The operator image (built on `cgr.dev/chainguard/static`) runs as UID 65532 by default via its image metadata. No explicit `runAsUser` is needed in the pod security context — on OpenShift, this allows the SCC to assign a UID from the namespace's allocated range.

These settings are enabled by default in the Helm chart. No additional configuration is required.

### Test Pod Security

Test pods run the user-provided Locust image. Security depends on the image you use.

**Recommendations:**

- Use the official `locustio/locust` image or build a hardened variant

- Avoid running test containers as root

- Set resource limits to prevent resource exhaustion:

  ```yaml
  master:
    resources:
      limits:
        cpu: 2000m
        memory: 2Gi
  worker:
    resources:
      limits:
        cpu: 1000m
        memory: 1Gi
  ```

Test pods receive a default security context from the operator (seccomp `RuntimeDefault` profile). To customize the security context for test pods, use the `spec.security` field on the LocustTest CR. See [Configure pod security settings](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md) for details.

## Network Security

### Master-Worker Communication

Master and worker pods communicate internally within the cluster:

- **Port 5557**: Master listens for worker connections (internal only)
- **Port 8089**: Web UI on master pod (use port-forward for access)

For production use:

- **Do not expose port 8089 externally** — use `kubectl port-forward` for temporary access
- If using NetworkPolicies, ensure master and worker pods can communicate

### NetworkPolicy Example

Allow incoming traffic only from pods of the same test, and from Prometheus for the metrics:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: locust-internal
  namespace: performance-testing
spec:
  podSelector:
    matchLabels:
      performance-test-name: my-test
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
        - port: 5557  # Worker -> Master
        - port: 8089  # Web UI (optional)
    # Allow Prometheus to scrape the metrics exporter
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring  # Namespace of your Prometheus
      ports:
        - port: 9646
  egress:
    # Allow all egress (tests need to reach target systems)
    - {}
```

Egress Requirements

Test pods need egress access to reach the target system under test. The example above allows unrestricted egress. Restrict further if required by your security policies.

### Service Mesh Compatibility

The operator is compatible with service mesh solutions (Istio, Linkerd). However:

- Master-worker communication on port 5557 must work within the mesh
- Ensure sidecar injection doesn't break pod startup (adjust readiness probes if needed)
- Test traffic to external targets may require egress configuration in the mesh

## Image Security

### Using Private Registries

If Locust images are in a private registry, configure image pull secrets:

**Helm Configuration:**

```yaml
# values.yaml
image:
  pullSecrets:
    - name: my-registry-secret
```

**Create the pull secret:**

```bash
kubectl create secret docker-registry my-registry-secret \
  --docker-server=registry.example.com \
  --docker-username=user \
  --docker-password=pass \
  --docker-email=user@example.com \
  -n performance-testing
```

### Image Scanning

Scan Locust images for vulnerabilities before use:

```bash
# Example with Trivy
trivy image locustio/locust:2.43.3
```

Build custom hardened images if the official image doesn't meet security requirements.

### Verify the Operator Image and Chart

From version 2.4.0 on, you can check that the operator image and the Helm chart were built by this repository's release workflow for the tag of that version. Older versions have no attestations or signatures.

| Artifact               | What to check                | Tool                                                                       |
| ---------------------- | ---------------------------- | -------------------------------------------------------------------------- |
| Image on Docker Hub    | Build provenance attestation | [GitHub CLI](https://cli.github.com/)                                      |
| Chart package (`.tgz`) | Build provenance attestation | GitHub CLI                                                                 |
| Chart on `ghcr.io`     | Signature                    | [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 3.x |

There is no public key to download. The certificate behind each signature names the workflow file and the tag it ran for, and the commands below check both. Set the version you want to check first:

```bash
VERSION=2.4.0
IDENTITY="https://github.com/AbdelrhmanHamouda/locust-k8s-operator/.github/workflows/release.yaml@refs/tags/${VERSION}"
ISSUER="https://token.actions.githubusercontent.com"
```

**Image.** The GitHub CLI needs you to be logged in (`gh auth login`):

```bash
gh attestation verify "oci://docker.io/lotest/locust-k8s-operator:${VERSION}" \
  --repo AbdelrhmanHamouda/locust-k8s-operator \
  --cert-identity "$IDENTITY" \
  --cert-oidc-issuer "$ISSUER"
```

The attestation covers the multi-architecture image index, which is what the tag points to. The attestation is also stored on Docker Hub next to the image; add `--bundle-from-oci` to read it from there.

A tag can be moved later, a digest can't. To run exactly the image you checked, pin the digest that the command prints. With the chart, add it to the tag:

```bash
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace --version "$VERSION" \
  --set image.tag='2.4.0@sha256:...'
```

**Chart package.** This works for a package from the Helm repository or from `ghcr.io`, because it's the same file:

```bash
helm pull locust-k8s-operator/locust-k8s-operator --version "$VERSION"
gh attestation verify "locust-k8s-operator-${VERSION}.tgz" \
  --repo AbdelrhmanHamouda/locust-k8s-operator \
  --cert-identity "$IDENTITY" \
  --cert-oidc-issuer "$ISSUER"
```

**Chart on `ghcr.io`:**

```bash
cosign verify "ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator:${VERSION}" \
  --certificate-identity "$IDENTITY" \
  --certificate-oidc-issuer "$ISSUER"
```

cosign 2.x can't find this kind of signature and reports that there are no signatures.

Each command exits with an error if the check fails.

## Audit and Compliance

### Operator Audit Logging

Kubernetes audit logs capture all operator actions. Enable audit logging at the cluster level to track:

- LocustTest CR creation/deletion
- Job creation by the operator
- Secret access attempts

### Compliance Considerations

- **PCI-DSS**: Ensure Secrets are encrypted at rest (etcd encryption)
- **SOC 2**: Log all operator actions via audit logs
- **GDPR**: Avoid storing personal data in LocustTest CRs or test results

## Additional Resources

- [Getting Started](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md) — Initial setup and first test
- [How-To Guides](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/index.md) — Environment variables, volumes, resource management
- [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md) — Complete CR specification
- [Kubernetes RBAC Documentation](https://kubernetes.io/docs/reference/access-authn-authz/rbac/)
- [External Secrets Operator](https://external-secrets.io/)
