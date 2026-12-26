# Metrics & Dashboards

## OpenTelemetry Metrics & Traces

New in v2.0

Native OpenTelemetry support is available in the v2 API.

### Native OpenTelemetry Support

Locust 2.42.4 and later can export traces and metrics with OpenTelemetry, and the operator can configure this. The metrics exporter sidecar is then not deployed. The official Locust images don't contain the OpenTelemetry packages, so you need [an image of your own](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites). Without them there are no metrics at all.

### Configuring OTel

Enable OpenTelemetry in your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: otel-test
spec:
  image: registry.example.com/locust-otel:2.43.3  # Your image with the OpenTelemetry packages
  master:
    command: "--locustfile /lotest/src/test.py --host https://example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
  observability:
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"
      protocol: "grpc"
```

See [Configure OpenTelemetry integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) for detailed configuration options.

### OTel Collector Setup

For a complete observability setup, deploy an OTel Collector. Example configuration:

```yaml
# otel-collector-config.yaml
receivers:
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
      http:
        endpoint: 0.0.0.0:4318

exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
  otlphttp:
    endpoint: http://jaeger-collector:4318
    tls:
      insecure: true

service:
  pipelines:
    metrics:
      receivers: [otlp]
      exporters: [prometheus]
    traces:
      receivers: [otlp]
      exporters: [otlphttp]
```

Tip

The Helm chart includes an optional OTel Collector deployment. Enable it with `otelCollector.enabled: true`.

______________________________________________________________________

## Operator Metrics

The Go operator can expose controller-runtime metrics (disabled by default). When enabled, metrics are served on the configured port (default: 8080):

| Metric                                      | Description             |
| ------------------------------------------- | ----------------------- |
| `controller_runtime_reconcile_total`        | Total reconciliations   |
| `controller_runtime_reconcile_errors_total` | Reconciliation errors   |
| `controller_runtime_reconcile_time_seconds` | Reconciliation duration |
| `workqueue_depth`                           | Current queue depth     |
| `workqueue_adds_total`                      | Items added to queue    |

These metrics can be scraped by Prometheus using the standard `/metrics` endpoint on the operator pod.

### Enabling Operator Metrics

Enable metrics in your Helm values:

```yaml
metrics:
  enabled: true
```

Then configure Prometheus to scrape the operator:

```yaml
scrape_configs:
  - job_name: 'locust-operator'
    kubernetes_sd_configs:
      - role: pod
    relabel_configs:
      - source_labels: [__meta_kubernetes_pod_label_app_kubernetes_io_name]
        action: keep
        regex: locust-k8s-operator
      - source_labels: [__address__]
        action: replace
        regex: ([^:]+)(?::\d+)?
        replacement: $1:8080
        target_label: __address__
```

### ServiceMonitor (Prometheus Operator)

If you run the Prometheus Operator, for example through kube-prometheus-stack, the chart can create the ServiceMonitor for you:

```yaml
metrics:
  enabled: true
  serviceMonitor:
    enabled: true
    labels:
      release: kube-prometheus-stack  # The label your Prometheus selects on
