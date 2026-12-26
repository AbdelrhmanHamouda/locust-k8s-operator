# Features

- **Cloud Native & Kubernetes Integration**

  ______________________________________________________________________

  A test is a `LocustTest` custom resource. The operator creates the master and worker Jobs and the master Service on any cluster with Kubernetes 1.29 or newer.

  [How it works](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md)

- **Automation & CI/CD**

  ______________________________________________________________________

  Start a test from a pipeline and wait for the result. [Thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) fail a test that is too slow or has too many errors.

  [CI/CD integration tutorial](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md)

- **Governance & Resource Management**

  ______________________________________________________________________

  Set resource requests and limits for all tests in the Helm values, or per test. Master and worker pods have their own resources, labels and annotations. CPU limits can be turned off for performance-sensitive tests.

  [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)

- **Observability & Monitoring**

  ______________________________________________________________________

  By default, a sidecar exports the metrics of a test for Prometheus. Locust can send traces and metrics to an OpenTelemetry Collector instead, which needs a [Locust image with the OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites).

  [Configure OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) · [Metrics reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md)

- **Status Tracking**

  ______________________________________________________________________

  The status of a test has its phase (Pending, Running, Succeeded, Failed), Kubernetes conditions, and the number of workers that became ready.

  [Monitor test status](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) · [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#status-fields)

- **Automatic Cleanup**

  ______________________________________________________________________

  Set a TTL to have the Jobs and pods of finished tests removed for you. By default they stay until you delete the test.

  [Configure TTL](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md)

- **Test Isolation & Parallelism**

  ______________________________________________________________________

  Run several tests at the same time. Each test has its own Jobs, pods and Service. Tests can still compete for the CPU and network of the nodes they share.

  [How it works](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md)

- **Secret & ConfigMap Injection**

  ______________________________________________________________________

  Pass credentials, API keys and configuration from Secrets and ConfigMaps to the test, as environment variables with an optional prefix or as files.

  [Inject secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md)

- **Volume Mounting**

  ______________________________________________________________________

  Mount test data, certificates and configuration files from PersistentVolumes, ConfigMaps or Secrets into the master, the workers or both.

  [Mount volumes](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md)

- **Lib ConfigMap Support**

  ______________________________________________________________________

  Mount shared Python modules from a ConfigMap, without changing the test files or the image. This is like `locust_lib_configmap` of the community Locust Helm chart.

  [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#testfilesconfig)

- **Private Image Registry Support**

  ______________________________________________________________________

  Use Locust images from private registries with `imagePullSecrets` and `imagePullPolicy`.

  [Use private registry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md)

- **Advanced Scheduling**

  ______________________________________________________________________

  Run tests on dedicated nodes, in specific availability zones, or under sandboxed runtimes such as gVisor or Kata Containers.

  [Use node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) · [Configure tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md) · [Use node selector](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md) · [Use a runtime class](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md)

- **Kafka & AWS MSK Integration**

  ______________________________________________________________________

  Test event-driven systems that use Kafka or AWS MSK, including clusters that need authentication.

  [Configure Kafka](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/index.md)
