# Configure OpenTelemetry integration

Native OpenTelemetry support in v2 eliminates the need for a metrics exporter sidecar. Your Locust tests can export metrics and traces directly to an OTel Collector.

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

**Configuration fields explained:**

- `enabled`: Set to `true` to activate OpenTelemetry integration
- `endpoint`: OTel Collector URL (scheme://hostname:port). Include the scheme, it decides whether the connection uses TLS. For `http/protobuf`, use the HTTP port of the collector, usually 4318.
- `protocol`: Transport protocol
  - `grpc` (recommended, default): Use gRPC transport
  - `http/protobuf`: Use HTTP/protobuf transport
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

Look for:

- Request spans showing HTTP calls
- Duration metrics for performance analysis
- Error traces for debugging failures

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

OpenTelemetry adds overhead to your test execution:

- **Overhead:** Generally minimal overhead, varying with telemetry volume, sampling rate, and collector proximity.
- **Network overhead:** Depends on telemetry volume and sampling

**Recommendations:**

- **Use sampling** for high-volume tests:

  ```yaml
  extraEnvVars:
    OTEL_TRACES_SAMPLER: "traceidratio"
    OTEL_TRACES_SAMPLER_ARG: "0.1"  # Sample 10% of traces
  ```

- **Adjust collector resources** if experiencing backpressure

- **Monitor test pods** for resource saturation when OTel is enabled

## OTel vs Metrics Sidecar comparison

| Aspect                    | OpenTelemetry                              | Metrics Sidecar                              |
| ------------------------- | ------------------------------------------ | -------------------------------------------- |
| **Traces**                | Yes                                        | No                                           |
| **Metrics**               | Yes                                        | Yes                                          |
| **Additional containers** | None                                       | 1 sidecar per master pod                     |
| **Setup complexity**      | Requires OTel Collector                    | Works with Prometheus directly               |
| **Resource overhead**     | Generally minimal, varies with config      | Additional sidecar container                 |
| **Recommended for**       | New deployments, distributed tracing needs | Legacy compatibility, Prometheus-only stacks |
| **v2 API**                | Yes                                        | Yes (default when OTel disabled)             |
| **v1 API**                | No                                         | Yes                                          |

**When OpenTelemetry is enabled:**

- The `--otel` flag is automatically added to Locust commands
- The metrics exporter sidecar is NOT deployed
- The metrics port (9646) is excluded from the Service

**When to use each:**

- **Use OpenTelemetry** if you need traces, want to reduce container count, or are building a new observability stack
- **Use Metrics Sidecar** if you only need Prometheus metrics, have existing Prometheus infrastructure, or need v1 API compatibility

## Related guides

- [Monitor test status and health](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) — Check test phase, conditions, and pod health
- [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) — Adjust resource limits for OTel overhead
- [Metrics & Dashboards](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md) — Complete observability reference