```

By default, kube-prometheus-stack only picks up monitors that carry its `release` label. Set it to the name of your kube-prometheus-stack Helm release. To see what your Prometheus selects on, run:

```bash
kubectl get prometheus -A -o jsonpath='{.items[*].spec.serviceMonitorSelector}'
```

The [Helm guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#prometheus-operator-monitors) lists all settings. The section on [Locust test metrics](#scraping-tests-with-the-prometheus-operator) covers the monitors for your tests.

Missing CRDs

The chart's monitors need the Prometheus Operator CRDs. If they aren't in the cluster, `helm install` stops with `no matches for kind "ServiceMonitor" in version "monitoring.coreos.com/v1"`. Install the Prometheus Operator first, or leave the monitors off.

If you created a ServiceMonitor by hand

The docs of 2.3.1 told you to create a ServiceMonitor named `locust-operator-metrics`. The chart now creates one with the same name. If the old one is in the same namespace, Helm stops with `invalid ownership metadata`. In another namespace, the operator can be scraped twice. Delete the old one first:

```bash
kubectl delete servicemonitor locust-operator-metrics -n <namespace>
```

#### Secure metrics

With `metrics.secure: true` the operator serves metrics over HTTPS and checks every caller. The ServiceMonitor then uses `https` and sends Prometheus's service account token. Two permissions are involved:

1. The operator must be allowed to check tokens. The chart grants this when `metrics.secure` is on. It can't do so with `k8s.clusterRole.enabled: false` or `serviceAccount.create: false`. In those cases, bind the operator's service account yourself, otherwise every scrape fails with HTTP 500:

   ```bash
   kubectl create clusterrolebinding locust-operator-auth-delegator \
     --clusterrole=system:auth-delegator \
     --serviceaccount=<namespace>:<service-account>
   ```

1. Prometheus's service account must be allowed to `get` the non-resource URL `/metrics`. Without this, scrapes fail with HTTP 403. kube-prometheus-stack grants it by default.

HTTP 500 can also mean that the API server rejected the token. The operator only answers with HTTP 401 if the scrape has no bearer token.

The operator generates a self-signed certificate at startup, so the ServiceMonitor sets `insecureSkipVerify: true`. The traffic is encrypted, but Prometheus can't verify the server and still sends it the token of its service account. Whoever can impersonate the endpoint gets that token. The chart can't mount a certificate of your own yet. If this matters to you, leave `metrics.secure` off and restrict the metrics port with a NetworkPolicy.

The token is read from a file in the Prometheus pod. If your Prometheus sets `arbitraryFSAccessThroughSMs.deny: true`, it rejects this ServiceMonitor.

### Operator Metrics Queries

Useful PromQL queries for operator monitoring:

```promql
# Reconciliation rate (per second)
rate(controller_runtime_reconcile_total[5m])

# Reconciliation error rate
rate(controller_runtime_reconcile_errors_total[5m])

# Average reconciliation duration
rate(controller_runtime_reconcile_time_seconds_sum[5m]) 
  / rate(controller_runtime_reconcile_time_seconds_count[5m])

# Current workqueue depth
workqueue_depth

# Queue processing rate
rate(workqueue_adds_total[5m])
```

______________________________________________________________________

## Locust Test Metrics

Two Metrics Approaches - Choose One

The operator provides **two mutually exclusive** methods for collecting Locust test metrics:

**1. Prometheus Exporter Sidecar** (default, v1 & v2 API)

- Uses `containersol/locust_exporter` sidecar on port 9646
- Exposes Prometheus-formatted metrics
- Works with Prometheus scraping
- Documented in this section below

**2. Native OpenTelemetry** (v2 API only)

- Locust exports directly via OTLP protocol
- No sidecar container needed
- Metrics sent to OTel Collector
- See [OpenTelemetry section above](#opentelemetry-metrics-traces)

**When OTel is enabled, the exporter sidecar is NOT deployed.** All Prometheus exporter documentation below only applies to **non-OTel mode**.

### Metrics Exporter Sidecar (Non-OTel Mode)

When OpenTelemetry is **not** enabled, the operator automatically injects a Prometheus metrics exporter sidecar into the Locust master pod. This exporter scrapes Locust's built-in stats endpoint and exposes metrics in Prometheus format.

**What the Operator Creates Automatically**:

1. **Metrics Exporter Sidecar Container**:

1. Image: `containersol/locust_exporter:v0.5.2`

1. Port: 9646

1. Path: `/metrics`

1. **Kubernetes Service**: `<test-name>-master`

1. Includes metrics port 9646, named `prometheus-metrics`

1. Provides stable DNS endpoint

1. Labels: `app.kubernetes.io/managed-by: locust-k8s-operator`, `locust.io/role: master` and `performance-test-name: <test-name>`

1. **Pod Annotations** (for Prometheus auto-discovery):

   ```yaml
   prometheus.io/scrape: "true"
   prometheus.io/path: "/metrics"
   prometheus.io/port: "9646"
   ```

The operator doesn't create ServiceMonitors or PodMonitors. If your Prometheus finds its targets through those and not through annotations, see the next section.

### Scraping Tests with the Prometheus Operator

One monitor covers all tests, including those you create later. Enable one of the two in the chart:

```yaml
locustPods:
  metricsExporter:
    serviceMonitor:
      enabled: true
      labels:
        release: kube-prometheus-stack
