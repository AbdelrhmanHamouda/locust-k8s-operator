# Troubleshooting

This page starts from what is visible and leads to the cause. In each command, replace `<test-name>` with the name of the test, and add `-n <namespace>` if it isn't in the current namespace.

| What is visible | Section |
| --- | --- |
| The phase is `Pending` for minutes | [The test stays Pending](<#my-test-is-stuck-in-pending-phase>) |
| No phase, no Jobs, nothing happens | [The test has no status](<#no-status>) |
| `Running`, but `kubectl get pods` shows nothing | [The test is Running, but there are no pods](<#my-test-is-running-but-there-are-no-pods>) |
| Pods in `ContainerCreating`, `ImagePullBackOff` or `Pending` | [The pods don't start](<#configmap-not-found-error>) |
| `CONNECTED` is lower than `WORKERS`, or no requests are sent | [The workers don't connect](<#workers-show-0n-connected>) |
| The phase is `Failed` | [The test has failed](<#my-test-shows-failed-phase>) |
| The target still gets requests from a failed test | [A failed test still sends load](<#does-a-failed-test-stop-sending-load>) |
| No more requests, but still `Running` | [The load has stopped, but the test stays Running](<#how-do-i-control-a-test-from-the-web-ui>) |
| `kubectl apply` succeeds and changes nothing | [A change has no effect](<#why-cant-i-update-a-running-test>) |
| The Jobs are gone and don't come back | [The test isn't started again](<#why-was-my-test-not-restarted-after-its-job-was-deleted>) |
| `kubectl delete locusttest` doesn't return | [Deleting a test hangs](<#deleting-hangs>) |
| Empty dashboards, or percentiles of 0 | [Metrics are missing](<#metrics-are-missing>) |
| The operator pods crash or don't become ready | [The operator doesn't start](<#operator-does-not-start>) |
| `helm install` or `helm upgrade` stops with an error | [Helm refuses the chart](<#helm-errors>) |

If the cause is unclear, start with the conditions and events of the test. [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>) explains every reason in the output:

```bash
kubectl describe locusttest <test-name>
```

## The test stays Pending

The condition `Ready` says what the operator is waiting for:

```bash
kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="Ready")]}'
```

- [`ResourceForbidden`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#ResourceForbidden>): a quota on Jobs or Services, missing permissions or an admission policy refused a Job or the Service. The message says which. Remove the cause, and the test starts by itself.
- [`ResourceCreateFailed`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#ResourceCreateFailed>): the request failed for another reason, for example because an admission webhook is unreachable. The operator keeps trying here too.
- [`WaitingForDeletion`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#WaitingForDeletion>): resources of an earlier test with the same name are still being deleted. The test starts when they are gone.
- [`WaitingForMaster`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#WaitingForMaster>): the workers [start after the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>), which isn't ready yet. Look at the master pod.

A test whose pods can't start is `Running`, not `Pending`, unless its workers wait for the master.

## The test has no status

No operator has handled the test. Check whether it runs, and what it logs:

```bash
kubectl get pods -A -l app.kubernetes.io/name=locust-k8s-operator
kubectl logs -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
```

- **There are no pods, or they aren't ready.** See [The operator doesn't start](<#operator-does-not-start>).
- **The operator only watches its own namespace.** With [`k8s.clusterRole.enabled: false`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#namespace-scoped-vs-cluster-scoped>) it ignores tests in others.
- **The operator may not write the status.** This only happens if its permissions were granted by hand. The command prints `yes` if they are right:

  ```bash
  kubectl auth can-i update locusttests --subresource=status -n locust-system \
    --as=system:serviceaccount:locust-system:locust-operator
  ```

## The test is Running, but there are no pods

Something refuses the pods, but not their Jobs. The operator sees no unhealthy pod, so `PodsHealthy` stays `True`. The events of the Jobs show the reason:

```bash
kubectl describe job --show-events <test-name>-master <test-name>-worker
```

- **`exceeded quota`**: a quota on CPU, memory or the number of pods. The pods appear once there is room for them.
- **`violates PodSecurity`**: the namespace enforces a Pod Security Standard that the pods don't meet. [Harden the pods](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md>).
- **A minimum or maximum of a `LimitRange`**: change the [resources of the test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md>) or the `LimitRange`.
- **`RuntimeClass "gvisor" not found`**: create the [RuntimeClass](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md>), or correct its name.

Kubernetes keeps trying, so the pods start once the cause is gone. If the LocustTest itself has to change, delete it and create it again.

## The pods don't start

The events of the pods show the reason:

```bash
kubectl describe pods -l performance-test-name=<test-name>
```

- **`ImagePullBackOff`**: the name of the image is wrong, or the registry needs a login. See [If the image can't be pulled](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md#troubleshoot-imagepullbackoff>).
- **`FailedScheduling`**: no node has room for the pod or matches its rules. See [Choose the nodes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md#troubleshoot-scheduling-failures>).
- **`CreateContainerConfigError`**: a ConfigMap, a Secret or a key for an environment variable (`env.configMapRefs`, `env.secretRefs`, `env.variables`) is missing.
- **`FailedMount`**: a ConfigMap or Secret that is mounted as files (`testFiles`, `env.secretMounts`, `volumes`) is missing.
- **`FailedCreatePodSandBox`**: no runtime for the [RuntimeClass](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md>) is installed on the node.

The operator waits 2 minutes after the creation of the pods, then the test fails and `PodsHealthy` names the cause. With `FailedMount`, `FailedCreatePodSandBox` and `InvalidImageName`, a typing error in the name of the image, it doesn't, and the test stays `Running`.

A missing object therefore needs a different fix in each case:

- **For a mounted file**, create the object. The pods start soon after.
- **For an environment variable**, delete the LocustTest, create the object, then create the LocustTest again. If the object is created while the failed test still exists, the pods start and send load, but the test stays `Failed`.

To avoid both, create ConfigMaps and Secrets before the LocustTest:

```bash
kubectl create configmap checkout-test --from-file=checkout_test.py
kubectl apply -f checkout.yaml
```

[Inject secrets](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md#troubleshooting>) covers values that are missing or empty in a running pod.

## The workers don't connect

Locust only starts the load when all workers have connected, and by default it waits without a limit. `CONNECTED` counts worker pods that are ready. Whether they have reached the master is in the master logs, which have `reported as ready` for each worker:

```bash
kubectl get pods -l performance-test-pod-name=<test-name>-worker
kubectl logs job/<test-name>-master | grep "reported as ready"
```

- **Pods are missing or not ready.** See [no pods](<#my-test-is-running-but-there-are-no-pods>) and [The pods don't start](<#configmap-not-found-error>).
- **The pods are ready, but the master doesn't list them.** They connect to port 5557 of the Service `<test-name>-master`. Check that it exists with `kubectl get svc <test-name>-master`, and that no [NetworkPolicy](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md#network-isolation>) blocks the port.
- **They connect late.** Workers usually connect within seconds after the start of the pod. Sometimes a worker needs between 30 seconds and more than 2 minutes longer, because its first attempt got lost while the cluster was still setting up the Service. The test then starts by itself. [Start the workers after the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>) to avoid this.

To let a test fail when workers are missing, [set a limit for the wait](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#if-some-workers-never-join>). A limit that is too short also stops a test whose workers only connect late.

The workers log a successful connection only at debug level.

## The test has failed

The condition `TestCompleted` has the reason and a message, and the master logs have the errors of Locust:

```bash
kubectl get locusttest <test-name> -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}'
kubectl logs job/<test-name>-master
```

- **`Locust exited with code 1`** has several causes. By default, Locust ends like this if a single request failed, for example because the target couldn't be reached. [Set thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) to allow some failures. A Python error in the test script or a missing file has the same code, and shows in the logs.
- **`Locust exited with code 137 (OOMKilled, out of memory)`**: the master ran out of memory. Raise [its limit](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md>). With `(SIGKILL)` instead, something else killed it.
- **Some requests fail with `Connection refused`, although the application works**: the test probably has the same name as the application, so [the Service sends requests to the Locust pods](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#reserved-labels>).
- **The message names a threshold**: a result was above its limit, and the reason is [`ThresholdsFailed`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#ThresholdsFailed>).
- **The message names pods**: they couldn't start or crashed. See [The pods don't start](<#configmap-not-found-error>).
- **The message names a Job or Service**: the Job was [deleted](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#JobDeleted>), or the name of the Job or Service [is taken](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#NameConflict>). Tests such as `a.b` and `a-b` use the same names.

All other reasons are in [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#reasons-when-the-test-has-failed>). A failed test isn't started again, so correct the cause, delete the LocustTest and create it again.

## A failed test still sends load

The operator leaves the Jobs of a failed test in place so that the logs can be read. Their pods may keep running, and can even start their load later. Delete the LocustTest to stop them:

```bash
kubectl logs job/<test-name>-master > master.log  # If the logs are needed
kubectl delete locusttest <test-name>
```

The exception is a test whose worker Job can never be created (`NameConflict`, `ResourceInvalid` or `SpecChanged`). The operator then deletes the waiting master Job itself.

## The load has stopped, but the test stays Running

This is how a test with [`master.autostart: false`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.autostart>) or [`master.autoquit.enabled: false`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.autoquit.enabled>) behaves. A test without `--run-time` or a load shape that somebody stops in the web UI does the same. In these cases, **Stop** or a run time that is over only stops the load. The web UI can't quit Locust, so the pods keep their resources.

There are two ways to end the test:

- Delete the LocustTest. Its pods and their logs go with it, so download the report from the web UI first if it is needed.
- Quit Locust on the master. The test then finishes like any other, and the logs can still be read:

  ```bash
  kubectl exec job/<test-name>-master -- sh -c 'kill 1'
  ```

  If the test has [thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) or writes a report with `--html`, use `kill -INT 1`, because `kill 1` fails the first and skips the second. Locust can miss `kill -INT 1`, so repeat it if the test is still `Running` after a minute.

## A change has no effect

The operator [ignores changes to an existing test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#immutable-tests>), so that each run uses exactly the configuration it was created with. If the test is still running, the condition [`SpecDrifted`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#SpecChangeIgnored>) says so.

To apply a change, or to run the same test again, delete it and create it again:

```bash
kubectl delete locusttest <test-name>
kubectl apply -f checkout.yaml
```

To keep the earlier runs, give each run its own name instead, for example `checkout-01` and `checkout-02`.

### The test runs the old script

The pods read the script from the ConfigMap, not from the local file. Update the ConfigMap, then delete the test and create it again:

```bash
kubectl create configmap checkout-test --from-file=checkout_test.py \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl delete locusttest checkout
kubectl apply -f checkout.yaml
```

Repeat `--from-file` for every file in the ConfigMap, also for those that didn't change, otherwise they are removed from it. The first time, `kubectl` can warn about a missing annotation, which is harmless. If a `kubectl port-forward` to the old test is open, start it again.

## The test isn't started again

The operator starts the load of a test once. A second run could surprise the target, and its results would be mixed with those of the first.

If a Job is deleted before it has finished, the test becomes `Failed` with the reason [`JobDeleted`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#JobDeleted>). If the operator doesn't know how the Job ended, for example because its TTL expired while the operator was down, the reason is [`ResultUnknown`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#ResultUnknown>). To run the test again, delete the LocustTest and create it again.

## Deleting a test hangs

Kubernetes keeps a test until all its finalizers are removed. This command shows them:

```bash
kubectl get locusttest <test-name> -n <namespace> -o jsonpath='{.metadata.finalizers}'
```

- **`locust.io/cleanup`**: tests that 2.4.0 or older has handled have this one, and the operator has to remove it. Start the operator again. If it was [limited to its own namespace](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#namespace-scoped-vs-cluster-scoped>), set `k8s.clusterRole.enabled` back to `true`.
- **`foregroundDeletion`**: Kubernetes removes this one itself after the Jobs and the Service are gone, but with the [webhooks](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#validation-webhooks>) on, it can't while the operator is down. Start the operator again. Kubernetes can then take up to 17 minutes to retry.
- **`locusttests.locust.io/finalizer`**: the test comes from the 1.x operator, and version 2 never removes this one. The conversion webhook has to be on to change such a test.

If the operator won't come back, the wait is too long, or the test comes from the 1.x operator, remove the finalizers by hand:

```bash
kubectl patch locusttest <test-name> -n <namespace> --type=merge -p '{"metadata":{"finalizers":null}}'
```

If this fails with `failed calling webhook`, the webhooks are on and the operator is down. Start the operator, or first delete the configuration of the webhook, which has this name with Helm, unless `fullnameOverride` is set:

```bash
kubectl delete validatingwebhookconfiguration locust-operator-validating
```

The next `helm upgrade` creates it again. If the certificate doesn't come from cert-manager, [add its CA](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#webhook-configuration-optional>) again after that. With OLM, the name starts with `vlocusttest-v2.kb.io` instead, and OLM soon creates it again, so remove the finalizers right after that.

A test of the 1.x operator can leave its Jobs and its Service behind, so delete those too.

## Metrics are missing

First check whether the exporter has metrics while the test runs. Open [http://localhost:9646/metrics](<http://localhost:9646/metrics>) after this command:

```bash
kubectl port-forward job/<test-name>-master 9646:9646
```

- **The page has metrics, but Prometheus doesn't.** It has no [monitor](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#scraping-tests-with-the-prometheus-operator>) or [scrape job](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#scraping-tests-without-the-prometheus-operator>), or the monitor lacks the label that Prometheus selects on.
- **`locust_up` is 0.** The exporter can't reach Locust's web UI, for example because Locust runs with `--headless`.
- **The percentiles are 0.** This is a [limit of the exporter](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#known-limitations-of-the-exporter>).
- **Nothing listens on the port.** The test uses OpenTelemetry and has no exporter. See [Send metrics with OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md#troubleshooting>).

If scrapes of the operator's own metrics fail with HTTP 403 or 500, see [Secure metrics](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#secure-metrics>).

## The operator doesn't start

The events and the logs of its pods show the reason. `--previous` prints those of a container that has crashed:

```bash
kubectl describe pods -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
kubectl logs -n locust-system -l app.kubernetes.io/name=locust-k8s-operator --previous
```

The operator also refuses to start if the Helm value [`locustPods.runtimeClassName`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.runtimeClassName>) isn't a valid name.

### The logs say `Webhook certificate files not ready`

The webhooks are on, but there is no certificate:

```text
INFO setup Webhook certificate files not ready, polling
```

The operator waits 2 minutes for it and then exits with an error. The most likely causes are:

- **cert-manager isn't installed.** `webhook.enabled=true` needs it, unless the certificate comes from elsewhere.
- **The Certificate isn't ready.** Check `kubectl describe certificate -A` and `kubectl -n cert-manager logs deploy/cert-manager`.
- **`webhook.certManager.enabled` is `false`, but there is no Secret.** Create one with the keys `tls.crt` and `tls.key`. It is called `locust-operator-webhook-certs`, unless `fullnameOverride` was changed.

[Install with Helm](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#webhook-configuration-optional>) describes both ways to get a certificate. The flag [`--webhook-cert-wait-timeout`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#operator-binary-flags>) sets how long the operator waits.

## Helm refuses the chart

- **`values don't meet the specifications of the schema(s)`**: the values file has a key that the chart doesn't know, or a value of the wrong type or outside its limits. The error names it. Correct or delete it, see [Helm values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md>).
- **`no matches for kind "ServiceMonitor"`**: a monitor is on, but the Prometheus Operator isn't installed. Install it first, or turn the monitors off.
- **`invalid ownership metadata`** for a ServiceMonitor or for the CRD: the object was created outside this Helm release. The [upgrade notes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md>) say what to do for each.

## Answered on other pages

- [How many workers a test can have](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.worker.replicas>)
- [How to size the workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md#resource-sizing-guidelines>)
- [Which resource setting applies](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md#resource-precedence-chain>)
- [How to pass more arguments to Locust](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.extraArgs>), and which ones belong to the operator
- [How to open the web UI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md#watch-the-progress>)
- [Whether to use OpenTelemetry or the Prometheus exporter](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#choose-how-to-collect-them>)
- [Using `locust.io/v1` and `locust.io/v2` at the same time](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/v1/index.md#both-versions>)
- [What happens to old tests in an upgrade from 1.x](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md#before-you-begin>)
- [How to turn the webhooks off](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#webhook.enabled>)
