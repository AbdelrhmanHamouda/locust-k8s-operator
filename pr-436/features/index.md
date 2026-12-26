# Features

Everything the Locust Kubernetes Operator can do. Click any feature to learn how.

- **Cloud Native & Kubernetes Integration**

  ______________________________________________________________________

  Leverage the full power of Kubernetes for distributed performance testing. The operator is designed to be cloud-native, enabling seamless deployment and scaling on any Kubernetes cluster.

  [How it works](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md)

- **Automation & CI/CD**

  ______________________________________________________________________

  Integrate performance testing directly into your CI/CD pipelines. Automate the deployment, execution, and teardown of your Locust tests for continuous performance validation. [Thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) fail a test that is too slow or has too many errors.

  [CI/CD integration tutorial](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md)

- **Governance & Resource Management**

  ______________________________________________________________________

  Maintain control over how resources are deployed and used. Configure resource requests and limits for Locust master and worker pods, and even disable CPU limits for performance-sensitive tests.

  [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)

- **Observability & Monitoring**

  ______________________________________________________________________

  Gain insights into test results and infrastructure usage. The operator supports Prometheus metrics out-of-the-box and native OpenTelemetry integration.

  [Configure OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) · [Metrics reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md)

- **Cost Optimization**

  ______________________________________________________________________

  Optimize cloud costs by deploying resources only when needed and for as long as needed. Set a TTL to have the Jobs and pods of finished tests removed for you. By default they stay until you delete the test.

  [Configure TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md)

- **Test Isolation & Parallelism**

  ______________________________________________________________________

  Run several tests at the same time. Each test has its own Jobs, pods and Service. Tests can still compete for the CPU and network of the nodes they share.

  [How it works](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md)

- **Private Image Registry Support**

  ______________________________________________________________________

  Use images from private registries for your Locust tests. The operator supports `imagePullSecrets` and configurable `imagePullPolicy`.

  [Use private registry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md)

- **Lib ConfigMap Support**

  ______________________________________________________________________

  Mount lib directories via ConfigMap for your Locust tests. This feature allows you to include shared libraries and modules without modifying test files or patching images, similar to the community Locust Helm chart's `locust_lib_configmap` functionality.

- **Advanced Scheduling**

  ______________________________________________________________________

  Control where and how your Locust pods run using Kubernetes affinity, taint tolerations, and runtime classes. Run tests on dedicated nodes, in specific availability zones, or under sandboxed runtimes such as gVisor or Kata Containers via `runtimeClassName`.

  [Use node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) · [Configure tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md) · [Use node selector](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md) · [Use a runtime class](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md)

- **Kafka & AWS MSK Integration**

  ______________________________________________________________________

  Seamlessly integrate with Kafka and AWS MSK for performance testing of event-driven architectures. The operator provides out-of-the-box support for authenticated Kafka.

  [Configure Kafka](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/index.md)

- **Native OpenTelemetry Support**

  ______________________________________________________________________

  Export traces and metrics from Locust to an OpenTelemetry Collector. Set the endpoint, protocol and attributes in the CR. This needs a [Locust image with the OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites).

  [Configure OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md)

- **Secret & ConfigMap Injection**

  ______________________________________________________________________

  Securely inject credentials, API keys, and configuration from Kubernetes Secrets and ConfigMaps. Supports environment variables and file mounts with automatic prefix handling.

  [Inject secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md)

- **Flexible Volume Mounting**

  ______________________________________________________________________

  Mount test data, certificates, and configuration files from PersistentVolumes, ConfigMaps, or Secrets. Target specific components (master, worker, or both) with fine-grained control.

  [Mount volumes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md)

- **Separate Resource Specs**

  ______________________________________________________________________

  Configure resources, labels, and annotations independently for master and worker pods. Optimize each component based on its specific needs.

  [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md)

- **Enhanced Status Tracking**

  ______________________________________________________________________

  Monitor test progress with rich status information including phase (Pending, Running, Succeeded, Failed), Kubernetes conditions, and worker connection status.

  [Monitor test status](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) · [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields)
