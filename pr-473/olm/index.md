# Install with OLM

Use this page if your cluster manages its operators with the [Operator Lifecycle Manager](https://olm.operatorframework.io/) (OLM). Otherwise, [install the Helm chart](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md), which has more settings.

From version 2.4.0 on, each [GitHub release](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases) has an OLM bundle. The operator is not in a public catalogue, so you build the bundle image yourself.

## Prerequisites

- A Kubernetes cluster, version 1.29 or newer, and cluster-admin rights
- [operator-sdk](https://sdk.operatorframework.io/docs/installation/) and Docker
- OLM in the cluster. If it is missing, run `operator-sdk olm install`
- A registry that your machine and the cluster can pull from
- No Helm installation of the operator in the same cluster. Uninstalling the chart [deletes all tests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#uninstalling-the-chart)

## Install

Download the bundle into an empty directory, then build and push its image:

```bash
VERSION=2.4.0
BUNDLE_IMG=registry.example.com/locust-k8s-operator-bundle:v${VERSION}

curl -fLO "https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases/download/locust-k8s-operator-${VERSION}/locust-k8s-operator-olm-bundle-${VERSION}.tar.gz"
tar -xzf "locust-k8s-operator-olm-bundle-${VERSION}.tar.gz"

# Add --platform if your nodes have another CPU architecture than your machine
docker build -f bundle.Dockerfile -t "$BUNDLE_IMG" .
docker push "$BUNDLE_IMG"
```

Install it into the namespace `operators`, which comes with OLM. On OpenShift, it is called `openshift-operators`, so change it in all commands on this page.

```bash
operator-sdk run bundle "$BUNDLE_IMG" \
  --namespace operators \
  --install-mode AllNamespaces \
  --timeout 5m
```

If the registry needs a login or has no trusted certificate, see `operator-sdk run bundle --help`.

For production, use a catalogue of your own

`run bundle` creates a temporary catalogue in the cluster and is [meant for testing](https://sdk.operatorframework.io/docs/olm-integration/testing-deployment/). For a lasting installation, add the bundle image to [your own catalogue](https://olm.operatorframework.io/docs/tasks/creating-a-catalog/) and [create a Subscription](https://olm.operatorframework.io/docs/tasks/install-operator-with-olm/). The package is called `locust-k8s-operator`, its channel `stable`.

## Check the installation

```bash
kubectl get csv -n operators
kubectl get pods -n operators -l app.kubernetes.io/name=locust-k8s-operator
```

`locust-k8s-operator.v2.4.0` should have the phase `Succeeded`, and two pods should be `Running`. To run a first test, continue with step 2 of the [Quick Start](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/#2-create-a-test-script).

## Change settings

The settings are environment variables of the operator. Set them in the Subscription:

```bash
SUBSCRIPTION=$(kubectl get subscriptions.operators.coreos.com -n operators \
  -o jsonpath='{.items[?(@.spec.name=="locust-k8s-operator")].metadata.name}')

kubectl patch subscriptions.operators.coreos.com "$SUBSCRIPTION" -n operators --type=merge \
  -p '{"spec":{"config":{"env":[{"name":"POD_MEM_LIMIT","value":"2Gi"}]}}}'
```

The command replaces the whole list, so always give all your settings. OLM then restarts the operator. Tests that already exist keep their old settings.

| Variable                                                                            | Helm value                                                 |
| ----------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| `POD_CPU_REQUEST`, `POD_CPU_LIMIT`, `POD_MEM_REQUEST`, `POD_MEM_LIMIT`              | `locustPods.resources`                                     |
| The same names with `MASTER_` or `WORKER_` in front, such as `WORKER_POD_MEM_LIMIT` | `locustPods.masterResources`, `locustPods.workerResources` |
| `JOB_TTL_SECONDS_AFTER_FINISHED`                                                    | `locustPods.ttlSecondsAfterFinished`                       |
| `DEFAULT_RUNTIME_CLASS_NAME`                                                        | `locustPods.runtimeClassName`                              |
| `METRICS_EXPORTER_IMAGE`                                                            | `locustPods.metricsExporter.image`                         |
| `KAFKA_BOOTSTRAP_SERVERS`                                                           | `kafka.bootstrapServers`                                   |

By default, Locust requests 250m CPU and 128Mi of memory, and its limits are 1 CPU and 1Gi. If you set a limit below the request, lower the request too, or the tests fail.

The [Helm page](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#locust-pod-configuration) describes the values. The other variables are in [config.go](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/internal/config/config.go).

## Differences from the Helm installation

- The [webhooks](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/#validation-webhooks) are on. OLM issues their certificate, so you don't need cert-manager.
- The operator always handles the tests in all namespaces.
- The [metrics of the operator](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#operator-metrics) are on, with HTTPS on port 8443.
- The chart's monitors and OpenTelemetry Collector are not included. You can [create a monitor yourself](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/#without-the-chart).

## Upgrade

Read the [upgrade notes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md) of the new version first. Build and push its bundle image [as above](#install), then run:

```bash
operator-sdk run bundle-upgrade "$BUNDLE_IMG" --namespace operators --timeout 5m
```

The Subscription and its settings stay.

If you use your own catalogue, add the new bundle there instead, with the installed version under `replaces`, such as `locust-k8s-operator.v2.4.0`. This command replaces the image of the catalogue with a temporary pod.

## Uninstall

This deletes every LocustTest in the cluster

The tests go together with their Jobs, pods and logs. Save what you need first.

1. Delete the tests while the operator still runs, because it has to remove its finalizer from them:

   ```bash
   kubectl delete locusttests --all --all-namespaces
   ```

1. Remove the operator, its CRD and the temporary catalogue:

   ```bash
   operator-sdk cleanup locust-k8s-operator --namespace operators
   ```

   If you installed it from your own catalogue, follow [OLM's instructions](https://olm.operatorframework.io/docs/tasks/uninstall-operator/) instead, because `cleanup` deletes the catalogue too. Then delete the CRD with `kubectl delete crd locusttests.locust.io`.

1. Delete what is left:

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
