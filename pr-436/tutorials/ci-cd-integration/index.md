# CI/CD Integration (15 minutes)

Automate your load tests to run on every deployment or on a schedule.

## What you'll learn

- How to run load tests in CI/CD pipelines
- How to create unique test runs per pipeline execution
- How to collect and store test results
- How to fail a pipeline when a test misses its targets, and show why

## Prerequisites

- Completed the [Your First Load Test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md) tutorial
- A Kubernetes cluster accessible from CI (kubeconfig or service account)
- GitHub repository (for GitHub Actions example)

## The scenario

You want weekly load tests against your staging environment, plus on-demand tests before releases. The pipeline should fail if more than 1% of the requests fail, or if the 95th percentile of the response time is above 800 ms.

## Step 1: Prepare the test script

We'll reuse the `ecommerce_test.py` from Tutorial 1. Store it in your repository:

```text
your-repo/
├── .github/
│   └── workflows/
│       └── load-test.yaml
└── tests/
    └── locust/
        └── ecommerce_test.py
```

The test script should be checked into your repository at `tests/locust/ecommerce_test.py` (same content from Tutorial 1). This ensures version control and consistency across pipeline runs.

The script only describes the load. What makes the test fail goes into the LocustTest, in the next step.

## Step 2: Create the GitHub Actions workflow

Create `.github/workflows/load-test.yaml`:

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
        run: |
          # Create .kube directory
          mkdir -p $HOME/.kube
          # Write kubeconfig from GitHub secret
          echo "${{ secrets.KUBECONFIG }}" > $HOME/.kube/config
          # Verify connectivity
          kubectl cluster-info

      - name: Create/update test ConfigMap
        run: |
          # Use --dry-run + kubectl apply for idempotency
          kubectl create configmap ecommerce-test \
            --from-file=tests/locust/ecommerce_test.py \
            --dry-run=client -o yaml | kubectl apply -f -

      - name: Deploy LocustTest with unique name
        run: |
          # Generate unique test name with timestamp
          TEST_NAME="ecommerce-ci-$(date +%Y%m%d-%H%M%S)"
          # The later steps need it, even if the test is rejected below
          echo "TEST_NAME=${TEST_NAME}" >> $GITHUB_ENV

          kubectl apply -f - <<EOF
          apiVersion: locust.io/v2
          kind: LocustTest
          metadata:
            name: ${TEST_NAME}
          spec:
            image: locustio/locust:2.43.3
            testFiles:
              configMapRef: ecommerce-test
            master:
              command: |
                --locustfile /lotest/src/ecommerce_test.py
                --host https://api.staging.example.com
                --users 100
                --spawn-rate 10
                --run-time 5m
            worker:
              command: "--locustfile /lotest/src/ecommerce_test.py"
              replicas: 5
            thresholds:
              p95: 800ms
              failureRatio: "1%"
          EOF

      - name: Wait for the result
        run: |
          # TestCompleted becomes True whether the test passed or failed.
          # Allow for pod scheduling + 5m run time + 1m autoquit.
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
        run: kubectl delete locusttest ${TEST_NAME} --ignore-not-found
