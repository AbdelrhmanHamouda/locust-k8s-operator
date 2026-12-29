# LocustTest

A `LocustTest` describes one load test. This page lists the fields of its `spec` in version `locust.io/v2`, in the order of the YAML. What the operator reports back is on [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>).

The resource belongs to a namespace, and its short name is `lotest`. The older version `locust.io/v1` is deprecated and has [a page of its own](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/v1/index.md>).

The operator reads the `spec` once, when it creates the Jobs. [Later changes are ignored](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md#immutable-tests>), so delete the test and create it again to change it.

## Example

These are the fields that most tests need. Only `image`, `master.command`, `worker.command` and `worker.replicas` are required.

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  # Every Job and pod starts with it
  name: checkout
spec:
  # For the master and the workers
  image: locustio/locust:2.48.0

  master:
    # The operator adds --master and more
    command: >-
      --locustfile /lotest/src/checkout_test.py
      --host https://staging.example.com
      --users 1000 --spawn-rate 50 --run-time 10m
    # Replaces the defaults from the Helm values
    resources:
      requests: {cpu: 100m, memory: 256Mi}
      limits: {cpu: 500m, memory: 512Mi}
    # Seconds from the end of the load
    autoquit:
      timeout: 120

  worker:
    command: --locustfile /lotest/src/checkout_test.py
    # 1 to 500
    replicas: 10
    resources:
      requests: {cpu: 500m, memory: 512Mi}
      limits: {cpu: "1", memory: 1Gi}

  testFiles:
    # Mounted at /lotest/src
    configMapRef: checkout-test
    # Python files that the test script imports
    libConfigMapRef: checkout-lib

  scheduling:
    nodeSelector:
      node-type: performance
    tolerations:
      - key: dedicated
        operator: Equal
        value: performance
        effect: NoSchedule

  env:
    # Each key becomes a variable
    configMapRefs:
      - name: checkout-config
    # The key TOKEN becomes API_TOKEN
    secretRefs:
      - name: api-credentials
        prefix: API_
    variables:
      - name: LOG_LEVEL
        value: INFO

  volumes:
    - name: test-data
      persistentVolumeClaim:
        claimName: test-data
  volumeMounts:
    # master, worker or both
    - name: test-data
      mountPath: /data
      target: worker

  # The test fails if one of them is exceeded
  thresholds:
    p95: 500ms
    p99: 1.5s
    failureRatio: "1%"
```

All fields, each with a link to its entry:

- [`metadata.name`](<#metadata.name>)
- [`image`](<#spec.image>), [`imagePullPolicy`](<#spec.imagePullPolicy>), [`imagePullSecrets`](<#spec.imagePullSecrets>)
- [`master`](<#spec.master>): [`command`](<#spec.master.command>), [`resources`](<#spec.master.resources>), [`labels`](<#spec.master.labels>), [`annotations`](<#spec.master.annotations>), [`autostart`](<#spec.master.autostart>), [`autoquit`](<#spec.master.autoquit>), [`extraArgs`](<#spec.master.extraArgs>)
- [`worker`](<#spec.worker>): [`command`](<#spec.worker.command>), [`replicas`](<#spec.worker.replicas>), [`resources`](<#spec.worker.resources>), [`labels`](<#spec.worker.labels>), [`annotations`](<#spec.worker.annotations>), [`extraArgs`](<#spec.worker.extraArgs>), [`startup`](<#spec.worker.startup>)
- [`testFiles`](<#spec.testFiles>): [`configMapRef`](<#spec.testFiles.configMapRef>), [`libConfigMapRef`](<#spec.testFiles.libConfigMapRef>), [`srcMountPath`](<#spec.testFiles.srcMountPath>), [`libMountPath`](<#spec.testFiles.libMountPath>)
- [`scheduling`](<#spec.scheduling>): [`affinity`](<#spec.scheduling.affinity>), [`tolerations`](<#spec.scheduling.tolerations>), [`nodeSelector`](<#spec.scheduling.nodeSelector>), [`runtimeClassName`](<#spec.scheduling.runtimeClassName>)
- [`env`](<#spec.env>): [`configMapRefs`](<#spec.env.configMapRefs>), [`secretRefs`](<#spec.env.secretRefs>), [`variables`](<#spec.env.variables>), [`secretMounts`](<#spec.env.secretMounts>)
- [`volumes`](<#spec.volumes>)
- [`volumeMounts`](<#spec.volumeMounts>): [`name`](<#spec.volumeMounts.name>), [`mountPath`](<#spec.volumeMounts.mountPath>), [`subPath`](<#spec.volumeMounts.subPath>), [`readOnly`](<#spec.volumeMounts.readOnly>), [`target`](<#spec.volumeMounts.target>)
- [`security`](<#spec.security>): [`podSecurityContext`](<#spec.security.podSecurityContext>), [`containerSecurityContext`](<#spec.security.containerSecurityContext>)
- [`observability.openTelemetry`](<#spec.observability.openTelemetry>): [`enabled`](<#spec.observability.openTelemetry.enabled>), [`endpoint`](<#spec.observability.openTelemetry.endpoint>), [`protocol`](<#spec.observability.openTelemetry.protocol>), [`insecure`](<#spec.observability.openTelemetry.insecure>), [`extraEnvVars`](<#spec.observability.openTelemetry.extraEnvVars>)
- [`thresholds`](<#spec.thresholds>): [`p50`](<#spec.thresholds.p50>), [`p95`](<#spec.thresholds.p95>), [`p99`](<#spec.thresholds.p99>), [`failureRatio`](<#spec.thresholds.failureRatio>)

`kubectl` has a short version of the same for the installed version of the operator. The path is that of the heading, for example `kubectl explain locusttest.spec.master.autoquit`.

## Check a manifest without a cluster

The fields are also available as a [JSON schema](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/schemas/locusttest-v2.json>) with a fixed address. It covers a whole manifest of version `locust.io/v2` and reports unknown fields.

Editors that use the YAML language server, such as VS Code with the YAML extension from Red Hat, check the file and suggest fields if it starts with this line:

```text
# yaml-language-server: $schema=https://abdelrhmanhamouda.github.io/locust-k8s-operator/schemas/locusttest-v2.json
```

In a pipeline, [kubeconform](<https://github.com/yannh/kubeconform>) checks it along with other Kubernetes manifests:

```bash
kubeconform -strict -summary \
  -schema-location default \
  -schema-location 'https://abdelrhmanhamouda.github.io/locust-k8s-operator/schemas/{{.ResourceKind}}-{{.ResourceAPIVersion}}.json' \
  checkout.yaml
```

The schema belongs to the latest release and can't express every rule, for example that a response time limit is at least `1ms`. The API server of a cluster with the operator checks the rest with `kubectl create --dry-run=server -f checkout.yaml`.

## Name and image

### `metadata.name`

String. Required. At most 56 characters.

The Jobs, the pods and the Service of the test start with this name. The limit leaves room for `-worker`, because Kubernetes allows 63 characters.

Start the name with a letter. Older versions of Kubernetes refuse a Service whose name starts with a digit, and the test then fails with [`ResourceInvalid`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#ResourceInvalid>).

With `kubectl create`, `metadata.generateName` works instead. Kubernetes adds five characters to it, so at most 51 are allowed.

Dots become dashes in these names, so `team.api` and `team-api` can't exist in the same namespace at the same time. The second one fails with [`NameConflict`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md#NameConflict>).

### `spec.image`

String. Required.

The container image for the master and the workers, for example `locustio/locust:2.48.0`. Build one from it if the test needs more Python packages.

### `spec.imagePullPolicy`

String. Optional, default `IfNotPresent`. One of `Always`, `IfNotPresent` and `Never`.

### `spec.imagePullSecrets`

List of names. Optional.

The Secrets with the login for a private registry, each as `- name: <secret>`. See [Use a private registry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md>).

## `spec.master`

Object. Required.

The master hands out the work and collects the results. It is always a single pod.

### `spec.master.command`

String. Required.

The options of Locust, for example `--locustfile /lotest/src/test.py --host https://example.com`. The operator appends what a distributed test needs: `--master`, `--master-port=5557`, `--expect-workers` with the number of workers, `--enable-rebalancing` and `--only-summary`, and by default `--autostart` and `--autoquit 60`.

The length of the test is set with `--run-time`, for example `--run-time 10m`. Without it or a load shape, the load doesn't end on its own, and neither does the test.

#### Quoting in `command`

The command of the master and that of the workers are split into arguments at whitespace. Put an argument that contains spaces in single or double quotes, for example `--tags "smoke test"` or `--tags="smoke test"`. The quotes are removed.

A quote only has this effect at the start of an argument or directly after a `=`. Anywhere else it is an ordinary character, so `don't` and `{"user":"a"}` are passed on unchanged. JSON that contains spaces needs quotes around it: `--payload '{"user": "a"}'`.

There is no shell: backslashes and `#` are passed on as they are. If a quote is not closed, quotes are kept as ordinary characters and the command is split at whitespace only. To pass an argument with no splitting at all, use [`extraArgs`](<#spec.master.extraArgs>).

### `spec.master.resources`

[ResourceRequirements](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#ResourceRequirements>) of Kubernetes. Optional, default from the Helm values.

The CPU and memory of the Locust container. If set, it replaces the Helm values [`locustPods.masterResources`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.masterResources>) and [`locustPods.resources`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.resources>) completely, so a test with only `requests` has no limits. See [the order in which they apply](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md#resource-precedence-chain>).

### `spec.master.labels`

Map of strings. Optional.

More labels for the master pod.

#### Reserved labels

The operator sets `performance-test-name`, `performance-test-pod-name` and `managed-by` on every pod, and `locust.io/test-uid` on the master pod. It relies on them, so it ignores other values for these keys.

> [!WARNING]
>
> **Caveat: the `app` label**
>
> Every pod of a test also gets the label `app: <test-name>` on purpose, to select the pods by the name of the test. A Service in the same namespace that selects on that value then sends traffic to the Locust pods too. These requests fail with `Connection refused`.

Give the test another name than the application, or set another `app` value in the `labels` of the master and the worker. If this should change, please [open an issue](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues>).

### `spec.master.annotations`

Map of strings. Optional.

More annotations for the master pod. A test with [thresholds](<#spec.thresholds>) can't use `locust.io/thresholds` and `locust.io/thresholds-script`.

### `spec.master.autostart`

Boolean. Optional, default `true`.

Starts the load when all workers have connected. With `false`, Locust waits until somebody starts the load in the [web UI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md#watch-the-progress>). It doesn't check that all workers have connected, so look at the number of workers in the web UI first.

Such a test doesn't end by itself. See [The load has stopped, but the test stays Running](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#how-do-i-control-a-test-from-the-web-ui>) for how to end it.

### `spec.master.autoquit`

Object. Optional, default `{enabled: true, timeout: 60}`.

Ends Locust some time after `--run-time` or the load shape is over, which ends the test. **Stop** in the web UI doesn't trigger it, except in a test with a load shape. It is ignored if `autostart` is `false`, because Locust only accepts it together with `--autostart`. It still applies if `--autostart` is in `command` or `extraArgs`.

### `spec.master.autoquit.enabled`

Boolean. Optional, default `true`.

With `false`, Locust keeps running after the load has stopped, and the test stays `Running`.

### `spec.master.autoquit.timeout`

Integer. Optional, default `60`. At least 0.

The number of seconds between the end of `--run-time` or of the load shape and the end of Locust. The web UI and the metrics stay available for that time, so keep it longer than the [scrape interval of Prometheus](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md#known-limitations-of-the-exporter>). A pipeline that needs neither of them can use a small value.

### `spec.master.extraArgs`

List of strings. Optional.

More arguments for Locust. They are appended after `command` and the options of the operator, and each item is passed on as it is:

```yaml
spec:
  master:
    extraArgs:
      - "--loglevel"
      - "DEBUG"
```

A common one is [`--expect-workers-max-wait`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#if-some-workers-never-join>), which makes the master give up when workers are missing. The operator doesn't set it.

> [!WARNING]
>
> **Options that belong to the operator**
>
> Don't set `--master`, `--worker`, `--master-host`, `--master-port`, `--expect-workers`, `--autostart`, `--autoquit`, `--otel`, `--enable-rebalancing` or `--only-summary`, because a value given here overrides that of the operator.

## `spec.worker`

Object. Required.

The workers send the requests.

### `spec.worker.command`

String. Required.

The options of Locust for each worker, usually only `--locustfile /lotest/src/test.py`. The operator appends `--worker`, `--master-port=5557` and `--master-host`. The same rules for [quotes](<#quoting-in-command>) apply as for the master.

### `spec.worker.replicas`

Integer. Required. 1 to 500.

The number of worker pods. The master starts the load when all of them have connected. [Scale workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md>) shows how to find the right number.

If 500 workers are not enough, run several LocustTests against the same target, each of which generates its own load. Or give each worker more users with `--users` and `--spawn-rate` in `master.command`.

### `spec.worker.resources`

[ResourceRequirements](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#ResourceRequirements>) of Kubernetes. Optional, default from the Helm values.

The CPU and memory of each worker. It works like [`spec.master.resources`](<#spec.master.resources>), with the Helm value [`locustPods.workerResources`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.workerResources>).

### `spec.worker.labels`

Map of strings. Optional.

More labels for the worker pods, except the [reserved ones](<#reserved-labels>).

### `spec.worker.annotations`

Map of strings. Optional.

More annotations for the worker pods.

### `spec.worker.extraArgs`

List of strings. Optional.

More arguments for Locust on the workers, with the same rules as [`spec.master.extraArgs`](<#spec.master.extraArgs>).

### `spec.worker.startup`

Object. Optional.

When the workers start. See [Start workers after the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>).

### `spec.worker.startup.policy`

String. Optional, default `Parallel`. One of `Parallel` and `MasterReady`.

`Parallel` starts the workers together with the master. `MasterReady` starts them once the master accepts connections, and needs a master that listens on port 5557.

### `spec.worker.startup.timeout`

Duration. Optional, default `5m`. Above 0, and only together with the policy `MasterReady`.

How long the workers wait for the master, counted from the start of the master container. When it has passed, the workers start even if the master isn't ready.

## `spec.testFiles`

Object. Optional.

The test script and its libraries. Leave it out if they are in the image.

### `spec.testFiles.configMapRef`

String. Optional.

The name of the ConfigMap with the test script. Each key becomes a file in [`srcMountPath`](<#spec.testFiles.srcMountPath>).

### `spec.testFiles.libConfigMapRef`

String. Optional.

The name of a ConfigMap with Python files that the test script can `import`. The operator sets `PYTHONPATH` to [`libMountPath`](<#spec.testFiles.libMountPath>) for this, which replaces a `PYTHONPATH` from the image or from `env.configMapRefs`. To keep that one, set the whole path in [`env.variables`](<#spec.env.variables>).

### `spec.testFiles.srcMountPath`

String. Optional, default `/lotest/src`.

The directory for the files of `configMapRef`.

### `spec.testFiles.libMountPath`

String. Optional, default `/opt/locust/lib`.

The directory for the files of `libConfigMapRef`. It is only on the `PYTHONPATH` if `libConfigMapRef` is set.

## `spec.scheduling`

Object. Optional.

On which nodes the master and the workers run. [Choose the nodes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md>) has an example for each field.

### `spec.scheduling.affinity`

[Affinity](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#Affinity>) of Kubernetes. Optional.

It has no effect if the Helm value [`locustPods.affinityInjection`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.affinityInjection>) is `false`.

### `spec.scheduling.tolerations`

List of [tolerations](<https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/>) of Kubernetes. Optional.

They have no effect if the Helm value [`locustPods.tolerationsInjection`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.tolerationsInjection>) is `false`.

### `spec.scheduling.nodeSelector`

Map of strings. Optional.

The labels that a node must have.

### `spec.scheduling.runtimeClassName`

String. Optional, default from the Helm value [`locustPods.runtimeClassName`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.runtimeClassName>). A DNS subdomain of at most 253 characters, or `""`.

Runs the pods in a sandbox such as gVisor or Kata. The [RuntimeClass](<https://kubernetes.io/docs/concepts/containers/runtime-class/>) must already exist in the cluster:

```yaml
spec:
  scheduling:
    runtimeClassName: gvisor
```

Without the field, the pods get the default of the operator. `""` opts out of that default and uses the default runtime of the cluster. The default therefore doesn't enforce anything: whoever creates a test can override it. To make a sandbox mandatory, [use a policy engine](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md>).

## `spec.env`

Object. Optional.

Environment variables for the master and the workers, and files from Secrets. [Inject secrets](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md>) has an example for each field.

### `spec.env.configMapRefs`

List of objects. Optional.

ConfigMaps of which each key becomes an environment variable.

### `spec.env.configMapRefs.name`

String. Required.

The name of the ConfigMap.

### `spec.env.configMapRefs.prefix`

String. Optional.

Text in front of the name of each variable, for example `APP_`.

### `spec.env.secretRefs`

List of objects. Optional.

Secrets of which each key becomes an environment variable.

### `spec.env.secretRefs.name`

String. Required.

The name of the Secret.

### `spec.env.secretRefs.prefix`

String. Optional.

Text in front of the name of each variable.

### `spec.env.variables`

List of [EnvVar](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#EnvVar>) of Kubernetes. Optional.

Single environment variables, with a value or a reference to a key of a ConfigMap or Secret. They win over variables with the same name from anywhere else.

### `spec.env.secretMounts`

List of objects. Optional.

Secrets that are mounted as files, for example certificates.

### `spec.env.secretMounts.name`

String. Required.

The name of the Secret.

### `spec.env.secretMounts.mountPath`

String. Required. Not one of the [reserved paths](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md#reserved-mount-paths>).

The directory for the files.

### `spec.env.secretMounts.readOnly`

Boolean. Optional, default `true`.

## `spec.volumes`

List of [Volume](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#Volume>) of Kubernetes. Optional.

More volumes for the pods. [Some names are reserved](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md#reserved-volume-names>). A pod only gets the volumes that one of its [`volumeMounts`](<#spec.volumeMounts>) names.

## `spec.volumeMounts`

List of objects. Optional.

Where the volumes are mounted, and in which pods. Besides `target`, each entry takes the fields of a [VolumeMount](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#VolumeMount>) of Kubernetes, of which the usual ones follow. See [Mount volumes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md>).

### `spec.volumeMounts.name`

String. Required.

The name of a volume in [`spec.volumes`](<#spec.volumes>).

### `spec.volumeMounts.mountPath`

String. Required. Not one of the [reserved paths](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md#reserved-mount-paths>).

The path in the container.

### `spec.volumeMounts.subPath`

String. Optional.

A path within the volume, to mount only that part of it.

### `spec.volumeMounts.readOnly`

Boolean. Optional, default `false`.

### `spec.volumeMounts.target`

String. Optional, default `both`. One of `master`, `worker` and `both`.

The pods that get the mount.

## `spec.security`

Object. Optional.

The security contexts of the pods. [Harden the pods](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md>) explains the defaults and has examples.

### `spec.security.podSecurityContext`

[PodSecurityContext](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#PodSecurityContext>) of Kubernetes. Optional, default `seccompProfile: {type: RuntimeDefault}`.

Applies to all containers of the pod. It replaces the default completely, so repeat `seccompProfile` if it is still needed. On OpenShift, leave it unset or make it comply with the SCC.

### `spec.security.containerSecurityContext`

[SecurityContext](<https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/#SecurityContext>) of Kubernetes. Optional.

Applies to the Locust container of each pod.

## `spec.observability`

Object. Optional. Its only field is `openTelemetry`.

### `spec.observability.openTelemetry`

Object. Optional.

Lets Locust send metrics and traces to an OpenTelemetry Collector. The pod then has no metrics exporter. See [Send metrics with OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>).

### `spec.observability.openTelemetry.enabled`

Boolean. Optional, default `false`.

Adds the option `--otel` to Locust, which needs an [image with the OpenTelemetry packages](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md#prerequisites>).

### `spec.observability.openTelemetry.endpoint`

String. Required if `enabled` is `true`.

The URL of the collector, for example `http://otel-collector:4317`.

### `spec.observability.openTelemetry.protocol`

String. Optional, default `grpc`. One of `grpc` and `http/protobuf`.

### `spec.observability.openTelemetry.insecure`

Boolean. Optional, default `false`.

Connects without TLS. It only applies to `grpc` and an endpoint without a scheme, because `http://` and `https://` already decide it.

### `spec.observability.openTelemetry.extraEnvVars`

Map of strings. Optional.

More environment variables for OpenTelemetry. By default, `OTEL_SERVICE_NAME` is the name of the test, and `OTEL_RESOURCE_ATTRIBUTES` starts with `service.namespace=<namespace>`.

## `spec.thresholds`

Object. Optional. At least one of its fields has to be set.

Limits for the results of all requests together. The test fails if one is exceeded, and a value that is equal to its limit passes. [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) explains what else makes such a test fail.

It needs Locust 2.11.0 or later and a `-f` or `--locustfile` argument in `master.command` or `master.extraArgs`. The test only succeeds if the operator could read its results from the master pod.

Some names are taken: the volume `locust-operator`, paths below `/locust-operator`, and the annotations `locust.io/thresholds` and `locust.io/thresholds-script` on the master.

### `spec.thresholds.p50`

Duration in `h`, `m`, `s` or `ms`. Optional. At least `1ms`.

The limit for the median response time, for example `200ms`.

### `spec.thresholds.p95`

Duration in `h`, `m`, `s` or `ms`. Optional. At least `1ms`.

The limit for the 95<sup>th</sup> percentile of the response time, for example `500ms`.

### `spec.thresholds.p99`

Duration in `h`, `m`, `s` or `ms`. Optional. At least `1ms`.

The limit for the 99<sup>th</sup> percentile of the response time, for example `1.5s`.

### `spec.thresholds.failureRatio`

String. Optional. `0%` to `100%` with up to 4 decimals, and with the `%` sign.

The limit for the share of requests that failed, for example `0.5%`. Without it, failed requests alone don't fail the test.

## Moved to other pages

Older links to this page lead here.

- [Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>): phases, conditions, results, events and the columns of `kubectl get`
- [LocustTest v1](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/v1/index.md>): the deprecated version `locust.io/v1`
- [Flags of the operator](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#operator-binary-flags>) and its environment variables
