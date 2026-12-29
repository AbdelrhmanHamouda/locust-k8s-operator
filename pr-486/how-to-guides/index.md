# Overview of the guides

Each guide solves one task. For a first test, start with the [quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md>).

## Write a test and judge it

- [Write a realistic test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md>): when the test script should behave like real users.
- [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>): when a test has to fail because it was too slow or had too many errors.
- [Follow a running test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md>): when it isn't clear what a test is doing or why it failed.
- [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>): when a pipeline starts the test and waits for the result.

## Give it enough room

- [Set CPU and memory](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md>): when pods are throttled or run out of memory, or a team needs an upper limit.
- [Scale workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md>): when one worker can't produce the load, or some workers never join.
- [Choose the nodes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md>): when tests should run on nodes of their own, in one zone or on spot instances.
- [Use a runtime class](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-runtime-class/index.md>): when test scripts have to run in a sandbox such as gVisor or Kata Containers.
- [Clean up finished tests](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md>): when the pods of finished tests should disappear by themselves.
- [Run large tests](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/production-deployment/index.md>): when all of this comes together in one long test with many users.

## Give it images, data and credentials

- [Use a private registry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/use-private-registry/index.md>): when the Locust image needs a login to be pulled.
- [Mount volumes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md>): when the test script reads test data, certificates or configuration from files.
- [Inject secrets](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md>): when the test script needs passwords, tokens or settings.
- [Harden the pods](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/configure-pod-security/index.md>): when the namespace enforces a Pod Security Standard, or the network has to be restricted.

## Connect it to other systems

- [Test Kafka](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-kafka/index.md>): when the test sends messages to Kafka or AWS MSK instead of HTTP requests.
- [Send metrics with OpenTelemetry](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md>): when traces or percentiles have to reach a monitoring system.
- [Metrics](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md>): when Prometheus should collect the metrics that every test has by default.

## Try it out

- [Try it on a laptop with Kind](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/validate-with-kind/index.md>): when there is no cluster at hand, or a change to the operator has to be tested.
