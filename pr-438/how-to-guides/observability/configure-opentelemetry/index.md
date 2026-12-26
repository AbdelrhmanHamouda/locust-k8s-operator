# Configure OpenTelemetry integration

Locust can export metrics and traces of a test directly to an OpenTelemetry Collector, without the metrics exporter sidecar.

## Prerequisites

- An OpenTelemetry Collector deployed in your cluster. The collector receives telemetry data from Locust and forwards it to your observability backend (Prometheus, Jaeger, Tempo, etc.).

- A Locust image with the OpenTelemetry packages, version 2.42.4 or later. The `locustio/locust` images don't contain them, so build your own:

  ```dockerfile
  FROM locustio/locust:2.43.3
  RUN pip install "locust[otel]==2.43.3"
  ```

  Without the packages, Locust logs `OpenTelemetry SDK is not installed` and runs the test without telemetry. You then have no metrics at all, because the operator doesn't add the metrics exporter when OpenTelemetry is on. Versions before 2.42.4 don't know the `--otel` option and exit with an error.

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
  image: registry.example.com/locust-otel:2.43.3  # Your image with the OpenTelemetry packages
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
        OTEL_SERVICE_NAME: "my-load-test"              # Service name in traces
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"  # Resource attributes
```

- `enabled`: Set to `true` to activate OpenTelemetry integration
- `endpoint`: OTel Collector URL (scheme://hostname:port). Include the scheme, it decides whether the connection uses TLS. For `http/protobuf`, use the HTTP port of the collector, usually 4318.
- `protocol`: `grpc` (default) or `http/protobuf`
- `insecure`: Set to `true` to connect without TLS if the endpoint has no scheme. This only applies to `grpc`. With a scheme you don't need it: `http://` means no TLS, `https://` means TLS.
- `extraEnvVars`: Additional OpenTelemetry environment variables
  - `OTEL_SERVICE_NAME`: Identifier for this test in traces
  - `OTEL_RESOURCE_ATTRIBUTES`: Metadata tags (key=value pairs, comma-separated)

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

| Variable                      | Value                     | Purpose                    |
| ----------------------------- | ------------------------- | -------------------------- |
| `OTEL_TRACES_EXPORTER`        | `otlp`                    | Enable OTLP trace export   |
| `OTEL_METRICS_EXPORTER`       | `otlp`                    | Enable OTLP metrics export |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Your endpoint             | Collector address          |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` or `http/protobuf` | Transport protocol         |
| `OTEL_EXPORTER_OTLP_INSECURE` | `true` (if set)           | Connect without TLS        |
| `OTEL_SERVICE_NAME`           | Your service name         | Service identifier         |
| `OTEL_RESOURCE_ATTRIBUTES`    | Your attributes           | Resource metadata          |

## Step 4: Query traces and metrics

Once your test is running, telemetry flows to your OTel Collector and downstream backends.

**Metrics:**

They come from the instrumentation of the `requests` library, which `HttpUser` uses, and describe the HTTP requests, for example their duration. Locust doesn't export its own statistics, such as the number of users or the failure ratio. The names in your backend depend on the version of the instrumentation and on your collector.

**Jaeger/Tempo traces** (if OTel Collector exports to tracing backend):

Filter by:

- Service name: `my-load-test`
- Resource attributes: `environment=staging`, `team=platform`

## Troubleshooting

### No traces appearing in backend

**Check Locust logs for OTel errors:**

```bash
kubectl logs job/otel-enabled-test-master | grep -i otel
```

**Common issues:**

| Problem                       | Symptom                              | Solution                                                                 |
| ----------------------------- | ------------------------------------ | ------------------------------------------------------------------------ |
| Packages missing in the image | `OpenTelemetry SDK is not installed` | [Build an image with them](#prerequisites)                               |
| Wrong endpoint                | Connection refused                   | Verify endpoint with `nc -zv` test                                       |
| TLS mismatch                  | TLS handshake errors                 | Use `http://` if the collector has no TLS, otherwise fix its certificate |
| Collector not receiving OTLP  | No error in logs but no data         | Check collector logs and verify protocol matches                         |
| Network policy blocking       | Connection timeouts                  | Ensure NetworkPolicy allows egress to collector                          |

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