```

**Key workflow features:**

- **Scheduled execution**: `cron: '0 2 * * 1'` runs every Monday at 2 AM
- **Manual trigger**: `workflow_dispatch` allows on-demand runs from GitHub UI
- **Unique test names**: `$(date +%Y%m%d-%H%M%S)` prevents name conflicts
- **Idempotent ConfigMap**: `--dry-run=client -o yaml | kubectl apply` updates existing ConfigMap
- **Result collection**: Logs and YAML saved as GitHub artifacts
- **Pass or fail**: `thresholds` decides, and the pipeline log shows the reason

The test becomes `Failed` if the 95th percentile of the response time is above 800 ms or more than 1% of the requests failed. Without `failureRatio`, failed requests alone would not fail it. `thresholds` needs version 2.4.0 or later of the operator, and Locust 2.11.0 or later. [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md) describes all limits.

## Step 3: Configure GitHub secrets

Your workflow needs a kubeconfig to access the cluster. Add it as a GitHub secret:

1. Copy your kubeconfig content:

   ```bash
   cat ~/.kube/config
   ```

1. In GitHub: Go to **Settings** → **Secrets and variables** → **Actions** → **New repository secret**

1. Create secret `KUBECONFIG` and paste the raw kubeconfig YAML content (GitHub secrets handle arbitrary text, no encoding needed)

**Security note:** For production, use a service account with minimal permissions instead of full admin kubeconfig.

## Step 4: Run and verify

### Trigger the workflow manually

1. Go to **Actions** tab in GitHub
1. Select **Weekly Load Test** workflow
1. Click **Run workflow** → **Run workflow**

### Monitor execution

Watch the workflow run in real-time. Check each step's output:

- ✓ ConfigMap created/updated
- ✓ LocustTest deployed with unique name
- ✓ Test completed successfully, with the figures in the log

### Check artifacts

After completion (or failure), download artifacts:

1. Click on the workflow run
1. Scroll to **Artifacts** section
1. Download `load-test-results-ecommerce-ci-YYYYMMDD-HHMMSS.zip`

The artifact contains:

- `results.log` — Full Locust master output with statistics
- `test-status.yaml` — Complete LocustTest CR status, with the figures of the test under `status.results`

## Step 5: Add rules of your own

The step "Wait for the result" prints the message of the `TestCompleted` condition:

| Result          | Message                                                                                     |
| --------------- | ------------------------------------------------------------------------------------------- |
| Too slow        | `p95 910ms is above 800ms`                                                                  |
| Too many errors | `3.4% of requests failed, the limit is 1%`                                                  |
| Passed          | `Test completed successfully: 48210 requests, 0.12% failed, p50 85ms, p95 310ms, p99 480ms` |

The limits apply to all requests together. For anything else, such as a limit for one endpoint, let the test script decide as well. Add this to the end of `ecommerce_test.py`:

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

If only this rule fails, the message is `Test failed: the test script set exit code 1. Message of the test script: GET /products: p95 520 ms is above 400 ms`. [`environment.stats`](https://docs.locust.io/en/stable/api.html#locust.stats.RequestStats) has the figures for each endpoint and for all requests (`total`).

Good to know:

- **Without `thresholds`, one failed request fails the test.** Locust then exits with code 1 if any request failed or a task raised an exception. The Locust option `--exit-code-on-error` changes that code. With `thresholds`, the option has no effect.
- **The function also works without `thresholds`**, for example with a version of Locust before 2.11.0. Then set `environment.process_exit_code` to 0 or 1 in every case, and check `total.num_requests`, `total.fail_ratio`, `environment.runner.exceptions` and `locust.log.unhandled_greenlet_exception` yourself. The message is `Locust exited with code 1:` and your text.
- **Keep the text short, and free of secrets.** Everybody who can read the LocustTest can read it. The operator puts it on one line and shortens it if it is long. Leave out text from the tested system, such as response bodies, because the pipeline prints the message.
- **You can run the same script on your machine.** There, `/dev/termination-log` normally cannot be written, and the script ignores that. In a pod, Kubernetes creates the file so that any user can write to it, also when the container does not run as root.
- **The limits are checked whenever Locust quits, not only after the full run time.** A run that the test script cuts short, for instance with `environment.runner.quit()`, can still pass. The number of requests in the message shows how much was sent.
- **Some failures have only an exit code.** With a syntax error, for instance, Locust quits before it can check the limits. The reason is in `results.log`.
- **Exceptions in listeners on the workers do not reach the master**, such as in a listener for `request`. The worker then exits with code 2, which normally fails the test, and the exception is in the logs of the worker. Before version 2.47.0, Locust does not count an exception in `on_start` of a user class.
- **Locust waits for all workers before it starts.** If a worker pod cannot start, the test usually fails after 2 minutes. In some cases it stays `Running`, and the step above fails after 10 minutes. See [If some workers never join](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/#if-some-workers-never-join) for a shorter limit.

## What you learned

- How to run Kubernetes-based load tests in CI/CD pipelines
- How to create unique test names for traceability
- How to collect and store test results as artifacts
- How to fail a pipeline when a test misses its targets, and show why
- How to configure scheduled and manual test execution

## Next steps

- [Production Deployment](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/production-deployment/index.md) — Configure production-grade load tests
- [Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md) — Optimize pod resource allocation
- [Set up OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) — Export metrics for long-term analysis
