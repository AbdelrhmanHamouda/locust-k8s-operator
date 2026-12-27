# Security Best Practices

## Admission Webhook (Defense in Depth)

The admission webhook refuses LocustTests with mistakes that would otherwise only show when the test runs, or not at all. It checks:

- **Mount paths**: no Secret or volume is mounted over the test files or the libraries, by default `/lotest/src` and `/opt/locust/lib`.
- **Volumes**: no volume has a name that the operator uses (`secret-*`, `locust-lib`, `<test-name>-master`, `<test-name>-worker`), and each mount refers to a volume of the test.
- **Test name**: the names of the Jobs stay within 63 characters.
- **OpenTelemetry**: the endpoint is set.
- **Worker startup and thresholds**: the rest of the spec fits them. The operator checks these two itself as well.

The webhook is not a security boundary

It doesn't protect you from users you don't trust. Whoever can create a LocustTest chooses the image and the command of its pods, and can mount any Secret of the same namespace, with or without the webhook. Secrets of other namespaces are out of reach, because Kubernetes doesn't let a pod mount them. So [limit who can create LocustTests](#user-rbac-for-test-creators), and keep other Secrets out of the namespaces for tests.

### Off by default

The webhook is off by default (`webhook.enabled=false`), because it needs a TLS certificate. Turn it on to catch mistakes early:

```yaml
# values.yaml
webhook:
  enabled: true
  certManager:
    enabled: true   # cert-manager must be pre-installed cluster-wide
```

See [Helm Deploy → Webhook Configuration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#webhook-configuration-optional) for the full set-up.

## Operator RBAC Permissions

### What the Operator Needs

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

**Role** (`k8s.clusterRole.enabled: false`)

- Operator limited to its **deployment namespace**. It ignores LocustTests in other namespaces
- Use for single-tenant deployments or strict namespace isolation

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

Users who create and manage LocustTest CRs need different permissions than the operator itself. These are minimal examples:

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
  # Create ConfigMaps for test files. "kubectl apply" patches existing ones
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # View Jobs, pods, logs and the master Service. "kubectl logs job/..." needs the Jobs
  - apiGroups: ["batch"]
    resources: ["jobs"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["pods", "pods/log", "services"]
    verbs: ["get", "list", "watch"]
  # Open the Locust web UI with "kubectl port-forward"
  - apiGroups: [""]
    resources: ["pods/portforward"]
    verbs: ["create"]
  # Optional: run commands in the pods with "kubectl exec". This also gives access
  # to the environment variables and mounted Secrets of all pods in the namespace
  - apiGroups: [""]
    resources: ["pods/exec"]
    verbs: ["create"]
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

## Secret Management

See [Inject secrets and configuration into test pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md) for the ways to pass a Secret to a test, as environment variables or as files.

Kafka credentials from the Helm values are in plain text in the pod spec, unless you [use a Secret in the namespace of the test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/#use-a-secret-in-the-namespace-of-the-test).

### Secret Rotation

In a running test, environment variables keep the values that the pod started with. The kubelet updates mounted files after a while, unless they are mounted with `subPath`, but your locustfile has to read them again. To be sure that a test uses the new values, recreate it:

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

1. **Recreate the LocustTest CR**. The new pods pick up the updated values:

   ```bash
   kubectl apply -f locusttest.yaml
   ```

### External Secrets Integration

The operator doesn't care how Secrets are created. This example uses the [External Secrets Operator](https://external-secrets.io/) to sync a Secret from AWS Secrets Manager:

```yaml
# ExternalSecret syncs from AWS Secrets Manager to a K8s Secret
apiVersion: external-secrets.io/v1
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
```

Then name the synced Secret in `spec.env` of the LocustTest:

```yaml
env:
  secretRefs:
    - name: load-test-credentials
```

## Pod Security

### Operator Pod Security

By default, the operator pods meet the **restricted** profile of the Kubernetes Pod Security Standards:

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

The operator image (built on `cgr.dev/chainguard/static`) runs as UID 65532 by default via its image metadata. No explicit `runAsUser` is needed in the pod security context. On OpenShift, this allows the SCC to assign a UID from the namespace's allocated range.

### Test Pod Security

Test pods run the Locust image you provide, so their security depends on that image as well. The operator only sets the seccomp profile `RuntimeDefault`. To run them as non-root or to restrict them further, use the `spec.security` field of the LocustTest. See [Configure pod security settings](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md).

## Network Security

The workers connect to the master on port 5557. The web UI of the master is on port 8089. **Do not expose port 8089 externally**. Use `kubectl port-forward` for temporary access.

To restrict the traffic of test pods, see the NetworkPolicy example in [Network isolation](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/#network-isolation).

## Image Security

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
