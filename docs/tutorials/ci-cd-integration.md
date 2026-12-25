---
title: CI/CD Integration (15 minutes)
description: Automate load tests in GitHub Actions pipelines
tags:
  - tutorial
  - ci-cd
  - automation
  - github-actions
---

# CI/CD Integration (15 minutes)

Automate your load tests to run on every deployment or on a schedule.

## What you'll learn

- How to run load tests in CI/CD pipelines
- How to create unique test runs per pipeline execution
- How to collect and store test results
- How to fail a pipeline when a test misses its targets, and show why

## Prerequisites

- Completed the [Your First Load Test](first-load-test.md) tutorial
- A Kubernetes cluster accessible from CI (kubeconfig or service account)
- GitHub repository (for GitHub Actions example)

## The scenario

You want weekly load tests against your staging environment, plus on-demand tests before releases. The pipeline should fail if more than 1% of the requests fail, or if the 95th percentile of the response time is above 800 ms.

## Step 1: Prepare the test script

We'll reuse the `ecommerce_test.py` from Tutorial 1. Store it in your repository:

```
your-repo/
├── .github/
│   └── workflows/
│       └── load-test.yaml
└── tests/
    └── locust/
        └── ecommerce_test.py
```

The test script should be checked into your repository at `tests/locust/ecommerce_test.py` (same content from Tutorial 1). This ensures version control and consistency across pipeline runs.

Locust knows the results, so let it decide whether the test passed. Add this to the end of `ecommerce_test.py`:

```python
import locust.log
from locust import events
from locust.runners import WorkerRunner

MAX_FAIL_RATIO = 0.01  # 1%
MAX_P95_MS = 800


def report(message):
    """Leave the reason where Kubernetes, and so the LocustTest, picks it up."""
    try:
        with open("/dev/termination-log", "w") as f:
            f.write(message)
    except OSError:
        pass  # not running in Kubernetes


@events.quitting.add_listener
def check_thresholds(environment, **kwargs):
    if isinstance(environment.runner, WorkerRunner):
        return  # only the master has the full picture

    stats = environment.stats.total
    p95 = stats.get_response_time_percentile(0.95)
    problems = []
    if stats.num_requests == 0:
        problems.append("no requests were made")
    if environment.runner.exceptions:
        problems.append("the locustfile raised an exception")
    if locust.log.unhandled_greenlet_exception:
        problems.append("a listener raised an exception, see the logs")
    if stats.fail_ratio > MAX_FAIL_RATIO:
        problems.append(f"{stats.fail_ratio:.2%} of the requests failed, the limit is {MAX_FAIL_RATIO:.2%}")
    if p95 > MAX_P95_MS:
        problems.append(f"p95 {p95:.0f} ms is above {MAX_P95_MS} ms")

    environment.process_exit_code = 1 if problems else 0
    report("; ".join(problems) or f"p95 {p95:.0f} ms, {stats.fail_ratio:.2%} of {stats.num_requests} requests failed")
```

