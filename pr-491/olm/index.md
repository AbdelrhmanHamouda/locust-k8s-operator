# Install with OLM

This page is for clusters that manage their operators with the [Operator Lifecycle Manager](<https://olm.operatorframework.io/>) (OLM). Everywhere else, use the [Helm chart](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md>), which has more settings.

From version 2.4.0 on, each [GitHub release](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases>) has an OLM bundle. The operator isn't in a public catalogue, so the image of the bundle has to be built first.

## Prerequisites

- A Kubernetes cluster, version 1.29 or newer, and cluster-admin rights
- [operator-sdk](<https://sdk.operatorframework.io/docs/installation/>) and Docker
- OLM in the cluster. If it is missing, run `operator-sdk olm install`
- A registry that both the cluster and the machine with Docker can pull from
- No Helm installation of the operator in the same cluster. Uninstalling the chart [deletes all tests](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#uninstalling-the-chart>)

## Install

Download the bundle into an empty directory, then build and push its image:

```bash
VERSION=2.4.0
BUNDLE_IMG=registry.example.com/locust-k8s-operator-bundle:v${VERSION}

curl -fLO "https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases/download/${VERSION}/locust-k8s-operator-olm-bundle-${VERSION}.tar.gz"
tar -xzf "locust-k8s-operator-olm-bundle-${VERSION}.tar.gz"

# Add --platform if the nodes have another CPU architecture than this machine
docker build -f bundle.Dockerfile -t "$BUNDLE_IMG" .
docker push "$BUNDLE_IMG"
```

Install the operator into the namespace `operators`, which comes with OLM. On OpenShift, it is called `openshift-operators`, so change it in all commands on this page.

```bash
operator-sdk run bundle "$BUNDLE_IMG" \
  --namespace operators \
  --install-mode AllNamespaces \
  --timeout 5m
```

For a registry without TLS, add `--use-http`, here and to the commands `opm render` and `run bundle-upgrade` below. For one that needs a login or has no trusted certificate, see `operator-sdk run bundle --help`.

### For production, create a catalogue

`run bundle` creates a temporary catalogue in the cluster and is [meant for testing](<https://sdk.operatorframework.io/docs/olm-integration/testing-deployment/>). For a lasting installation, put the bundle into a permanent one. This needs [`opm`](<https://github.com/operator-framework/operator-registry/releases>), and `BUNDLE_IMG` from above:

```bash
CATALOG_IMG=registry.example.com/platform-catalog:1

mkdir catalog
opm render "$BUNDLE_IMG" --output yaml > catalog/locust-k8s-operator.v2.4.0.yaml
cat > catalog/package.yaml <<EOF
schema: olm.package
name: locust-k8s-operator
defaultChannel: stable
---
schema: olm.channel
package: locust-k8s-operator
name: stable
entries:
  - name: locust-k8s-operator.v2.4.0
EOF
opm validate catalog

opm generate dockerfile catalog
docker build -f catalog.Dockerfile -t "$CATALOG_IMG" .
docker push "$CATALOG_IMG"
```

Then apply the catalogue and a Subscription. With `Manual`, each installation and upgrade waits until somebody approves its InstallPlan:

```yaml
apiVersion: operators.coreos.com/v1alpha1
kind: CatalogSource
metadata:
  name: platform-catalog
  namespace: operators
spec:
  sourceType: grpc
  image: registry.example.com/platform-catalog:1
  grpcPodConfig:
    securityContextConfig: restricted
---
apiVersion: operators.coreos.com/v1alpha1
kind: Subscription
metadata:
  name: locust-k8s-operator
  namespace: operators
spec:
  name: locust-k8s-operator
  channel: stable
  source: platform-catalog
  sourceNamespace: operators
  installPlanApproval: Manual
```

```bash
kubectl get installplans -n operators
kubectl patch installplan <name> -n operators --type=merge -p '{"spec":{"approved":true}}'
```

## Check the installation

```bash
kubectl get csv -n operators
kubectl get pods -n operators -l app.kubernetes.io/name=locust-k8s-operator
```

`locust-k8s-operator.v2.4.0` should have the phase `Succeeded`, and two pods should be `Running`. Step 2 of the [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md#2-create-a-test-script>) continues with a first test.

## Change settings

The settings are environment variables of the operator. Set them in the Subscription, which also keeps them through upgrades. This example changes the memory limit of the Locust containers:

```bash
SUBSCRIPTION=$(kubectl get subscriptions.operators.coreos.com -n operators \
  -o jsonpath='{.items[?(@.spec.name=="locust-k8s-operator")].metadata.name}')

kubectl patch subscriptions.operators.coreos.com "$SUBSCRIPTION" -n operators --type=merge \
  -p '{"spec":{"config":{"env":[{"name":"POD_MEM_LIMIT","value":"2Gi"}]}}}'
```

The command replaces the whole list, so always pass all settings that differ from the defaults. OLM then restarts the operator. Tests that already exist keep their old settings.

By default, Locust requests 250m CPU and 128Mi of memory, and its limits are 1 CPU and 1Gi. To set a limit below the request, lower the request too, or the tests fail. The metrics exporter next to the master has settings of its own, which start with `METRICS_EXPORTER_`.

[Environment variables of the operator](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#environment-variables>) lists all of them, each with the Helm value that describes it.

## Differences from the Helm installation

- The [webhooks](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#validation-webhooks>) are on. OLM issues their certificate, so cert-manager isn't needed.
- The operator always handles the tests in all namespaces.
- The [metrics of the operator](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#operator-metrics>) are on, with HTTPS on port 8443.
- The chart's monitors and OpenTelemetry Collector aren't included. A monitor can be [created by hand](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#without-the-chart>).
- The bundle adds the ClusterRoles `locust-k8s-operator-locusttest-admin-role`, `-editor-role` and `-viewer-role`. They only cover LocustTests. People who also read the logs of a test need [the Roles on the Security page](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#user-rbac-for-test-creators>).

## Upgrade

Read the [upgrade notes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md>) of the new version first. What they say about Helm and values files doesn't apply here. Build and push its bundle image [as above](<#install>), then run:

```bash
operator-sdk run bundle-upgrade "$BUNDLE_IMG" --namespace operators --timeout 5m
```

The Subscription and its settings stay.

If the operator comes from a permanent catalogue, don't run this command, because it replaces the image of the catalogue with a temporary pod. Render the new bundle into the catalogue instead, and add it to the entries of the channel with the installed version under `replaces`, such as `replaces: locust-k8s-operator.v2.4.0`. Then build the image under a new tag, set that tag in the CatalogSource and approve the new InstallPlan.

## Uninstall

> [!CAUTION]
>
> **This deletes every LocustTest in the cluster**
>
> The tests go together with their Jobs, pods and logs. Save what is still needed first.

1. Delete the tests while the operator still runs. Without it, the deletion of tests that were created with 2.4.0 or older [hangs](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#deleting-hangs>):

   ```bash
   kubectl delete locusttests --all --all-namespaces
   ```
2. Remove the operator, its CRD and the temporary catalogue:

   ```bash
   operator-sdk cleanup locust-k8s-operator --namespace operators
   ```

   If it came from a permanent catalogue, run these commands instead, because `cleanup` deletes the catalogue too:

   ```bash
   kubectl delete subscriptions.operators.coreos.com locust-k8s-operator -n operators
   kubectl delete csv locust-k8s-operator.v2.4.0 -n operators
   kubectl delete crd locusttests.locust.io
   ```
3. Delete what is left:

   ```bash
   kubectl delete lease locust-k8s-operator.locust.io -n operators --ignore-not-found
   kubectl delete clusterrole --ignore-not-found \
     locust-k8s-operator-locusttest-admin-role \
     locust-k8s-operator-locusttest-editor-role \
     locust-k8s-operator-locusttest-viewer-role \
     locust-k8s-operator-metrics-reader
   kubectl delete rolebinding -n kube-system --ignore-not-found \
     locust-k8s-operator-controller-manager-service-auth-reader
   kubectl delete operators.operators.coreos.com locust-k8s-operator.operators --ignore-not-found
   ```
