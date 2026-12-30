# Locust on Kubernetes

[Locust](<https://locust.io/>) runs load tests that are written in Python. When one machine can't produce the load that is needed, Locust can spread it over many processes, and Kubernetes is a natural place for them. A test gets as many worker pods as the cluster can schedule, runs close to the system under test, and can be started from a pipeline.

This page explains how distributed Locust works on Kubernetes and compares three ways to run it. To run a first test right away, follow the [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md>).

## How distributed Locust works on Kubernetes

A distributed run has one **master** and any number of **workers**. All of them are the same program, started with different arguments, and all need the same **locustfile**, the Python file that describes what a user does.

```
flowchart LR
    CM[(ConfigMap<br/>locustfile)] -.-> M
    CM -.-> W1
    CM -.-> W2
    CM -.-> W3
    subgraph cluster [Kubernetes namespace]
        M[Master pod<br/>--master] --- S[Service<br/>port 5557]
        W1[Worker pod] --> S
        W2[Worker pod] --> S
        W3[Worker pod] --> S
    end
    W1 & W2 & W3 ==load==> T[System under test]
```

| Part of the test | What it does | On Kubernetes |
| --- | --- | --- |
| Master | Simulates no users. It hands out the work, collects the statistics of the workers and serves the web UI on port 8089. | One pod that runs `locust --master` |
| Address of the master | The workers connect to port 5557 of the master. | A Service, because the address of a pod isn't known in advance |
| Workers | Run the simulated users and report back to the master. | Any number of pods that run `locust --worker --master-host=<service>` |
| Locustfile | Describes the users. | A ConfigMap that is mounted into every pod, or a file in the image |

To open the web UI, forward port 8089 of the master with `kubectl port-forward`.

### What to plan for

- **A worker uses one CPU core.** A Locust process can't use more. If a worker is at 100% CPU, more users don't add load, they only distort the response times. Locust logs a warning above 90% CPU. When it appears, add workers instead of users.
- **The master has to wait for the workers.** Workers retry for a while until they reach the master, so the order in which the pods start matters little. But the master should only start the load when all workers have connected, and Locust's flag `--expect-workers` does that.
- **Somebody has to notice the end.** With `--headless` and `--run-time`, Locust exits when the time is up. With `--autostart`, the web UI stays, and Locust only exits if `--autoquit` is set too. The exit code then says whether the run had failures. Without these flags, the pods stay after the test, and nobody knows whether it passed.
- **Each run leaves something behind:** pods, a Service and usually a ConfigMap, until somebody removes them.

## Three ways to deploy it

### Plain manifests

Write the Job or Deployment of the master, the Service, the Deployment of the workers and the ConfigMap by hand. The Locust documentation on [distributed load generation](<https://docs.locust.io/en/stable/running-distributed.html>) covers the flags.

This shows best how the parts fit together, and nothing has to be installed. The work comes later: start-up flags, waiting for the result, clean-up, and new runs, which usually means deleting everything and applying it again. Two tests side by side need templates for the names.

### A Helm chart

The community chart [`deliveryhero/locust`](<https://github.com/deliveryhero/helm-charts/tree/master/stable/locust>) creates the master, the workers and the ConfigMaps. The number of workers is a value.

It suits a Locust installation that stays and that people use through the web UI. It suits automated runs less, because its Deployments keep running after a test. Nothing says that a test has finished, passed or failed, so a pipeline needs scripts of its own around `helm install` and `helm uninstall`.

### An operator

An operator is a program in the cluster that manages one kind of object. With the Locust Kubernetes Operator, that object is a `LocustTest`. Apply one, and the operator creates the master, the workers and the Service, reports the progress in the status of the object, and fails the test if a limit was exceeded. Deleting the `LocustTest` removes what it created.

### At a glance

| Aspect | Plain manifests | Helm chart | Operator |
| --- | --- | --- | --- |
| Extra components in the cluster | None | None | Operator Deployment and a CRD |
| Start a run | `kubectl apply` several objects | `helm install` | `kubectl apply` one `LocustTest` |
| Knows when a run has finished | If the master is a Job (`Complete` / `Failed`) | No | Yes (status phase) |
| Pass/fail for CI | From the master Job, if there is one | Needs a script | `Succeeded` / `Failed` phase |
| Clean-up | By hand | `helm uninstall` | Delete the `LocustTest`. A TTL can remove finished Jobs |
| Several tests at once | Rename everything | One release per test | One `LocustTest` per test |
| Flexibility | Anything Kubernetes allows | What the chart exposes | What the CRD exposes |

To run a load test once and learn from it, plain manifests are enough. If load tests are part of a release process, an operator saves writing the handling of start, end, result and clean-up. The [comparison](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/comparison/index.md>) goes through the features one by one.

## A test with the operator

This is a complete test, the same as in the [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md>) but without limits. It expects the locustfile `demo_test.py` in the ConfigMap `demo-test`, and sends requests to the Service `demo-target`:

demo.yaml

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: demo-test
  master:
    command: >-
      --locustfile /lotest/src/demo_test.py
      --host http://demo-target
      --users 10 --spawn-rate 2 --run-time 1m
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
```

The commands only contain the arguments of the test itself. The operator adds what the points [above](<#what-to-plan-for>) need:

- The master gets `--master`, `--expect-workers`, `--autostart` and `--autoquit 60`, so it waits for both workers, starts the load and exits 60 seconds after the end.
- The workers get `--worker` and `--master-host=demo-master`.
- `demo-master` is both the Job of the master and its Service. The Job `demo-worker` has two pods.

[How it works](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how_does_it_work/index.md>) describes what the operator does from there on, and what happens when something goes wrong.

## Running it from CI

A finished test has the phase `Succeeded` or `Failed`, so a pipeline can apply the test, wait, and fail if the test failed. [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>) has a script for any pipeline and a workflow for GitHub Actions.

## Scaling workers

What limits a worker is its request rate, not its number of users. One process can run thousands of users if they send few requests, and a simple test can make more than a thousand requests per second per process. So start with one worker that has a full CPU core, and measure its requests per second. If its CPU gets close to 100% before the test reaches the load that is needed, add workers. The class `FastHttpUser` of Locust also gets noticeably more requests out of each core. It has no `timeout=` and sends it to the server as a parameter, so remove it from the requests, and set `network_timeout` and `connection_timeout` in the class instead.

With the operator, `spec.worker.replicas` sets the number of workers, from 1 to 500. [Scale workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md>) shows how to calculate it, and [Set CPU and memory](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md>) what each of them needs. To keep the workers away from the nodes of the application, [choose the nodes](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/choose-nodes/index.md>).
