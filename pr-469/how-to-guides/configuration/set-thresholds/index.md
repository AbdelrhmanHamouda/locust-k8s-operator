# Set pass/fail thresholds

With `thresholds`, a test fails if it was too slow or had too many errors. The figures of the test end up in its status, so you do not have to read the logs.

**Prerequisites:**

- Version 2.4.0 or later of the operator
- Locust 2.11.0 or later in the image of the test, and a `-f` or `--locustfile` argument in `master.command` or `master.extraArgs`

## Set the limits

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.48.0
  testFiles:
    configMapRef: checkout
  master:
    command: "-f /lotest/src/checkout.py --host https://staging.example.com --users 100 --spawn-rate 10 --run-time 5m"
  worker:
    command: "-f /lotest/src/checkout.py"
    replicas: 5
  thresholds:
    p95: 500ms
    failureRatio: "1%"
```

| Field          | Limit for                            | Values                                                                                    |
| -------------- | ------------------------------------ | ----------------------------------------------------------------------------------------- |
| `p50`          | Median of the response time          | A duration of at least `1ms` in `h`, `m`, `s` or `ms`, such as `200ms`, `1.5s` or `1m30s` |
| `p95`          | 95th percentile of the response time | As above                                                                                  |
| `p99`          | 99th percentile of the response time | As above                                                                                  |
| `failureRatio` | Share of requests that failed        | `0%` to `100%`, with up to 4 decimals. The `%` sign is needed                             |

Set at least one of them. A value that is equal to its limit passes. The limits apply to all requests of the test together, which is the row "Aggregated" in Locust's own statistics. For a limit on one endpoint, see [Add rules of your own](#add-rules-of-your-own).

Failed requests need `failureRatio`

Without thresholds, Locust fails a test if a single request failed. With thresholds, your limits decide. If you leave out `failureRatio`, a test passes even if every request failed, as long as the responses were fast enough. Set `failureRatio: "0%"` to allow no failed requests at all.

A test with thresholds also fails, whatever the limits say, if:

- no request was made
- a task raised a Python exception, or an event listener on the master did
- the test script set an exit code other than 0
- the master was stopped with SIGTERM before Locust ended by itself, for example because its pod was evicted

An exception in an event listener on a worker does not reach the master. It makes the worker exit with code 2, which normally fails the test too, with a message about the worker. Before version 2.47.0, Locust does not report an exception in `on_start` of a user class.

The Locust option `--exit-code-on-error` has no effect on a test with thresholds, because the operator always sets the exit code. If an entrypoint in your image hides that code, the operator still reads the result from the pod and fails the test.

## Read the results

```bash
kubectl get locusttest checkout -o yaml
```

```yaml
status:
  phase: Failed
  results:
    requests: 48210
    failures: 1639
    failureRatio: 3.4%
    requestsPerSecond: "160.7"
    p50Milliseconds: 85
    p95Milliseconds: 910
    p99Milliseconds: 1500
  conditions:
    - type: TestCompleted
      status: "True"
      reason: ThresholdsFailed
      message: p95 910ms is above 500ms; 3.4% of requests failed, the limit is 1%
```

Tests that failed have `results` too, unless Locust did not get as far as checking the limits. Examples are a syntax error in the test script, a master that ran out of memory and a lost node. Tests without `thresholds` never have them. The response times are rounded to whole milliseconds, and left out if no request had one. `kubectl get locusttest -o wide` shows the 95th percentile and the failure ratio as columns.

The reason of the `TestCompleted` condition says what happened:

| Phase       | Reason                   | Example message                                                                                                                                                                                            |
| ----------- | ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Succeeded` | `TestSucceeded`          | `Test completed successfully: 48210 requests, 0.12% failed, p50 85ms, p95 310ms, p99 480ms`                                                                                                                |
| `Failed`    | `ThresholdsFailed`       | `p95 910ms is above 500ms; 3.4% of requests failed, the limit is 1%`                                                                                                                                       |
| `Failed`    | `TestFailed`             | `Test failed: no requests were made`                                                                                                                                                                       |
| `Failed`    | `MasterDisrupted`        | `Locust was told to stop (SIGTERM) before it ended by itself. The pod failed with reason EvictionByEvictionAPI: Eviction API: evicting. To run the test again, delete the LocustTest and create it again.` |
| `Failed`    | `ThresholdsNotEvaluated` | `The thresholds could not be evaluated: Locust exited with code 0, but there is no result`                                                                                                                 |

`ThresholdsNotEvaluated` means that nobody knows whether the limits were met, so the test does not pass. The logs of the master pod say more.

