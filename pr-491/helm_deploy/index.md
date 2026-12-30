# Install with Helm

The chart installs the operator and its custom resource definition (CRD), and needs Kubernetes 1.29 or newer and [Helm 3](<https://helm.sh/docs/intro/install/>). For clusters that manage their operators with OLM, there is [a bundle](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/index.md>) instead.

## Install

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace
```

Then check that two pods with names such as `locust-operator-b5c9f4f7-xxxxx` are `Running`:

```bash
kubectl get pods -n locust-system
```

To see what the operator does, read its log:

```bash
kubectl logs -f -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
```

The [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md#2-create-a-test-script>) continues with a first test.

## Change the settings

Put the values that differ from the defaults into a file, and add `-f my-values.yaml` to `helm install`:

```yaml
# my-values.yaml
locustPods:
  resources:
    limits:
      cpu: "2000m"
      memory: "2048Mi"
    requests:
      cpu: "500m"
      memory: "512Mi"
```

Helm refuses keys that the chart doesn't know, so a misspelt one fails the install or upgrade. [Helm values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md>) lists all of them with their defaults:

- [The operator](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#operator>): image, replicas, resources, scheduling and permissions
- [The pods of the tests](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#test-pods>): default resources, clean-up and metrics exporter
- [Monitors for the Prometheus Operator](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#prometheus-operator-monitors>)
- [Kafka](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#kafka-configuration>): the connection that the test pods get
- [OpenTelemetry Collector](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#opentelemetry-collector-optional>): a collector next to the operator
- [Values of the v1 chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#backward-compatibility>): which ones still work, and what replaces them

## Turn on the webhooks

The webhooks do two things. They [check each test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#validation-webhooks>) before it is stored, and they convert tests between `locust.io/v1` and `locust.io/v2`, which clusters need that still hold tests of v1. They are off by default, because they need a TLS certificate that the chart can't create by itself.

[Install cert-manager](<https://cert-manager.io/docs/installation/>) 1.14 or newer first, once for the whole cluster. The chart then creates a `Certificate`, and cert-manager issues the Secret that is mounted into the operator pod.

```bash
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace \
  --set webhook.enabled=true \
  --set webhook.certManager.enabled=true
```

Create a Secret named `locust-operator-webhook-certs` with the keys `tls.crt` and `tls.key` in the namespace of the operator. The certificate must be valid for `locust-operator-webhook.<namespace>.svc`. If the value `fullnameOverride` is set, it replaces `locust-operator` in these names and in the first `kubectl patch` command below.

Install the chart with `webhook.enabled=true` and `webhook.certManager.enabled=false`. Then add the CA, so that the API server trusts the certificate:

```bash
CA=$(base64 < ca.crt | tr -d '\n')
kubectl patch validatingwebhookconfiguration locust-operator-validating --type=json \
  -p "[{\"op\":\"add\",\"path\":\"/webhooks/0/clientConfig/caBundle\",\"value\":\"$CA\"}]"
kubectl patch crd locusttests.locust.io --type=merge \
  -p "{\"spec\":{\"conversion\":{\"webhook\":{\"clientConfig\":{\"caBundle\":\"$CA\"}}}}}"
```

Put these values into the values file too, if there is one. Otherwise the next upgrade with that file turns the webhooks off.

> [!WARNING]
>
> **Before turning the webhooks off again**
>
> Tests that are still stored as v1 lose their commands, workers and ConfigMap. [Store them as v2 first](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md#switching-webhookenabled-from-true-to-false-crd-downgrade>).

## Install from the OCI registry

From version 2.4.0 on, the same chart package is also on `ghcr.io`, signed with cosign. There is no repository to add:

```bash
helm install locust-operator oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator \
  --version 2.4.0 \
  --namespace locust-system --create-namespace
```

To upgrade, pass the same `oci://` address to `helm upgrade`. Older versions are only in the Helm repository above, which remains the main place to get the chart.

[Verify the operator image and chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#verify-the-operator-image-and-chart>) shows how to check the signature before the installation.

## Install a release candidate

Release candidates such as `2.4.0-rc.1` are in the same places. Helm only picks one if it is asked for it with `--devel` or an exact `--version`.

## Upgrade

Read the [upgrade notes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md>) of the new version first, then run:

```bash
helm repo update
helm upgrade locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f my-values.yaml
```

## Uninstall

> [!CAUTION]
>
> **This also deletes every LocustTest in the cluster**
>
> The CRD is part of the chart. Uninstalling it deletes all tests in all namespaces, together with their Jobs, pods and logs.

Save what is still needed, then delete the tests while the operator still runs. Without it, the deletion of tests that were created with 2.4.0 or older [hangs](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#deleting-hangs>).

```bash
kubectl delete locusttests --all --all-namespaces
helm uninstall locust-operator --namespace locust-system
```

The namespace stays. If nothing else runs in it, delete it:

```bash
kubectl delete namespace locust-system
```
