# For AI agents

An AI agent with access to a cluster can install the operator, write the test, run it and report the result. Give it this prompt:

Prompt

```text
Load test a service with the Locust Kubernetes Operator. Read this guide first,
and stop if you can't open it:
https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/index.md
Ask me for the target, the load and the pass/fail limits, and again before you
install anything. At the end, report the result and delete the test.
```

The rest of this page is written for the agent. It covers the whole way from the installation to the result, and links to the details.

## Settle this first

A load test can take down its target, and everything that shares a database or a network with it. Only send load to a system whose owner has agreed to it. Never test production unless the person who gave the task asked for exactly that. If it isn't clear whether the target is production, ask.

Ask for what the task doesn't say, and don't guess the first two. If nobody can answer, stop:

| Decision | Where it goes | Where to start |
| --- | --- | --- |
| Target | `--host` in `master.command` | A staging system, or a service in the same cluster |
| Load | `--users`, `--spawn-rate` and `--run-time` in `master.command` | 10 users for 1 minute, to see that the script works |
| Requests | The test script | The paths, asked for or read from the repository. `/cart` below is a placeholder. A password belongs [in a Secret](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md>) |
| Pass/fail limits | `thresholds` | The agreed service level. If there is none, start with generous limits, because only tests with limits report figures, and propose better ones from the result |
| Workers | `worker.replicas` | 2 pods. For more load, [measure what one worker can do](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#calculate-worker-count>) |
| Namespace | `--namespace` of each `kubectl` command | The one of the service, if tests are welcome there |

Then look at the cluster that `kubectl` points to, and whether the operator is there. Name the cluster to the person and let them confirm it:

```bash
kubectl config current-context
kubectl explain locusttest.spec.thresholds
```

If the second command knows no `locusttest`, the operator isn't installed. If it only misses the field, the operator is older than 2.4.0 and can't check limits. Ask before [upgrading](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/migration/index.md>) it. If there is no cluster, say so, and don't create one unasked.

## Install the operator

This adds a custom resource definition and cluster-wide permissions, so always ask first. It needs Kubernetes 1.29 or newer and Helm 3:

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace --wait
```

## Write the test

The test script is an ordinary locustfile:

checkout\_test.py

```python
from locust import HttpUser, between, task

class Customer(HttpUser):
    wait_time = between(1, 2)  # Seconds between two requests

    @task
    def open_cart(self):
        self.client.get("/cart", timeout=10)
```

checkout.yaml

```yaml
# yaml-language-server: $schema=https://abdelrhmanhamouda.github.io/locust-k8s-operator/schemas/locusttest-v2.json
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout-load  # Not the name of the application, see Traps
spec:
  image: locustio/locust:2.48.0
  testFiles:
    configMapRef: checkout-test  # Mounted at /lotest/src
  master:
    command: >-
      --locustfile /lotest/src/checkout_test.py
      --host https://staging.example.com
      --users 10 --spawn-rate 2 --run-time 1m
    autoquit:
      timeout: 5
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 2
  thresholds:
    p95: 800ms
    failureRatio: "1%"
```

The operator adds the options that connect the master and the workers, so leave out `--master`, `--worker`, `--headless` and `--expect-workers`. All other fields are in the [reference](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md>).

## Run it

The ConfigMap and the test belong in the same namespace, so add `--namespace` to each `kubectl` command from here on. The dry run lets the API server check the manifest without starting anything:

```bash
kubectl create configmap checkout-test --from-file=checkout_test.py \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl create --dry-run=server -f checkout.yaml
kubectl create -f checkout.yaml
kubectl wait locusttest/checkout-load --for=condition=TestCompleted --timeout=15m
```

`kubectl create` fails if the test exists already, where `kubectl apply` would succeed and change nothing. The timeout has to cover the start of the pods and the run time. If commands may not run that long, wait in shorter steps and repeat the last command.

## Read the result

```bash
kubectl get locusttest checkout-load -o jsonpath='{.status.phase}{"\n"}{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}{.status.results}{"\n"}'
```

The test passed if the phase is `Succeeded`. Compare the number of requests with what the load should have produced, because a run that ended early can pass too. Report the phase, the message and the figures as they are.

If the phase is `Failed`, the message has the reason, such as `p95 910ms is above 800ms`. That is a result and not an error of the set-up, so don't raise a limit to make a test pass. The limits apply to all requests together, and the table at the end of the master log shows which path was slow or failed. For all other reasons, start with the first command:

```bash
kubectl describe locusttest checkout-load
kubectl logs job/checkout-load-master
```

[Status and conditions](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/reference/status/index.md>) explains every reason, and [Troubleshooting](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md>) starts from what is visible.

Save the logs if they are needed, then delete the test. This also deletes its Jobs and pods, and stops any load:

```bash
kubectl delete locusttest checkout-load
```

Then say what is still there: the ConfigMap, and the operator if it was installed for this.

## Traps

- **A test needs another name than the application.** All its pods get the label `app: <test-name>`. If a Service in the namespace selects on that, it sends requests to the Locust pods, for the test and for everybody else, and they fail with `Connection refused`.
- **`localhost` is the pod itself.** The target needs an address that the pods can reach, such as `http://<service>.<namespace>`.
- **The spec is read once.** The operator ignores changes to a test that exists. To change it or to run it again, delete it and create it again.
- **`TestCompleted` is true for failed tests too.** Always check the phase after `kubectl wait`.
- **`Failed` doesn't stop the load.** The pods of a failed test can keep sending requests until the LocustTest is deleted.
- **If `kubectl wait` times out, the test is still there.** Delete it, or it may go on sending load.
- **Failed requests need `failureRatio`.** A test with only response time limits passes even if every request failed. Without any `thresholds`, one failed request fails the test, and the status has no figures.
- **Without `--run-time` the load never ends**, and neither does the test.
- **Version `locust.io/v1` is deprecated** and has other fields. Many older examples on the web use it.

## For machines

- [`llms.txt`](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/llms.txt>) lists all pages. Each has a copy in Markdown: add `index.md` to its address.
- The [JSON schema](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md#json-schema>) finds unknown fields and wrong values without a cluster.
- [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>) has a complete script for pipelines.

For people: a small [skill](<https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/skills/locust-operator/SKILL.md>) in the open [Agent Skills](<https://agentskills.io/>) format sends an agent to this page when a task needs it. An agent that already reads this page doesn't need it. Install it into a project with the [`skills`](<https://github.com/vercel-labs/skills>) command, or copy its folder to where the agent looks for skills:

```bash
npx skills add AbdelrhmanHamouda/locust-k8s-operator --skill locust-operator
```