A test never passes without its results. If the master pod disappears while the operator is not running, for example with a [TTL of 0](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/#ttl-of-0), the test fails with `ThresholdsNotEvaluated`. If Locust failed anyway, the reason is `TestFailed`, and the message says that the results are not available.

## Add rules of your own

The test script can have more rules, for example for one endpoint. Set an exit code when Locust quits, and write the reason to `/dev/termination-log`:

```python
from locust import events
from locust.runners import WorkerRunner


@events.quitting.add_listener
def check_payment(environment, **kwargs):
    if isinstance(environment.runner, WorkerRunner):
        return  # only the master has the full picture

    # Requests are listed under their path, unless the script gives them a name
    payment = environment.stats.get("/payment", "POST")
    p95 = payment.get_response_time_percentile(0.95)
    if payment.num_requests == 0:
        problem = "no requests were made"
    elif p95 > 1500:
        problem = f"p95 {p95:.0f} ms is above 1500 ms"
    else:
        return

    environment.process_exit_code = 1
    with open("/dev/termination-log", "w") as f:
        f.write(f"payment: {problem}")
```

The test then fails with the reason `TestFailed` and this message, or with `ThresholdsFailed` if a limit was exceeded as well:

```text
Test failed: the test script set exit code 1. Message of the test script: payment: p95 1800 ms is above 1500 ms
```

- Use the event `quitting`, as above. The operator collects the exit code and the text right after it. Text that is written later, for example in a listener for `quit`, replaces the result. If the exit code is 0, the test then fails with `ThresholdsNotEvaluated`. With any other code, it fails with `TestFailed` and has no results.
- Your script can make a test fail. Setting the exit code 0 has no effect, so a test that exceeded a limit still fails. This is no protection against a script that is written to get around the limits, because it runs in the same process as the check.
- Keep the text short, and free of secrets. The operator shows up to 1024 characters of it. Everybody who can read the LocustTest can read it.

## The locustfile argument

To check the limits, the operator loads a small script of its own in the master, before yours. It changes the last `-f` or `--locustfile` argument of the master from `-f <your value>` to `-f /locust-operator/locust_operator_thresholds.py,<your value>`. The worker command does not change.

Lists of files need Locust 2.11.0. What such a list may contain depends on the version:

| Your value                                   | Works with                                                           |
| -------------------------------------------- | -------------------------------------------------------------------- |
| A file, `/lotest/src/checkout.py`            | 2.11.0 or later. Before 2.23.0, its name must not end in `locust.py` |
| A list of files, `a.py,b.py`                 | 2.11.0 or later                                                      |
| A name without `.py`, `checkout`             | Not reliable. Add `.py`                                              |
| A directory, `/lotest/src`                   | 2.27.0 or later                                                      |
| A URL, `https://example.com/checkout.py`     | 2.23.0 or later                                                      |
| `-`, which fetches the files from the master | Never on the master. A worker can use it                             |
| No argument, or one without a value          | Never                                                                |

The webhook rejects a test with one of the last two. If the webhook is off, the test becomes `Failed` before any pod is created, with the reason `ThresholdsInvalid`. The operator cannot know the version of Locust in your image. If it does not support the value, Locust ends with an error at the start and the test fails.

If the locustfile comes from an environment variable or a configuration file, add `-f` to `master.command`.

## Good to know

- **Response times are rounded.** Locust rounds the times it uses for percentiles: from 100 ms on, it keeps two digits, so 912 ms counts as 910 ms, and 1512 ms as 1500 ms. A percentile of 1049 ms can therefore pass a limit of `1s`. Choose limits accordingly.
- **The results cover what Locust has counted at the end.** With `--reset-stats`, that is the time after all users were started. If you start a test again in the web UI, it is the last run.
- **Set a timeout for requests.** A request that still waits for an answer at the end is not counted, so a server that hangs does not show in the results. With `self.client.get("/", timeout=10)` it counts as failed after 10 seconds, and `failureRatio` can catch it.
- **`autostart: false` works.** The limits are checked when Locust quits, not when a run stops. Such a test doesn't quit by itself, so [quit Locust on the master](https://abdelrhmanhamouda.github.io/locust-k8s-operator/faq/#how-do-i-control-a-test-from-the-web-ui) with `kill -INT 1` to get a result.
- **A master that is stopped early fails the test.** Kubernetes sends SIGTERM when it evicts or preempts the pod, or drains its node, and when somebody deletes the pod. The figures then cover only a part of the test, so it fails with `MasterDisrupted`, whatever they were. The same happens if somebody sends the signal.
- **Without thresholds, an evicted test can look like a pass.** Locust exits with code 0 after SIGTERM if no request had failed. The operator sees that the pod is being stopped, so the test still fails with `MasterDisrupted`. It can pass if the operator was not running at that moment, for example because it was on the same drained node, or, before Kubernetes 1.38, if the pod exceeded its own `ephemeral-storage` limit ([kubernetes/kubernetes#141483](https://github.com/kubernetes/kubernetes/issues/141483)).
- **Custom clients should report a response time.** If no request has one, a test with a limit for a percentile fails with `ThresholdsNotEvaluated`. Requests with `response_time=None` don't count for the percentiles. HTTP users always report a time.
- **The limits are fixed once the test exists**, like the rest of the spec. To change them, delete the test and create it again.
- **Some names are taken** in a test with thresholds: the volume `locust-operator`, everything below the path `/locust-operator`, and the annotations `locust.io/thresholds` and `locust.io/thresholds-script`. The script is in the second one, so `kubectl describe pod` shows it.
- **The nodes must support downward API volumes and termination messages.** Some virtual nodes and sandboxed runtimes lack one of the two, and we have not tested any of them. Without termination messages, a test that met its limits fails with `ThresholdsNotEvaluated`.
- **With OpenTelemetry**, Locust reports the list of files as the resource attribute `filename`. For the master, it contains the path of the operator's script.
- **`locust.io/v1` has no thresholds.** They are lost if a test is written through the v1 API, like the other fields that only v2 has.

## Related guides

- [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md): fail a pipeline when a test misses its targets
- [Monitor test status and health](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md): phases, conditions and messages
- [API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/#thresholdsconfig): all fields
