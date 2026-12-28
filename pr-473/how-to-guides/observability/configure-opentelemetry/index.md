# Configure OpenTelemetry integration

Locust can export metrics and traces of a test directly to an OpenTelemetry Collector, without the metrics exporter sidecar.

## Prerequisites

- An OpenTelemetry Collector deployed in your cluster. The collector receives telemetry data from Locust and forwards it to your observability backend (Prometheus, Jaeger, Tempo, etc.).

- A Locust image with the OpenTelemetry packages, such as `locustio/locust-otel:2.48.0`. If your tests need more packages, build your own image from that one.

  The `locustio/locust` images don't contain the packages. Without them, Locust logs `OpenTelemetry SDK is not installed` and runs the test without telemetry. You then have no metrics at all, because the operator doesn't add the metrics exporter when OpenTelemetry is on. Versions before 2.42.4 don't know the `--otel` option and exit with an error.

## Step 1: Verify OTel Collector endpoint connectivity

Determine the correct endpoint for your OTel Collector:

| Scenario            | Endpoint Format                            | Example                                 |
| ------------------- | ------------------------------------------ | --------------------------------------- |
| Same namespace      | `http://<service-name>:<port>`             | `http://otel-collector:4317`            |
| Different namespace | `http://<service-name>.<namespace>:<port>` | `http://otel-collector.monitoring:4317` |
| External collector  | `https://<hostname>:<port>`                | `https://otel.example.com:4317`         |

**Test connectivity** from a debug pod:

```bash
kubectl run debug --image=busybox --rm -it -- nc -zv otel-collector.monitoring 4317
```

If the connection succeeds, you'll see: `otel-collector.monitoring (10.0.1.5:4317) open`

## Step 2: Configure in LocustTest CR

Add the `observability.openTelemetry` block to your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: otel-enabled-test
spec:
  image: locustio/locust-otel:2.48.0  # Contains the OpenTelemetry packages
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
  observability:
    openTelemetry:
      enabled: true                                    # Enable OTel integration
      endpoint: "http://otel-collector.monitoring:4317"  # OTel Collector endpoint
      protocol: "grpc"                                 # Use gRPC (or "http/protobuf")
      extraEnvVars:
        OTEL_METRIC_EXPORT_INTERVAL: "10000"           # Send metrics every 10 seconds
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"  # Resource attributes
```

- `enabled`: Set to `true` to activate OpenTelemetry integration
- `endpoint`: OTel Collector URL (scheme://hostname:port). Include the scheme, it decides whether the connection uses TLS. For `http/protobuf`, use the HTTP port of the collector, usually 4318.
- `protocol`: `grpc` (default) or `http/protobuf`
- `insecure`: Set to `true` to connect without TLS if the endpoint has no scheme. This only applies to `grpc`. With a scheme you don't need it: `http://` means no TLS, `https://` means TLS.
- `extraEnvVars`: Additional OpenTelemetry environment variables
  - `OTEL_METRIC_EXPORT_INTERVAL`: Time between two exports in milliseconds. The default is a minute, which is too long to see anything of a short test.
  - `OTEL_RESOURCE_ATTRIBUTES`: Metadata tags (key=value pairs, comma-separated)
  - `OTEL_SERVICE_NAME`: Replaces the default service name

By default, `service.name` is the name of the LocustTest and `service.namespace` its namespace. To change them, use `extraEnvVars`, for example `OTEL_RESOURCE_ATTRIBUTES: "service.namespace=shop"`.

## Step 3: Deploy and verify

Apply your LocustTest CR:

```bash
kubectl apply -f locusttest.yaml
```

**Check that OTel environment variables were injected:**

```bash
kubectl get pod -l performance-test-name=otel-enabled-test -o yaml | grep OTEL_
```

**Expected environment variables:**

