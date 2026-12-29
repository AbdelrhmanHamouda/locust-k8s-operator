---
title: Harden the pods
description: Run Locust pods as non-root under the restricted Pod Security Standard, on OpenShift too, and limit their network traffic with a NetworkPolicy.
---

# Harden the pods

By default, the pods of a test meet the **baseline** profile of the Pod Security Standards. `spec.security` makes them meet the **restricted** one, and a NetworkPolicy limits whom they can talk to.

## Meet the restricted profile { #pod-security-standards-compliance }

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
```

`runAsUser` is needed because the image `locustio/locust` names its user instead of giving the UID. Kubernetes then can't tell that it isn't root, and refuses to start the container with `runAsNonRoot: true` alone.

### On OpenShift { #openshift-compatibility }

Use the same settings without `runAsUser`, so that the SCC assigns a UID from the range of the namespace:

```yaml
spec:
  security:
    podSecurityContext:
      runAsNonRoot: true
      seccompProfile:
        type: RuntimeDefault
    containerSecurityContext:
      allowPrivilegeEscalation: false
      capabilities:
        drop: ["ALL"]
```

### Check the result { #verification }

This shows the security context and the user of a running test. The official image shows `uid=1000(locust)`, and `uid=0(root)` means that the pod runs as root:

```bash
kubectl get pod -l performance-test-name=checkout -o jsonpath='{.items[0].spec.securityContext}' | jq .
POD=$(kubectl get pods -l performance-test-pod-name=checkout-master -o jsonpath='{.items[0].metadata.name}')
kubectl exec $POD -- id
```

## What the settings replace { #default-security-context }

Without `spec.security`, the operator only sets this for the pods:

```yaml
securityContext:
  seccompProfile:
    type: RuntimeDefault
```

- `podSecurityContext` **replaces this default completely**, so repeat `seccompProfile` to keep it.
- `containerSecurityContext` applies to the Locust container only. The metrics exporter next to it always runs with `allowPrivilegeEscalation: false`, all capabilities dropped and `readOnlyRootFilesystem: true`.
- The Helm values `podSecurityContext` and `containerSecurityContext` apply to the operator, not to the pods of the tests.

The operator doesn't set `runAsNonRoot`, although the official image runs as UID 1000. It doesn't set `readOnlyRootFilesystem: true` either, because Locust writes temporary files to `/tmp`, pip may need cache directories to install plugins, and the locustfile may write data during the test. A test that needs none of this can set it in `containerSecurityContext`.

## Limit what the pods and users may do { #rbac-best-practices }

**Pods.** The pods use the default service account of the namespace, and Kubernetes mounts its token into them. Normally that account has no permissions beyond those of every authenticated user. If the test doesn't need the token, set `automountServiceAccountToken: false` on the service account. If it does, grant only what it needs, and never `cluster-admin` or broad wildcards. This shows what the token allows:

```bash
kubectl auth can-i --list -n <test-namespace> --as=system:serviceaccount:<test-namespace>:default
```

**Users.** [User RBAC for test creators](../../security.md#user-rbac-for-test-creators) has a role for people who create tests. It should allow them to create a LocustTest but not to read Secrets, so the answers are `yes` and `no`:

```bash
# Check if user can create LocustTest
kubectl auth can-i create locusttests -n performance-testing --as jane.doe

# Check if user can read secrets (should be "no")
kubectl auth can-i get secrets -n performance-testing --as jane.doe
```

**Operator.** See [what the operator needs](../../security.md#what-the-operator-needs), and [how to limit it to its own namespace](../../security.md#namespace-scoped-vs-cluster-scoped). To list what it may do:

```bash
# Replace <namespace> and <sa-name> with the values of the installation
kubectl auth can-i --list --as=system:serviceaccount:<namespace>:<sa-name>
```

## Restrict the network { #network-isolation }

This NetworkPolicy lets the pods of one test talk to each other, to DNS, to pods in the same namespace on ports 80 and 443, and to an OpenTelemetry Collector. Only Prometheus can connect from outside the test:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: locust-test-isolation
  namespace: performance-testing
spec:
  podSelector:
    matchLabels:
      performance-test-name: checkout   # The name of the test
  policyTypes:
    - Ingress
    - Egress

  ingress:
    # Workers to master
    - from:
        - podSelector:
            matchLabels:
              performance-test-name: checkout
      ports:
        - port: 5557                    # Communication
          protocol: TCP
        - port: 5558                    # Data
          protocol: TCP

    # Prometheus to the metrics exporter
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring    # The namespace of Prometheus
      ports:
        - port: 9646
          protocol: TCP

  egress:
    # Workers to master
    - to:
        - podSelector:
            matchLabels:
              performance-test-name: checkout
      ports:
        - port: 5557
          protocol: TCP
        - port: 5558
          protocol: TCP

    # DNS
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-system
      ports:
        - port: 53
          protocol: UDP

    # The system under test
    - to:
        - podSelector: {}               # All pods in this namespace. Use an ipBlock for an external target
      ports:                            # Ports of the target pods, not of their Service
        - port: 80
          protocol: TCP
        - port: 443
          protocol: TCP

    # The OpenTelemetry Collector, if the test uses one
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring    # The namespace of the collector
          podSelector:
            matchLabels:
              app: otel-collector    # The chart's collector has app.kubernetes.io/component: otel-collector
      ports:
        - port: 4317                    # OTLP gRPC
          protocol: TCP
```

Test the connections from a worker pod. The Locust image has neither `curl` nor `nc`, but it has Python:

```bash
POD=$(kubectl get pods -n performance-testing -l performance-test-pod-name=checkout-worker -o jsonpath='{.items[0].metadata.name}')

check() {
  kubectl exec -n performance-testing "$POD" -- python -c \
    "import socket; socket.create_connection(('$1', $2), 5); print('ok')"
}

# Target system in the same namespace
check my-target 80

# Master
check checkout-master 5557

# Blocked traffic (should fail)
check example.com 443
```

If a connection is blocked and the reason isn't clear, use a CNI that logs dropped packets, such as Calico or Cilium.
