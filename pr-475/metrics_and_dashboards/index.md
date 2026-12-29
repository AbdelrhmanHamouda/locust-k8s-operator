# Metrics

Each test has its own metrics, such as the request rate, the failures and the number of users. The operator has [metrics about its own work](<#operator-metrics>) too, which are off by default.

## Choose how to collect them

The metrics of a test leave the pods in one of two ways:

- **The Prometheus exporter** is the default and needs no change to the test. It provides Locust's own statistics, except [response time percentiles](<#known-limitations-of-the-exporter>).
- **OpenTelemetry** adds traces of the requests that `HttpUser` makes, and [percentiles in Prometheus](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md#percentiles>). It needs a collector and another Locust image. A test that uses it has no exporter.

This page is about the exporter. [Send metrics with OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>) covers the other way, including the set-up of the collector.

How to get the metrics of the exporter depends on the monitoring system:

- **Prometheus Operator**, for example with kube-prometheus-stack: turn on [a monitor of the chart](<#scraping-tests-with-the-prometheus-operator>).
- **Prometheus without it**: add [a scrape job](<#scraping-tests-without-the-prometheus-operator>).
- **New Relic and Datadog**: let the Prometheus agent or integration discover pods by the `prometheus.io/*` annotations. [Issue \#118](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues/118>) describes set-ups that run thousands of tests.

For **Grafana**, build a dashboard with the [queries below](<#locust-metrics-queries>), or start from one of the existing [Locust dashboards](<https://grafana.com/grafana/dashboards/?search=locust>).

## Locust test metrics

The operator adds the exporter `containersol/locust_exporter:v0.5.2` to the master pod. It reads the statistics from Locust's web UI and serves them on port 9646 at `/metrics`. This image only exists for amd64. On arm64 nodes, [use OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>) or set [another image](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#locustPods.metricsExporter.image>).

Prometheus can find it in two ways:

- The Service `<test-name>-master` has the port 9646 with the name `prometheus-metrics`, and the labels `app.kubernetes.io/managed-by: locust-k8s-operator`, `locust.io/role: master` and `performance-test-name: <test-name>`.
- The master pod has the annotations for discovery:

  ```yaml
  prometheus.io/scrape: "true"
  prometheus.io/path: "/metrics"
  prometheus.io/port: "9646"
  ```

### Scraping tests with the Prometheus Operator

One monitor covers all tests, including those that are created later. The operator doesn't create it, but the chart does. Turn on one of the two in the Helm values:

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

Both collect the same metrics. Use the ServiceMonitor unless Prometheus is set up for PodMonitors only. The chart refuses both together, because every test would be scraped twice. For the same reason, don't combine a monitor with a scrape job that follows the `prometheus.io/scrape` annotation.

By default, kube-prometheus-stack only picks up monitors with a `release` label that has the name of its Helm release. This command shows what a Prometheus selects on:

```bash
kubectl get prometheus -A -o jsonpath='{.items[*].spec.serviceMonitorSelector}'
```

If the Prometheus Operator isn't in the cluster, `helm install` stops with `no matches for kind "ServiceMonitor" in version "monitoring.coreos.com/v1"`. Install it first, or leave the monitors off. All settings are in the [Helm values](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#prometheus-operator-monitors>).

How the monitors behave:

- **Namespaces**: they look for tests in all namespaces. With [`k8s.clusterRole.enabled: false`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/helm-values/index.md#k8s.clusterRole.enabled>) they only look in the release namespace, like the operator.
- **Labels**: every series has a `performance_test_name` label with the name of the test. Tests in different namespaces can have the same name, so filter by `namespace` as well. `job` is `locust-k8s-operator` for every test.
- **Interval**: the default is `15s`. A test that is shorter than that may not be scraped at all.
- **PodMonitor**: the exporter runs as a native sidecar, which is an init container with `restartPolicy: Always`. Prometheus discovers the ports of init containers since 2.11.

#### Tests from before the upgrade

The monitors don't find tests that operator 2.3.1 or older created, and the operator never updates the Service or the Jobs of an existing test.

For the ServiceMonitor, only the labels of the Service are missing. Add them by hand. A running load carries on. If the name of the test has dots, the name of the Service has dashes in their place:

```bash
kubectl label service <test>-master -n <namespace> \
  app.kubernetes.io/managed-by=locust-k8s-operator \
  locust.io/role=master \
  performance-test-name=<test>
```

For the PodMonitor, the name of the exporter port is missing, and the pod template of a Job can't be changed. Delete the test and create it again, which also starts the load again.

#### Without the chart

If the operator wasn't installed with the chart, create the monitor by hand:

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

### Scraping tests without the Prometheus Operator

This job finds the master pods of running tests through their `prometheus.io/*` annotations:

```yaml
scrape_configs:
  - job_name: 'locust-tests'
    scrape_interval: 15s
    kubernetes_sd_configs:
      - role: pod
    relabel_configs:
      # Only running pods of tests. Other pods can have the annotation too, and
      # the pod of a finished test stays
      - source_labels:
          - __meta_kubernetes_pod_label_performance_test_name
          - __meta_kubernetes_pod_annotation_prometheus_io_scrape
          - __meta_kubernetes_pod_phase
        action: keep
        regex: .+;true;Running
      - source_labels:
          - __address__
          - __meta_kubernetes_pod_annotation_prometheus_io_port
        regex: (.+):\d+;(\d+)
        replacement: $1:$2
        target_label: __address__
      - source_labels: [__meta_kubernetes_namespace]
        target_label: namespace
      - source_labels: [__meta_kubernetes_pod_label_performance_test_name]
        target_label: performance_test_name
```

The service account of Prometheus must be allowed to `get`, `list` and `watch` pods in all namespaces.

### Available Locust metrics

The exporter provides these metrics, among others. All of them are gauges, because the exporter copies the current value from Locust on each scrape. The [documentation of the exporter](<https://github.com/ContainerSolutions/locust_exporter>) has the complete list.

| Metric | Labels | Description |
| --- | --- | --- |
| `locust_up` |  | 1 if the exporter can reach Locust, otherwise 0 |
| `locust_users` |  | Current number of simulated users |
| `locust_workers_count` |  | Number of workers known to the master |
| `locust_workers_running_count` |  | Number of workers in the `running` state |
| `locust_requests_fail_ratio` |  | Share of failed requests, from 0 to 1 |
| `locust_requests_num_requests` | `method`, `name` | Requests since the test started |
| `locust_requests_num_failures` | `method`, `name` | Failed requests since the test started |
| `locust_requests_current_rps` | `method`, `name` | Current requests per second |
| `locust_requests_current_fail_per_sec` | `method`, `name` | Current failures per second |
| `locust_requests_avg_response_time` | `method`, `name` | Average response time (ms) |
| `locust_requests_median_response_time` | `method`, `name` | Median response time (ms) |
| `locust_requests_min_response_time` | `method`, `name` | Minimum response time (ms) |
| `locust_requests_max_response_time` | `method`, `name` | Maximum response time (ms) |
| `locust_requests_avg_content_length` | `method`, `name` | Average response size (bytes) |
| `locust_errors` | `method`, `name`, `error` | Occurrences of each error since the test started |

> [!WARNING]
>
> **The `Aggregated` row**
>
> Locust adds a row named `Aggregated` that sums up all endpoints, so a plain `sum()` over all rows counts every request twice. Use `name="Aggregated"` for totals and `name!="Aggregated"` for values per endpoint.

### Locust metrics queries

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

To look at a single test, add `namespace="<namespace>"` and `performance_test_name="<test-name>"`. Both labels are there with the monitors of the chart and with the scrape job above.

### Known limitations of the exporter

- **Percentiles stay at 0.** `locust_exporter` v0.5.2 reads the JSON keys `current_response_time_percentile_95` and `current_response_time_percentile_50`. Current versions of Locust send a nested `current_response_time_percentiles` object instead, so the gauges `locust_requests_current_response_time_percentile_95` and `locust_requests_current_response_time_percentile_50` are always 0. For percentiles, use [OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md#percentiles>) or Locust's own report.
- **The ramp-up isn't visible in the state.** The exporter looks for the old state name `hatching`, which Locust now calls `spawning`. During the ramp-up `locust_running` is therefore 0, and `locust_workers_hatching_count` is always 0. Watch `locust_users` instead.
- **Names become labels.** Prometheus stores request names and error texts as label values. Names with an ID in the URL create a new series for each ID, and a token in the URL ends up in Prometheus. Group such requests with Locust's `name=` argument.
- **At most 500 endpoints and 500 errors.** Locust doesn't send more than that to the exporter. The `Aggregated` row still counts all requests.
- **No metrics with `--headless`.** The exporter reads from Locust's web UI, which Locust doesn't start with `--headless`. The operator doesn't pass this option, so this only affects tests that set it themselves, for example in the command of the master.
- **The final numbers need one more scrape.** Set [`autoquit.timeout`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#spec.master.autoquit.timeout>) to more than the scrape interval, otherwise Locust can exit before Prometheus reads them. The default is 60 seconds.

## Operator metrics

The operator can serve the metrics of its controllers at `/metrics`, by default on port 8080. Turn them on in the Helm values:

```yaml
metrics:
  enabled: true
```

These are the most useful ones:

| Metric | Description |
| --- | --- |
| `controller_runtime_reconcile_total` | Total reconciliations |
| `controller_runtime_reconcile_errors_total` | Reconciliation errors |
| `controller_runtime_reconcile_time_seconds` | Reconciliation duration |
| `workqueue_depth` | Current queue depth |
| `workqueue_adds_total` | Items added to queue |

### ServiceMonitor (Prometheus Operator)

With the Prometheus Operator, let the chart create the ServiceMonitor:

```yaml
metrics:
  enabled: true
  serviceMonitor:
    enabled: true
    labels:
      release: kube-prometheus-stack  # The label that Prometheus selects on
```

### Scrape job

Without the Prometheus Operator, add a scrape job:

```yaml
scrape_configs:
  - job_name: 'locust-operator'
    kubernetes_sd_configs:
      - role: pod
    relabel_configs:
      # The port name excludes the collector of the chart, which has the same label
      - source_labels:
          - __meta_kubernetes_pod_label_app_kubernetes_io_name
          - __meta_kubernetes_pod_container_port_name
        action: keep
        regex: locust-k8s-operator;metrics
```

### Operator metrics queries

```promql
# Reconciliation rate (per second)
rate(controller_runtime_reconcile_total[5m])

# Reconciliation error rate
rate(controller_runtime_reconcile_errors_total[5m])

# Average reconciliation duration
rate(controller_runtime_reconcile_time_seconds_sum[5m]) 
  / rate(controller_runtime_reconcile_time_seconds_count[5m])

# Current workqueue depth
workqueue_depth{job="locust-operator-metrics"}

# Queue processing rate
rate(workqueue_adds_total{job="locust-operator-metrics"}[5m])
```

The kubelet also has `workqueue` metrics, so the last two queries need the filter. With the ServiceMonitor of the chart, `job` is the name of the metrics Service, by default `locust-operator-metrics`. With the scrape job above it is `locust-operator`. `workqueue_depth` only appears once the operator has handled a test.

### Secure metrics

With `metrics.secure: true` the operator serves the metrics over HTTPS and checks every caller. The ServiceMonitor then uses `https` and sends the service account token of Prometheus. This needs two permissions:

1. The operator must be allowed to check tokens. The chart grants this, except with `k8s.clusterRole.enabled: false` or `serviceAccount.create: false`. In these cases, bind the service account of the operator by hand, otherwise every scrape fails with HTTP 500:

   ```bash
   kubectl create clusterrolebinding locust-operator-auth-delegator \
     --clusterrole=system:auth-delegator \
     --serviceaccount=<namespace>:<service-account>
   ```
2. The service account of Prometheus must be allowed to `get` the non-resource URL `/metrics`. Without this, scrapes fail with HTTP 403. kube-prometheus-stack grants it by default.

HTTP 500 can also mean that the API server rejected the token. The operator only answers with HTTP 401 if the scrape has no bearer token.

The operator generates a self-signed certificate at startup, so the ServiceMonitor sets `insecureSkipVerify: true`. The traffic is encrypted, but Prometheus can't verify the server and still sends it the token of its service account. Whoever can impersonate the endpoint gets that token. The chart can't mount another certificate yet. Where this matters, leave `metrics.secure` off and restrict the metrics port with a NetworkPolicy.

Prometheus reads the token from a file in its pod. With `arbitraryFSAccessThroughSMs.deny: true` it rejects this ServiceMonitor.
