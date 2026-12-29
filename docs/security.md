---
title: Security
description: Permissions of the operator and of the people who create tests, handling of Secrets, pod security, and how to verify the image and the chart.
---

# Security

Creating a LocustTest means running code in the cluster, so the most important decision is who may do it. This page has the roles for that, the permissions of the operator itself, and how to check that the image and the chart come from this repository.

!!! warning "Whoever can create a LocustTest can run any pod in that namespace and read its Secrets"
    [Limit who can do that](#user-rbac-for-test-creators), keep other Secrets out of the namespace, and enforce a [Pod Security Standard](https://kubernetes.io/docs/concepts/security/pod-security-admission/) there, because the operator and its webhook are no security boundary.

## Let people and pipelines create tests { #user-rbac-for-test-creators }

They need other permissions than the operator. This role is enough to create and manage tests in one namespace, for a person and for a pipeline:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: locusttest-creator
  namespace: performance-testing
rules:
  # Create and delete LocustTests. A test can't be changed, so there is no "patch"
  - apiGroups: ["locust.io"]
    resources: ["locusttests"]
    verbs: ["get", "list", "watch", "create", "delete"]
  # Create ConfigMaps for test files. "kubectl apply" patches existing ones
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
  # View Jobs, pods, logs and the master Service
  - apiGroups: ["batch"]
    resources: ["jobs"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["pods", "pods/log", "services"]
    verbs: ["get", "list", "watch"]
  # "kubectl port-forward", for the Locust web UI. Works for all pods in the namespace
  - apiGroups: [""]
    resources: ["pods/portforward"]
    verbs: ["create"]
  # Optional: "kubectl exec". Gives access to the Secrets of all pods in the namespace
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
  # For a pipeline: kubectl create serviceaccount load-test-ci -n performance-testing
  - kind: ServiceAccount
    name: load-test-ci
    namespace: performance-testing
roleRef:
  kind: Role
  name: locusttest-creator
  apiGroup: rbac.authorization.k8s.io
```

The role can't create Secrets. If a test needs one, an admin or [an external store](#external-secrets-integration) has to create it.

This one is enough to watch tests:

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
  # View Jobs, pods and logs
  - apiGroups: ["batch"]
    resources: ["jobs"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["pods", "pods/log", "events"]
    verbs: ["get", "list", "watch"]
```

## Permissions of the operator { #operator-rbac-permissions }

### What the operator needs

| Resource | Verbs | Purpose |
|----------|-------|---------|
| `locusttests` | get, list, watch, update, patch | Find the tests and work on them |
| `locusttests/status` | get, update, patch | Report the state of a test |
| `locusttests/finalizers` | update | Manage the deletion of a test |
| `services` | get, list, watch, create | The Service of the master, to which the workers connect |
| `pods` | get, list, watch | Report problems with the pods |
| `events` | create, patch | Report changes and errors |
| `jobs` | get, list, watch, create, patch, delete | The Jobs of the master and the workers. `patch` is only used to resume a worker Job that [waits for the master](how-to-guides/scaling/scale-workers.md#start-workers-after-the-master) |
| `leases` | get, create, update | Leader election in the operator's own namespace, only with `leaderElection.enabled` |
| `tokenreviews` | create | Check who scrapes the metrics, only with `metrics.secure` |
| `subjectaccessreviews` | create | Check if the caller may read the metrics, only with `metrics.secure` |

The operator can't read ConfigMaps or Secrets through the Kubernetes API. It writes their names into the pod spec, and the kubelet loads them when the pod starts. Creating and rotating them stays with the users.

This does not protect Secrets from people who can create a LocustTest, because a test pod can mount any Secret in its namespace. The operator creates Jobs, so its own service account could do the same in every namespace it manages.

### All namespaces or only one { #namespace-scoped-vs-cluster-scoped }

By default, the operator has a ClusterRole and manages the LocustTests of all namespaces. This suits several teams that share one operator.

With `k8s.clusterRole.enabled: false` it has a Role instead and only manages its own namespace. It ignores LocustTests anywhere else. This suits a single tenant, or a strict isolation of namespaces:

```yaml
# values.yaml
k8s:
  clusterRole:
    enabled: false  # Restrict to operator namespace only
```

This limits the operator, not the installation. The chart installs the CRD in both modes, and a CRD is cluster-scoped. Whoever installs the chart therefore needs cluster-wide rights, and the CRD can belong to only one Helm release per cluster.

!!! warning "Before switching from `true` to `false`"
    Delete the LocustTests in all other namespaces while the operator still manages them, because afterwards nothing removes their finalizer `locust.io/cleanup`: deleting such a test hangs, and its Jobs can keep running.

If the switch has already happened, set `k8s.clusterRole.enabled` back to `true`, and the operator finishes the deletions. Or delete the test and then remove its finalizer by hand:

```bash
kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'
```

## Find mistakes with the webhook { #admission-webhook-defense-in-depth }

The admission webhook refuses LocustTests with mistakes that would otherwise only show when the test runs. See [what it checks](how_does_it_work.md#validation-webhooks).

<div id="off-by-default"></div>

It is off by default, because it needs a TLS certificate. With cert-manager in the cluster, two values turn it on:

```yaml
# values.yaml
webhook:
  enabled: true
  certManager:
    enabled: true   # cert-manager must be pre-installed cluster-wide
```

[Install with Helm](helm_deploy.md#webhook-configuration-optional) has the full set-up.

## Handle Secrets { #secret-management }

[Inject secrets](how-to-guides/security/inject-secrets.md) shows how to pass a Secret to a test, as environment variables or as files.

Kafka credentials from the Helm values are in plain text in the pod spec, unless the tests [use a Secret in their own namespace](how-to-guides/configuration/configure-kafka.md#use-a-secret-in-the-namespace-of-the-test).

### Rotate a Secret { #secret-rotation }

A running test keeps the old values in its environment variables. To use new ones, update the Secret, then delete the test and create it again. This also runs the load again:

```bash
kubectl create secret generic api-credentials \
  --from-literal=API_TOKEN=new-token-value \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl delete locusttest checkout
kubectl apply -f checkout.yaml
```

### Sync Secrets from an external store { #external-secrets-integration }

The operator doesn't care how Secrets are created. This example uses the [External Secrets Operator](https://external-secrets.io/) to copy one from AWS Secrets Manager:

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
spec:
  env:
    secretRefs:
      - name: load-test-credentials
```

## Pod security

<div id="operator-pod-security"></div>

The **operator pods** meet the restricted profile of the Kubernetes Pod Security Standards by default:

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

The operator image is built on `cgr.dev/chainguard/static` and runs as UID 65532. The chart sets no `runAsUser`, so that OpenShift can assign a UID from the range of the namespace.

<div id="test-pod-security"></div>

The **test pods** run the image that the test names, so their security depends on that image too. The operator only sets the seccomp profile `RuntimeDefault`. To run them as non-root or to restrict them further, see [Harden the pods](how-to-guides/security/configure-pod-security.md).

## Network security

The workers connect to the master on port 5557. The web UI of the master is on port 8089. **Do not expose port 8089 externally.** Use `kubectl port-forward` for temporary access.

[Restrict the network](how-to-guides/security/configure-pod-security.md#network-isolation) has a NetworkPolicy for the test pods.

<div id="image-security"></div>

## Verify the operator image and chart

From version 2.4.0 on, it is possible to check that the release workflow of this repository built the operator image, the Helm chart and the OLM bundle for the tag of that version. Older versions have no attestations or signatures. Each GitHub release also has SBOMs of the linux/amd64 image, in the SPDX and CycloneDX formats.

The image, the chart package and the bundle have signed [SLSA](https://slsa.dev/) provenance and meet SLSA Build Level 2, by our own assessment.

| Artifact | What to check | Tool |
|----------|---------------|------|
| Image on Docker Hub | Build provenance attestation | [GitHub CLI](https://cli.github.com/) |
| Chart package (`.tgz`) | Build provenance attestation | GitHub CLI |
| OLM bundle (`.tar.gz`) | Build provenance attestation | GitHub CLI |
| Chart on `ghcr.io` | Signature | [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 3.x |

There is no public key to download. The certificate behind each signature names the workflow file and the tag it ran for, and the commands below check both. Each command exits with an error if the check fails.

Set the version to check first:

```bash
VERSION=2.4.0
IDENTITY="https://github.com/AbdelrhmanHamouda/locust-k8s-operator/.github/workflows/release.yaml@refs/tags/${VERSION}"
ISSUER="https://token.actions.githubusercontent.com"
```

### The image

The GitHub CLI needs a login (`gh auth login`):

```bash
gh attestation verify "oci://docker.io/lotest/locust-k8s-operator:${VERSION}" \
  --repo AbdelrhmanHamouda/locust-k8s-operator \
  --cert-identity "$IDENTITY" \
  --cert-oidc-issuer "$ISSUER"
```

The attestation covers the multi-architecture image index, which is what the tag points to. It is also stored on Docker Hub next to the image. Add `--bundle-from-oci` to read it from there.

A tag can be moved later, a digest can't. To run exactly the image that was checked, pin the digest that the command prints. With the chart, add it to the tag:

```bash
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace --version "$VERSION" \
  --set image.tag='2.4.0@sha256:...'
```

### The chart package

This works for a package from the Helm repository or from `ghcr.io`, because it is the same file:

```bash
helm pull locust-k8s-operator/locust-k8s-operator --version "$VERSION"
gh attestation verify "locust-k8s-operator-${VERSION}.tgz" \
  --repo AbdelrhmanHamouda/locust-k8s-operator \
  --cert-identity "$IDENTITY" \
  --cert-oidc-issuer "$ISSUER"
```

### The OLM bundle

The bundle is a file of the GitHub release:

```bash
gh release download "locust-k8s-operator-${VERSION}" --pattern '*olm-bundle*' \
  --repo AbdelrhmanHamouda/locust-k8s-operator
gh attestation verify "locust-k8s-operator-olm-bundle-${VERSION}.tar.gz" \
  --repo AbdelrhmanHamouda/locust-k8s-operator \
  --cert-identity "$IDENTITY" \
  --cert-oidc-issuer "$ISSUER"
```

### The chart on `ghcr.io`

```bash
cosign verify "ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator:${VERSION}" \
  --certificate-identity "$IDENTITY" \
  --certificate-oidc-issuer "$ISSUER"
```

cosign 2.x can't find this kind of signature and reports that there are no signatures.