```

```yaml
locustPods:
  metricsExporter:
    podMonitor:
      enabled: true
      labels:
        release: kube-prometheus-stack
```

Both collect the same metrics. Use the ServiceMonitor unless your Prometheus is set up for PodMonitors only. The chart refuses to enable both, because every test would be scraped twice. For the same reason, don't combine a monitor with a scrape job that follows the `prometheus.io/scrape` annotation.

Good to know:

- **Namespaces**: the monitor looks for tests in all namespaces. With `k8s.clusterRole.enabled: false` it only looks in the release namespace, like the operator.
- **Test name**: every series gets a `performance_test_name` label, so you can filter by test. Tests in different namespaces can have the same name, so filter by `namespace` as well.
- **Job label**: `job` is `locust-k8s-operator` for every test, with both monitors.
- **Interval**: the default is `15s`. A test shorter than the interval may not be scraped at all.
- **Older tests**: the monitors don't find tests that operator 2.3.1 or older created. See [Tests from before the upgrade](#tests-from-before-the-upgrade).
- **PodMonitor and init containers**: the exporter runs as a native sidecar, which is an init container with `restartPolicy: Always`. Prometheus discovers init container ports since 2.11.
- **OpenTelemetry mode**: these tests have no exporter and no metrics port, so there is nothing to scrape. Collect their metrics through your OTel Collector.

#### Tests from before the upgrade

Operator 2.3.1 and older don't set everything the monitors look for, and the operator never updates the Service or the Jobs of an existing test. What you can do depends on the monitor:

- **ServiceMonitor**: only the labels of the Service are missing. Add them yourself. The test isn't recreated, and a running load carries on. If the test name has dots, the Service name has dashes in their place:

  ```bash
  kubectl label service <test>-master -n <namespace> \
    app.kubernetes.io/managed-by=locust-k8s-operator \
    locust.io/role=master \
    performance-test-name=<test>
  ```

- **PodMonitor**: the exporter port of the pod has no name, and the pod template of a Job can't be changed. Delete the test and create it again. This starts the load again.

#### Without the chart

If you don't install the operator with the chart, create the monitor yourself:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: locust-tests
  namespace: monitoring
  labels:
    release: kube-prometheus-stack
spec:
  namespaceSelector:
    any: true
  selector:
    matchLabels:
      app.kubernetes.io/managed-by: locust-k8s-operator
      locust.io/role: master
  jobLabel: app.kubernetes.io/managed-by
  targetLabels:
    - performance-test-name
  endpoints:
    - port: prometheus-metrics
      interval: 15s
```

### Available Locust Metrics

The exporter provides these key metrics from Locust. All of them are gauges: the exporter copies the current value from Locust on each scrape.

| Metric                                 | Labels                    | Description                                      |
| -------------------------------------- | ------------------------- | ------------------------------------------------ |
| `locust_up`                            |                           | 1 if the exporter can reach Locust, otherwise 0  |
| `locust_users`                         |                           | Current number of simulated users                |
| `locust_workers_count`                 |                           | Number of workers known to the master            |
| `locust_workers_running_count`         |                           | Number of workers in the `running` state         |
| `locust_requests_fail_ratio`           |                           | Share of failed requests, from 0 to 1            |
| `locust_requests_num_requests`         | `method`, `name`          | Requests since the test started                  |
| `locust_requests_num_failures`         | `method`, `name`          | Failed requests since the test started           |
| `locust_requests_current_rps`          | `method`, `name`          | Current requests per second                      |
| `locust_requests_current_fail_per_sec` | `method`, `name`          | Current failures per second                      |
| `locust_requests_avg_response_time`    | `method`, `name`          | Average response time (ms)                       |
| `locust_requests_median_response_time` | `method`, `name`          | Median response time (ms)                        |
| `locust_requests_min_response_time`    | `method`, `name`          | Minimum response time (ms)                       |
| `locust_requests_max_response_time`    | `method`, `name`          | Maximum response time (ms)                       |
| `locust_requests_avg_content_length`   | `method`, `name`          | Average response size (bytes)                    |
| `locust_errors`                        | `method`, `name`, `error` | Occurrences of each error since the test started |

The `Aggregated` row

Locust adds a row named `Aggregated` that sums up all endpoints, and the exporter passes it on. Use `name="Aggregated"` for totals and `name!="Aggregated"` for values per endpoint. A plain `sum()` over all rows counts every request twice.

