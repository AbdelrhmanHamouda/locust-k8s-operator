---
title: Overview of the guides
description: Guides for running Locust load tests with the operator, listed by task, from pass/fail thresholds to secrets, node placement and OpenTelemetry.
---

# Overview of the guides

Each guide solves one task. For a first test, start with the [quick start](../getting_started/index.md).

## Write a test and judge it

- [Write a realistic test](../tutorials/first-load-test.md): when the test script should behave like real users.
- [Set pass/fail thresholds](configuration/set-thresholds.md): when a test has to fail because it was too slow or had too many errors.
- [Follow a running test](observability/monitor-test-status.md): when it isn't clear what a test is doing or why it failed.
- [Run in CI](../tutorials/ci-cd-integration.md): when a pipeline starts the test and waits for the result.

## Give it enough room

- [Set CPU and memory](configuration/configure-resources.md): when pods are throttled or run out of memory, or a team needs an upper limit.
- [Scale workers](scaling/scale-workers.md): when one worker can't produce the load, or some workers never join.
- [Choose the nodes](scaling/choose-nodes.md): when tests should run on nodes of their own, in one zone or on spot instances.
- [Use a runtime class](scaling/use-runtime-class.md): when test scripts have to run in a sandbox such as gVisor or Kata Containers.
- [Clean up finished tests](configuration/configure-ttl.md): when the pods of finished tests should disappear by themselves.
- [Run large tests](../tutorials/production-deployment.md): when all of this comes together in one long test with many users.

## Give it images, data and credentials

- [Use a private registry](configuration/use-private-registry.md): when the Locust image needs a login to be pulled.
- [Mount volumes](configuration/mount-volumes.md): when the test script reads test data, certificates or configuration from files.
- [Inject secrets](security/inject-secrets.md): when the test script needs passwords, tokens or settings.
- [Harden the pods](security/configure-pod-security.md): when the namespace enforces a Pod Security Standard, or the network has to be restricted.

## Connect it to other systems

- [Test Kafka](configuration/configure-kafka.md): when the test sends messages to Kafka or AWS MSK instead of HTTP requests.
- [Send metrics with OpenTelemetry](observability/configure-opentelemetry.md): when traces or percentiles have to reach a monitoring system.
- [Metrics](../metrics_and_dashboards.md): when Prometheus should collect the metrics that every test has by default.

## Try it out

- [Try it on a laptop with Kind](validate-with-kind.md): when there is no cluster at hand, or a change to the operator has to be tested.