When the test ends, Locust exits with code 0 or 1, and the LocustTest becomes `Succeeded` or `Failed`. The operator copies the text from `/dev/termination-log` into the status of the LocustTest. [Step 5](#step-5-change-what-makes-a-test-fail) has the details.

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
          EOF

          # Store test name for later steps
          echo "TEST_NAME=${TEST_NAME}" >> $GITHUB_ENV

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
          # Get master pod logs (job/ selector works because master always has exactly 1 pod)
          kubectl logs job/${TEST_NAME}-master > results.log

          # Get test status YAML
          kubectl get locusttest ${TEST_NAME} -o yaml > test-status.yaml

          # Display summary
          echo "=== Test Summary ==="
          kubectl get locusttest ${TEST_NAME}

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
- **Pass or fail**: The test script decides, and the pipeline log shows the reason

## Step 3: Configure GitHub secrets

Your workflow needs a kubeconfig to access the cluster. Add it as a GitHub secret:

1. Copy your kubeconfig content:
   ```bash
   cat ~/.kube/config
   ```

2. In GitHub: Go to **Settings** → **Secrets and variables** → **Actions** → **New repository secret**

3. Create secret `KUBECONFIG` and paste the raw kubeconfig YAML content (GitHub secrets handle arbitrary text, no encoding needed)

**Security note:** For production, use a service account with minimal permissions instead of full admin kubeconfig.

## Step 4: Run and verify

### Trigger the workflow manually

1. Go to **Actions** tab in GitHub
2. Select **Weekly Load Test** workflow
3. Click **Run workflow** → **Run workflow**

### Monitor execution

Watch the workflow run in real-time. Check each step's output:

- ✓ ConfigMap created/updated
- ✓ LocustTest deployed with unique name
- ✓ Test completed successfully, with the figures in the log

### Check artifacts

After completion (or failure), download artifacts:

1. Click on the workflow run
2. Scroll to **Artifacts** section
3. Download `load-test-results-ecommerce-ci-YYYYMMDD-HHMMSS.zip`

The artifact contains:
- `results.log` — Full Locust master output with statistics
- `test-status.yaml` — Complete LocustTest CR status

## Step 5: Change what makes a test fail

The function `check_thresholds` from step 1 holds the rules. Change the two limits at the top, or add rules of your own. [`environment.stats`](https://docs.locust.io/en/stable/api.html#locust.stats.RequestStats) has the figures for all requests (`total`) and for each endpoint (`get("GET /products", "GET")`).

The step "Wait for the result" prints the message of the `TestCompleted` condition:

| Result | Message |
|--------|---------|
| Too slow | `Locust exited with code 1: p95 910 ms is above 800 ms` |
| Too many errors | `Locust exited with code 1: 3.40% of the requests failed, the limit is 1.00%` |
| Passed | `Test completed successfully: p95 310 ms, 0.12% of 48210 requests failed` |

Good to know:

- **Without such a function, one failed request fails the test.** Locust then exits with code 1 if any request failed or the test script raised an exception. The Locust option `--exit-code-on-error` changes that code. It has no effect once the script sets `process_exit_code`.
- **Keep the message short, and free of secrets.** Everybody who can read the LocustTest can read it. Kubernetes keeps 4096 bytes. The operator puts them on one line and shows the first 1024 characters. Leave out text from the tested system, such as response bodies, because the pipeline prints the message.
- **You can run the same script on your machine.** There, `/dev/termination-log` normally cannot be written, and the script ignores that. In a pod, Kubernetes creates the file so that any user can write to it, also when the container does not run as root.
- **The rules run whenever Locust quits, not only after the full run time.** A run that is cut short, for instance because somebody stops Locust, can still pass. The number of requests in the message shows how much was sent.
- **Some failures have only an exit code.** With a syntax error, for instance, Locust quits before it can run the rules. The reason is in `results.log`.
- **The script does not see exceptions in listeners on the workers**, such as a listener for `request`. They are in the logs of the workers.
- **Locust waits for all workers before it starts.** If a worker pod cannot start, the test usually fails after 2 minutes. In some cases it stays `Running`, and the step above fails after 10 minutes. See [If some workers never join](../how-to-guides/scaling/scale-workers.md#if-some-workers-never-join) for a shorter limit.

## What you learned

✓ How to run Kubernetes-based load tests in CI/CD pipelines
✓ How to create unique test names for traceability
✓ How to collect and store test results as artifacts
✓ How to fail a pipeline when a test misses its targets, and show why
✓ How to configure scheduled and manual test execution

## Next steps

- [Production Deployment](production-deployment.md) — Configure production-grade load tests
- [Configure resources](../how-to-guides/configuration/configure-resources.md) — Optimize pod resource allocation
- [Set up OpenTelemetry](../how-to-guides/observability/configure-opentelemetry.md) — Export metrics for long-term analysis