| Variable                      | Value                                                 | Purpose                    |
| ----------------------------- | ----------------------------------------------------- | -------------------------- |
| `OTEL_TRACES_EXPORTER`        | `otlp`                                                | Enable OTLP trace export   |
| `OTEL_METRICS_EXPORTER`       | `otlp`                                                | Enable OTLP metrics export |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Your endpoint                                         | Collector address          |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` or `http/protobuf`                             | Transport protocol         |
| `OTEL_EXPORTER_OTLP_INSECURE` | `true` (if set)                                       | Connect without TLS        |
| `OTEL_METRIC_EXPORT_INTERVAL` | `10000`                                               | Time between two exports   |
| `OTEL_SERVICE_NAME`           | `otel-enabled-test`                                   | Service identifier         |
| `OTEL_RESOURCE_ATTRIBUTES`    | `service.namespace=<namespace>`, then your attributes | Resource metadata          |

## Step 4: Query traces and metrics

Once your test is running, telemetry flows to your OTel Collector and downstream backends.

**Jaeger/Tempo traces** (if OTel Collector exports to tracing backend):

Filter by:

- Service name: `otel-enabled-test`
- Resource attributes: `service.namespace=<namespace>`, `environment=staging`, `team=platform`

**Metrics:**

| Metric                                          | Name in Prometheus               | Labels                                                                                                                         |
| ----------------------------------------------- | -------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `locust.client.duration`, from Locust 2.45.0 on | `locust_client_duration_seconds` | `name` is the endpoint. Each pod reports at most 20 of them, the others together. `error_type` is only set for failed requests |
| `locust.users.count`, from Locust 2.47.0 on     | `locust_users_count`             | `user_class`                                                                                                                   |

Older versions only export `http.client.duration`, which has no endpoint.

If your collector exports to Prometheus, the label `job` is `<namespace>/<test-name>`. In the scrape job for the collector, set `honor_labels: true`, or Prometheus renames the label to `exported_job`, and `scrape_interval: 15s`, because these queries need two values within a minute.

```promql
# Requests per second for each endpoint
sum by (name) (rate(locust_client_duration_seconds_count{job="default/otel-enabled-test"}[1m]))

# Share of failed requests, empty if none has failed
sum(rate(locust_client_duration_seconds_count{job="default/otel-enabled-test", error_type!=""}[1m]))
  / sum(rate(locust_client_duration_seconds_count{job="default/otel-enabled-test"}[1m]))
```

#### Percentiles

By default, all requests faster than 5 seconds fall into one bucket of the histogram, so their percentiles are wrong. Two settings change that. They need version 0.141 or later of the collector and 3.8 or later of Prometheus:

- In the `extraEnvVars` of the test: `OTEL_EXPORTER_OTLP_METRICS_DEFAULT_HISTOGRAM_AGGREGATION: "base2_exponential_bucket_histogram"`
- In the scrape job for the collector: `scrape_native_histograms: true`

```promql
# 95th percentile for each endpoint, in seconds
histogram_quantile(0.95, sum by (name) (rate(locust_client_duration_seconds{job="default/otel-enabled-test"}[1m])))
```

The series `locust_client_duration_seconds_count` then no longer exists. In the queries above, replace `rate(locust_client_duration_seconds_count{...}[1m])` with `histogram_count(rate(locust_client_duration_seconds{...}[1m]))`.

## Troubleshooting

### No traces appearing in backend

**Check Locust logs for OTel errors:**

```bash
kubectl logs job/otel-enabled-test-master | grep -i otel
```

**Common issues:**

| Problem                                                                    | Symptom                              | Solution                                                                 |
| -------------------------------------------------------------------------- | ------------------------------------ | ------------------------------------------------------------------------ |
| Packages missing in the image                                              | `OpenTelemetry SDK is not installed` | [Use an image with them](#prerequisites)                                 |
| Collector has no pipeline for logs, which Locust also sends from 2.44.1 on | `Failed to export logs`              | Add `OTEL_LOGS_EXPORTER: "none"` to `extraEnvVars`                       |
| Wrong endpoint                                                             | Connection refused                   | Verify endpoint with `nc -zv` test                                       |
| TLS mismatch                                                               | TLS handshake errors                 | Use `http://` if the collector has no TLS, otherwise fix its certificate |
| Collector not receiving OTLP                                               | No error in logs but no data         | Check collector logs and verify protocol matches                         |
| Network policy blocking                                                    | Connection timeouts                  | Ensure NetworkPolicy allows egress to collector                          |

**Check OTel Collector logs:**

```bash
kubectl logs -n monitoring deployment/otel-collector | grep -i error
```

### Performance impact

The overhead depends on the telemetry volume, the sampling rate and the distance to the collector. For tests with many requests, use sampling. Add this to the `extraEnvVars` of the test:

```yaml
spec:
  observability:
    openTelemetry:
      extraEnvVars:
        OTEL_TRACES_SAMPLER: "traceidratio"
        OTEL_TRACES_SAMPLER_ARG: "0.1"  # Sample 10% of traces
```

## OTel vs Metrics Sidecar comparison

| Aspect                    | OpenTelemetry  | Metrics Sidecar                  |
| ------------------------- | -------------- | -------------------------------- |
| **Traces**                | Yes            | No                               |
| **Metrics**               | Yes            | Yes                              |
| **Additional containers** | None           | 1 sidecar per master pod         |
| **Needs**                 | OTel Collector | Prometheus                       |
| **v2 API**                | Yes            | Yes (default when OTel disabled) |
| **v1 API**                | No             | Yes                              |

**When OpenTelemetry is enabled:**

- The `--otel` flag is automatically added to Locust commands
- The metrics exporter sidecar is NOT deployed
- The metrics port (9646) is excluded from the Service

See [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md) for the metrics of the sidecar.