For the complete list, see the [locust_exporter documentation](https://github.com/ContainerSolutions/locust_exporter).

### Known Limitations of the Exporter

- **Percentiles stay at 0.** `locust_exporter` v0.5.2 reads the JSON keys `current_response_time_percentile_95` and `current_response_time_percentile_50`. Current Locust versions send a nested `current_response_time_percentiles` object instead, so the gauges `locust_requests_current_response_time_percentile_95` and `locust_requests_current_response_time_percentile_50` are always 0. For percentiles, use [OpenTelemetry](#opentelemetry-metrics-traces) or Locust's own report.
- **Ramp-up isn't visible in the state.** The exporter looks for the old state name `hatching`, which Locust now calls `spawning`. During ramp-up `locust_running` is therefore 0, and `locust_workers_hatching_count` is always 0. Watch `locust_users` instead.
- **Names become labels.** Request names and error texts are label values, so Prometheus stores them. Names with an ID in the URL create a new series for each ID, and a token in the URL ends up in Prometheus. Group such requests with Locust's `name=` argument.
- **At most 500 endpoints and 500 errors.** Locust doesn't send more than that to the exporter. The `Aggregated` row still counts all requests.
- **No metrics with `--headless`.** The exporter reads from Locust's web UI, and Locust doesn't start it with `--headless`. The operator doesn't pass this flag, so this only affects tests that turn it on themselves, for example in the master command.
- **The final numbers need one more scrape.** Set `autoquit.timeout` of the master to more than the scrape interval, otherwise Locust can exit before Prometheus reads them. The default is 60 seconds.

### Locust Metrics Queries

Useful PromQL queries for load test monitoring:

```promql
# Total request rate across all endpoints
sum(locust_requests_current_rps{name="Aggregated"} and on(instance) locust_users > 0)

# Failures per second
sum(locust_requests_current_fail_per_sec{name="Aggregated"} and on(instance) locust_users > 0)

# Average response time (ms). With several tests this is the plain mean of their
# averages: a test with few requests counts as much as one with many
avg(locust_requests_avg_response_time{name="Aggregated"})

# Max response time (locust_exporter exposes gauges, not histograms)
max(locust_requests_max_response_time{name="Aggregated"})

# Current active users
sum(locust_users)

# Request rate by endpoint
sum by (name, method) (
  locust_requests_current_rps{name!="Aggregated"} and on(instance) locust_users > 0
)

# Error percentage since the test started
100 * sum(locust_requests_num_failures{name="Aggregated"})
  / sum(locust_requests_num_requests{name="Aggregated"})

# The five most frequent errors
topk(5, sum(locust_errors) by (name, method, error))
```

The three rate queries leave out tests without users. Locust averages these rates up to the last request and not up to now, so they keep their last value after a test stops.

When you scrape with one of the chart's monitors, add `namespace="<namespace>"` and `performance_test_name="<test-name>"` to look at a single test. The name alone isn't unique across namespaces.

### Integration Examples

The metrics are automatically exposed by the operator-created Service and pod annotations. Simply configure your monitoring tools to discover them:

**Prometheus Operator**: Enable one of the chart's monitors, as described in [Scraping Tests with the Prometheus Operator](#scraping-tests-with-the-prometheus-operator).

**Prometheus**: Configure Kubernetes service discovery to scrape pods with `prometheus.io/scrape: "true"` annotation. The operator adds these annotations automatically - no manual configuration of individual tests needed.

**Grafana**: Connect to your Prometheus datasource and create dashboards using the PromQL queries above. Import panels from existing [Locust dashboard examples](https://grafana.com/grafana/dashboards/?search=locust).

**NewRelic**: Deploy a Prometheus agent configured to scrape Kubernetes pods with `prometheus.io/scrape: true` and forward metrics to NewRelic. See [Issue #118](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/118) for production deployment patterns.

**DataDog**: Configure the DataDog agent's Prometheus integration to auto-discover and scrape pods with `prometheus.io/*` annotations. The DataDog agent automatically finds operator-created test pods.

Production Deployment

For large-scale deployments, see [Issue #118](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/118) which documents production patterns used with thousands of tests in NewRelic and DataDog environments.
