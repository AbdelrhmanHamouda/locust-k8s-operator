---
title: Send metrics with OpenTelemetry
description: Send traces and metrics of a Locust load test on Kubernetes to an OpenTelemetry Collector, and query requests, failures and percentiles in Prometheus.
---

# Send metrics with OpenTelemetry

Locust can send traces and metrics of a test to an OpenTelemetry Collector, which passes them on to Prometheus, Jaeger, Tempo or another backend. This replaces the metrics exporter that the operator otherwise adds to every test.

| | OpenTelemetry | Metrics exporter (default) |
|--------|---------------|-----------------|
| Traces | Yes | No |
| Metrics | Yes | Yes |
| Response time percentiles in Prometheus | [Yes](#percentiles) | No |
| Extra container in the master pod | No | Yes |
| Needs | A collector and an image with the OpenTelemetry packages | Prometheus |
| `locust.io/v1` | No | Yes |

Use the [metrics exporter](../../metrics_and_dashboards.md#locust-test-metrics) unless traces or percentiles are needed.

## Use an image with the OpenTelemetry packages { #prerequisites }

`locustio/locust-otel:2.48.0` contains them. For tests that need more packages, build an image from that one.

The `locustio/locust` images don't contain them. Locust then logs `OpenTelemetry SDK is not installed` and runs the test without telemetry, and there are no metrics at all, because the operator doesn't add the metrics exporter when OpenTelemetry is on. Versions before 2.42.4 don't know the `--otel` option and exit with an error.

## Set up a collector { #otel-collector-setup }

Skip this if the cluster has one. This configuration receives the data over OTLP, offers the metrics to Prometheus on port 8889 and sends the traces to Jaeger:

```yaml
# otel-collector-config.yaml
extensions:
  health_check:  # The probes of the chart's collector need it
    endpoint: 0.0.0.0:13133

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
    metric_expiration: 2m  # Or a deleted test seems to run for 5 more minutes
  otlp_http:  # Before version 0.144 of the collector: otlphttp
    endpoint: http://jaeger-collector:4318
    tls:
      insecure: true

service:
  extensions: [health_check]
  pipelines:
    metrics:
      receivers: [otlp]
      exporters: [prometheus]
    traces:
      receivers: [otlp]
      exporters: [otlp_http]
```

The Helm chart can [deploy a collector](../../reference/helm-values.md#opentelemetry-collector-optional), but where it sends the data has to be configured in `otelCollector.config`. The configuration above fits there as well. The address of this collector is `http://locust-operator-otel-collector.locust-system:4317`. Its Service only has the OTLP ports. For the Prometheus exporter above, add another Service:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: otel-collector-prometheus
  namespace: locust-system  # The namespace of the collector
  labels:
    app.kubernetes.io/component: otel-collector
spec:
  selector:
    app.kubernetes.io/component: otel-collector
  ports:
    - name: prometheus
      port: 8889
```

Check that the collector can be reached from the namespace of the test:

```bash
kubectl run debug --image=busybox --rm -it -- nc -zv otel-collector.monitoring 4317
```

It prints a line such as `otel-collector.monitoring (10.0.1.5:4317) open`.

## Turn it on for a test { #step-2-configure-in-locusttest-cr }

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust-otel:2.48.0  # Contains the OpenTelemetry packages
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 5
  observability:
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"
      protocol: "grpc"  # Or "http/protobuf"
      extraEnvVars:
        OTEL_METRIC_EXPORT_INTERVAL: "5000"  # Milliseconds
        OTEL_LOGS_EXPORTER: "none"           # Remove this if the collector has a pipeline for logs
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"
```

The operator adds `--otel` to the commands of the master and the workers, sets the variables, and leaves out the metrics exporter and its port 9646.

### Endpoint and protocol

| Collector | Endpoint | Example |
|----------|-----------------|---------|
| In the same namespace | `http://<service-name>:<port>` | `http://otel-collector:4317` |
| In another namespace | `http://<service-name>.<namespace>:<port>` | `http://otel-collector.monitoring:4317` |
| Outside the cluster | `https://<hostname>:<port>` | `https://otel.example.com:4317` |

The scheme decides about TLS: `http://` means no TLS, and `https://` means TLS. For an endpoint without a scheme, `insecure: true` turns TLS off, which only works with `grpc`. For `http/protobuf`, use the HTTP port of the collector, usually 4318.

### Variables

- `OTEL_METRIC_EXPORT_INTERVAL` is the time between two exports. The default is a minute, which is too long to see anything of a short test. Prometheus should scrape at a multiple of this time, for example every 15 seconds, otherwise `rate()` goes up and down under a steady load.
- `OTEL_RESOURCE_ATTRIBUTES` adds attributes to all data of the test, as `key=value` pairs separated by commas.
- `OTEL_SERVICE_NAME` replaces the service name.

By default, `service.name` is the name of the LocustTest and `service.namespace` its namespace. To change the second one, set it in the attributes, for example `OTEL_RESOURCE_ATTRIBUTES: "service.namespace=shop"`.

### Check the variables { #step-3-deploy-and-verify }

```bash
kubectl get pod -l performance-test-name=checkout -o yaml | grep -A1 OTEL_
```

| Variable | Value |
|----------|-------|
| `OTEL_TRACES_EXPORTER` | `otlp` |
| `OTEL_METRICS_EXPORTER` | `otlp` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | The endpoint |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` or `http/protobuf` |
| `OTEL_EXPORTER_OTLP_INSECURE` | `true`, only if `insecure` is set |
| `OTEL_METRIC_EXPORT_INTERVAL` | `5000` |
| `OTEL_LOGS_EXPORTER` | `none` |
| `OTEL_SERVICE_NAME` | `checkout` |
| `OTEL_RESOURCE_ATTRIBUTES` | `service.namespace=<namespace>`, then the attributes from the test |

## Find the traces

In Jaeger or Tempo, filter by the service name `checkout`, or by resource attributes such as `service.namespace=<namespace>`, `environment=staging` and `team=platform`.

For tests with many requests, send only a part of the traces. How much telemetry costs depends on its volume, the sampling rate and the distance to the collector:

```yaml
spec:
  observability:
    openTelemetry:
      extraEnvVars:
        OTEL_TRACES_SAMPLER: "traceidratio"
        OTEL_TRACES_SAMPLER_ARG: "0.1"  # 10% of the traces
```

## Query the metrics in Prometheus { #step-4-query-traces-and-metrics }

| Metric | Name in Prometheus | Labels |
|--------|--------------------|--------|
| `locust.client.duration`, from Locust 2.44.2 on | `locust_client_duration_seconds` | `name` is the endpoint. Each pod reports at most 20 of them, the others together. `error_type` is only set for failed requests |
| `locust.users.count`, from Locust 2.47.0 on | `locust_users_count` | `user_class` |

Older versions only export `http.client.duration`, which has no endpoint.

The label `job` is `<namespace>/<test-name>`:

```promql
# Requests per second for each endpoint
sum by (name) (rate(locust_client_duration_seconds_count{job="default/checkout"}[1m]))

# Share of failed requests, empty if none has failed
sum(rate(locust_client_duration_seconds_count{job="default/checkout", error_type!=""}[1m]))
  / sum(rate(locust_client_duration_seconds_count{job="default/checkout"}[1m]))
```

### Let Prometheus scrape the collector

The scrape job for the collector needs `honor_labels: true`, otherwise Prometheus renames the label `job` to `exported_job`. It also needs `scrape_interval: 15s`, because the queries need two values within a minute.

With the Prometheus Operator, use this ServiceMonitor. It finds the Service from [Set up a collector](#otel-collector-setup). For another one, change the label and the port name:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: otel-collector
  namespace: monitoring
  labels:
    release: kube-prometheus-stack  # The label that Prometheus selects on
spec:
  namespaceSelector:
    any: true
  selector:
    matchLabels:
      app.kubernetes.io/component: otel-collector
  scrapeNativeHistograms: true  # For percentiles, needs Prometheus Operator 0.88 or later
  endpoints:
    - port: prometheus
      interval: 15s
      honorLabels: true
      metricRelabelings:
        - sourceLabels: [job]
          regex: (.+)/(.+)
          targetLabel: namespace
          replacement: $1
        - sourceLabels: [job]
          regex: (.+)/(.+)
          targetLabel: performance_test_name
          replacement: $2
```

The `metricRelabelings` give the series the same `namespace` and `performance_test_name` labels as tests with the metrics exporter. Without them, `namespace` is that of the collector and there is no `performance_test_name`.

### Percentiles

By default, all requests faster than 5 seconds fall into one bucket of the histogram, so their percentiles are wrong. Two settings change that. They need version 0.141 or later of the collector and 3.8 or later of Prometheus:

- In the `extraEnvVars` of the test: `OTEL_EXPORTER_OTLP_METRICS_DEFAULT_HISTOGRAM_AGGREGATION: "base2_exponential_bucket_histogram"`
- In the scrape job for the collector: `scrape_native_histograms: true`. The ServiceMonitor above already sets it.

```promql
# 95th percentile for each endpoint, in seconds
histogram_quantile(0.95, sum by (name) (rate(locust_client_duration_seconds{job="default/checkout"}[1m])))
```

The series `locust_client_duration_seconds_count` then no longer exists. In the queries above, replace `rate(locust_client_duration_seconds_count{...}[1m])` with `histogram_count(rate(locust_client_duration_seconds{...}[1m]))`.

## If no data arrives { #troubleshooting }

Look for errors in the logs of Locust and of the collector:

```bash
kubectl logs job/checkout-master | grep -i otel
kubectl logs -n monitoring deployment/otel-collector | grep -i error
```

| Symptom | Cause and fix |
|---------|----------|
| `OpenTelemetry SDK is not installed` | The packages are missing in the image. [Use one that has them](#prerequisites) |
| `Failed to export logs` | The collector has no pipeline for logs, which Locust also sends from 2.44.1 on. Add `OTEL_LOGS_EXPORTER: "none"` to `extraEnvVars` |
| Connection refused | The endpoint is wrong. Check it with `nc -zv` as above |
| TLS handshake errors | Use `http://` if the collector has no TLS, otherwise fix its certificate |
| No error, but no data either | Check that the protocol matches the port, and the logs of the collector |
| Connection timeouts | A NetworkPolicy may block the way to the collector. [Allow it](../security/configure-pod-security.md#network-isolation) |
