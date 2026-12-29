# Run in CI

A pipeline applies a test, waits until it has ended, and fails if the test failed. All it needs is `kubectl` and access to a cluster with the operator.

A test with `thresholds` decides by itself whether it passed. They need version 2.4.0 or later of the operator and Locust 2.11.0 or later. [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) describes all limits.

## In any pipeline

The script needs two files next to it. `demo_test.py` is the locustfile, such as the one from the [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md#2-create-a-test-script>). `demo.yaml` is the test. Change `--host` to the system that the pipeline tests:

demo.yaml

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: demo-test  # Replaced by the script
  master:
    command: >-
      --locustfile /lotest/src/demo_test.py
      --host https://staging.example.com
      --users 10 --spawn-rate 2 --run-time 1m
    autoquit:
      timeout: 5
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
  thresholds:
    p95: 800ms
    failureRatio: "1%"
```

Then run this script in the pipeline:

```bash
#!/usr/bin/env bash
set -euo pipefail

TEST_NAME="demo-$(date +%Y%m%d-%H%M%S)-${RANDOM}"

# Runs when the script ends, also after an error: keep the results, then stop the load
finish() {
  result=$?
  kubectl get locusttest "${TEST_NAME}" -o yaml > "${TEST_NAME}-status.yaml" || echo "No status" >&2
  kubectl logs "job/${TEST_NAME}-master" > "${TEST_NAME}-master.log" || echo "No master log" >&2
  kubectl delete locusttest,configmap "${TEST_NAME}" --ignore-not-found || result=1
  echo "Results: ${TEST_NAME}-status.yaml and ${TEST_NAME}-master.log"
  exit "$result"
}
trap finish EXIT

# The ConfigMap and the test of this run, both with its name
kubectl create configmap "${TEST_NAME}" --from-file=demo_test.py
kubectl patch -f demo.yaml --local --type=merge -o yaml \
  -p "{\"metadata\":{\"name\":\"${TEST_NAME}\"},\"spec\":{\"testFiles\":{\"configMapRef\":\"${TEST_NAME}\"}}}" \
  | kubectl create -f -

kubectl wait "locusttest/${TEST_NAME}" \
  --for=condition=TestCompleted --timeout=15m

# Say why, then fail unless the test passed
kubectl get locusttest "${TEST_NAME}" \
  -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
PHASE=$(kubectl get locusttest "${TEST_NAME}" -o jsonpath='{.status.phase}')
[ "$PHASE" = "Succeeded" ]
```

It exits with 0 if the test passed. If the test failed, it prints the reason, such as `p95 910ms is above 800ms`, and exits with another code. It also exits with an error if the test has not ended in time. In every case it leaves two files that are worth keeping as artefacts of the build: the status of the test with its figures, and the log of the master.

- **Each run has its own name.** The operator ignores changes to the spec of an existing test and only sets the condition `SpecDrifted`, so a new run needs a new object. The ConfigMap has the name of the run too. If two runs at the same time shared one, a run could test the script of the other and still pass.
- **The `trap` deletes the test in every case.** Without it, a timeout of `kubectl wait` would end the script before the clean-up, and the test would keep sending load.
- **`TestCompleted` becomes `True` for passed and for failed tests**, so the last line checks the phase.
- **The timeout of `kubectl wait` has to cover the start of the pods and the run time.** Raise the 15 minutes for longer tests.
- **`autoquit.timeout: 5` shortens the run.** By default, Locust waits for another 60 seconds after the load, for people who look at the web UI. Leave it out if Prometheus collects the metrics of the test.
- **`failureRatio` decides about failed requests.** With thresholds but without `failureRatio`, failed requests alone don't fail a test. Without any thresholds, a single failed request does.
- **The tag of the image is fixed**, so that a run today and a run next month use the same version of Locust.

## Access to the cluster

Give the pipeline a service account with [this role](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md#user-rbac-for-test-creators>) instead of the kubeconfig of an administrator. The role is for one namespace, so set that namespace in the kubeconfig.

## With GitHub Actions

This workflow tests a staging system every week, and by hand before a release. It uses `ecommerce_test.py` from [Write a realistic test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md>) and expects it in `tests/locust/`:

.github/workflows/load-test.yaml

```yaml
name: Weekly Load Test

on:
  schedule:
    - cron: '0 2 * * 1'  # Every Monday at 2 AM UTC
  workflow_dispatch:  # Allow manual trigger from GitHub UI

jobs:
  load-test:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout repository
        uses: actions/checkout@v4

      - name: Set up kubectl
        uses: azure/setup-kubectl@v3
        with:
          version: 'v1.29.0'

      - name: Configure kubeconfig
        env:
          KUBECONFIG_DATA: ${{ secrets.KUBECONFIG }}
        run: |
          # Create .kube directory
          mkdir -p $HOME/.kube
          # Write kubeconfig from GitHub secret
          printf '%s\n' "$KUBECONFIG_DATA" > $HOME/.kube/config
          # Verify connectivity and permissions
          kubectl get locusttests

      - name: Deploy LocustTest with unique name
        run: |
          # Generate unique test name with timestamp
          TEST_NAME="ecommerce-ci-$(date +%Y%m%d-%H%M%S)"
          # The later steps need it, even if the test is rejected below
          echo "TEST_NAME=${TEST_NAME}" >> $GITHUB_ENV

          # Each run has its own script, so that two runs at the same time can't mix them up
          kubectl create configmap ${TEST_NAME} --from-file=tests/locust/ecommerce_test.py

          kubectl apply -f - <<EOF
          apiVersion: locust.io/v2
          kind: LocustTest
          metadata:
            name: ${TEST_NAME}
          spec:
            image: locustio/locust:2.43.3
            testFiles:
              configMapRef: ${TEST_NAME}
            master:
              command: |
                --locustfile /lotest/src/ecommerce_test.py
                --host https://api.staging.example.com
                --users 100
                --spawn-rate 10
                --run-time 5m
              autoquit:
                # Seconds until Locust quits after the test. The default of 60 is for the web UI.
                # Leave this out if Prometheus collects the metrics of the test.
                timeout: 5
            worker:
              command: "--locustfile /lotest/src/ecommerce_test.py"
              replicas: 5
              startup:
                policy: MasterReady  # Prevents a worker from connecting late and delaying the test
            thresholds:
              p95: 800ms
              failureRatio: "1%"
          EOF

      - name: Wait for the result
        run: |
          # TestCompleted becomes True whether the test passed or failed.
          # Allow for the start of the pods and the run time of 5m.
          kubectl wait locusttest/${TEST_NAME} --for=condition=TestCompleted --timeout=10m

          # Say why, then fail this step unless the test passed
          kubectl get locusttest ${TEST_NAME} \
            -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
          test "$(kubectl get locusttest ${TEST_NAME} -o jsonpath='{.status.phase}')" = "Succeeded"

      - name: Collect test results
        if: always()  # Run even if test fails
        run: |
          # Get test status YAML
          kubectl get locusttest ${TEST_NAME} -o yaml > test-status.yaml

          # Display summary
          echo "=== Test Summary ==="
          kubectl get locusttest ${TEST_NAME}

          # Get master pod logs (job/ selector works because master always has exactly 1 pod).
          # This comes last, because it fails and ends the step if the pod is gone.
          kubectl logs job/${TEST_NAME}-master > results.log

      - name: Upload test artifacts
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: load-test-results-${{ env.TEST_NAME }}
          path: |
            results.log
            test-status.yaml
          retention-days: 30

      - name: Cleanup test resources
        if: always()
        run: kubectl delete locusttest,configmap ${TEST_NAME} --ignore-not-found
```

With the policy `MasterReady`, the workers start [after the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#start-workers-after-the-master>).

### Store the kubeconfig

In the repository on GitHub, open **Settings**, **Secrets and variables**, **Actions**, then **New repository secret**. Name the secret `KUBECONFIG` and paste the content of the kubeconfig, for example from `~/.kube/config`. GitHub accepts any text, so it needs no encoding.

### Start it and get the results

Open the tab **Actions**, select **Weekly Load Test**, then **Run workflow**. The step "Wait for the result" prints why the test passed or failed.

The results of each run are in its section **Artifacts**, also after a failure, as `load-test-results-ecommerce-ci-YYYYMMDD-HHMMSS`:

- `test-status.yaml` is the `LocustTest`. The figures are under `status.results`.
- `results.log` is the log of the master, with the statistics of Locust.

## Add a limit for one endpoint

The thresholds apply to all requests together. For anything else, such as a limit for one endpoint, the test script can decide as well. Add this to the end of `ecommerce_test.py`:

```python
from locust import events
from locust.runners import WorkerRunner

MAX_PRODUCTS_P95_MS = 400


def report(message):
    """Leave the reason where Kubernetes, and so the LocustTest, picks it up."""
    try:
        with open("/dev/termination-log", "w") as f:
            f.write(message)
    except OSError:
        pass  # not running in Kubernetes


@events.quitting.add_listener
def check_products(environment, **kwargs):
    if isinstance(environment.runner, WorkerRunner):
        return  # only the master has the full picture

    products = environment.stats.get("GET /products", "GET")
    p95 = products.get_response_time_percentile(0.95)
    if products.num_requests == 0:
        problem = "no requests were made"
    elif p95 > MAX_PRODUCTS_P95_MS:
        problem = f"p95 {p95:.0f} ms is above {MAX_PRODUCTS_P95_MS} ms"
    else:
        return

    environment.process_exit_code = 1
    report(f"GET /products: {problem}")
```

If only this rule fails, the message is:

```text
Test failed: the test script set exit code 1. Message of the test script: GET /products: p95 520 ms is above 400 ms
```

- [`environment.stats`](<https://docs.locust.io/en/stable/api.html#locust.stats.RequestStats>) has the figures of each endpoint, and of all requests in `total`.
- Keep the text short and free of secrets, because everybody who can read the `LocustTest` can read it. The operator puts it on one line and shortens it if it is long.
- Leave out text from the tested system, such as response bodies, because the pipeline prints the message.
- The same script runs outside the cluster. There, `/dev/termination-log` normally can't be written, and the script ignores that. In a pod, Kubernetes creates the file so that any user can write to it, also when the container doesn't run as root.

### Without thresholds

A test without `thresholds` fails if a single request failed or a task raised an exception, because Locust then exits with code 1. The Locust option `--exit-code-on-error` changes that code. With `thresholds`, the option has no effect.

The function above works in such a test too, for example with a version of Locust before 2.11.0. There it has to make the whole decision: set `environment.process_exit_code` to 0 or 1 in every case, and check `total.num_requests`, `total.fail_ratio`, `environment.runner.exceptions` and `locust.log.unhandled_greenlet_exception`. The message is then `Locust exited with code 1:` and the text of the script.

## What to know about the result

- **A run that ends early can pass.** The limits are checked whenever Locust quits, not only after the full run time. If the test script cuts the run short, for instance with `environment.runner.quit()`, only the number of requests in the message shows it.
- **Some failures have only an exit code.** With a syntax error, for instance, Locust quits before it can check the limits. The reason is in the log of the master.
- **Exceptions in listeners on the workers don't reach the master**, such as in a listener for `request`. The worker then exits with code 2, which normally fails the test, and the exception is in the log of the worker. Before version 2.47.0, Locust doesn't count an exception in `on_start` of a user class.
- **A worker that can't start delays the end.** Locust waits for all workers before it starts the load. If the pod of a worker can't start, the test usually fails after 2 minutes. In some cases it stays `Running`, and the pipeline only fails when `kubectl wait` gives up. [If some workers never join](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md#if-some-workers-never-join>) shows how to set a shorter limit.
