# Write a realistic test

This page builds a test for a web shop before a big sale. The shop has to serve 100 users at the same time for 5 minutes. Three quarters of the requests list products, and one quarter opens a single product.

It needs the operator in the cluster and takes about ten minutes. The [Quick start](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md>) installs the operator and explains the parts of a test.

## 1\. Write the test script

```bash
cat > ecommerce_test.py << 'EOF'
from locust import HttpUser, task, between

class ShopperUser(HttpUser):
    # Wait 1-3 seconds between tasks to simulate realistic user pacing
    wait_time = between(1, 3)

    @task(3)  # This task runs 3x more often (75% of requests)
    def browse_products(self):
        """Browse the product catalog."""
        # The name parameter helps identify requests in statistics
        self.client.get(
            "/anything/products",
            name="GET /products",
            timeout=10
        )

    @task(1)  # This task runs 1x as often (25% of requests)
    def view_product_detail(self):
        """View details for a specific product."""
        # Simulate viewing product ID 42
        self.client.get(
            "/anything/products/42",
            name="GET /products/:id",
            timeout=10
        )
EOF
```

What makes it realistic, and its results readable:

- **`HttpUser`** is the class for users that send HTTP requests. Each simulated user is one instance.
- **`wait_time`** adds the pauses that real users make.
- **`@task(3)` and `@task(1)`** weight the tasks, so the first one runs three times as often as the second.
- **`name`** puts similar addresses, such as `/products/42` and `/products/99`, into one row of the statistics. Without it, there would be hundreds of rows.
- **`timeout=10`** counts a request as failed if there is no answer after 10 seconds. Locust doesn't count a request that never gets an answer, so without a timeout, a server that hangs could pass the test.

## 2\. Start a target

The paths below `/anything` belong to [go-httpbin](<https://github.com/mccutchen/go-httpbin>), a small mock API that accepts any request there and answers with 200. It runs in the cluster and takes the place of the shop. Only send load to systems whose owner has agreed to it.

```bash
kubectl create deployment shop-api --image=mccutchen/go-httpbin:2.26.0
kubectl expose deployment shop-api --port=80 --target-port=8080
kubectl rollout status deployment/shop-api --timeout=2m
```

## 3\. Run the test

Create the ConfigMap with the script, and then the test, both in the namespace of the target:

```bash
kubectl create configmap ecommerce-test --from-file=ecommerce_test.py
```

```bash
kubectl apply -f - <<EOF
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: ecommerce-load
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: ecommerce-test
  master:
    # 100 users, 10 more in each second, for 5 minutes
    command: >-
      --locustfile /lotest/src/ecommerce_test.py
      --host http://shop-api
      --users 100 --spawn-rate 10 --run-time 5m
  worker:
    command: "--locustfile /lotest/src/ecommerce_test.py"
    replicas: 5
  thresholds:
    p95: 800ms
    failureRatio: "1%"
EOF
```

`--users` is the number of users of the whole test, so each of the five workers runs about 20 of them. One worker could handle this test too, and five only show how the load is spread. How many a test needs depends on its request rate, see [Scale workers](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md>).

The test fails if the 95<sup>th</sup> percentile of the response time is above 800 ms, or if more than 1% of the requests fail. [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>) describes all limits.

## 4\. Watch the test

```bash
kubectl get locusttest ecommerce-load -w
```

```text
NAME             PHASE       WORKERS   CONNECTED   AGE
ecommerce-load   Pending     5                     2s
ecommerce-load   Running     5         1           8s
ecommerce-load   Running     5         3           12s
ecommerce-load   Running     5         5           18s
ecommerce-load   Succeeded   5         5           6m25s
```

- **Pending:** the operator creates the Jobs of the master and the workers.
- **Running:** the Jobs exist. The pods start, the workers connect and send the load.
- **Succeeded:** the test ran for its 5 minutes and met both limits.

The test has six pods, one for the master and one for each worker. The master pod has a second container, the metrics exporter:

```bash
kubectl get pods -l performance-test-name=ecommerce-load
```

```text
NAME                          READY   STATUS    RESTARTS   AGE
ecommerce-load-master-xxxxx   2/2     Running   0          25s
ecommerce-load-worker-xxxxx   1/1     Running   0          25s
ecommerce-load-worker-yyyyy   1/1     Running   0          25s
ecommerce-load-worker-zzzzz   1/1     Running   0          25s
ecommerce-load-worker-aaaaa   1/1     Running   0          25s
ecommerce-load-worker-bbbbb   1/1     Running   0          25s
```

[Follow a running test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md>) explains what else the status shows.

## 5\. Look at the live figures

Forward the port of the web UI, then open [http://localhost:8089](<http://localhost:8089>):

```bash
kubectl port-forward job/ecommerce-load-master 8089:8089
```

- **Statistics:** the requests per second should be steady once all users have started. 100 users that pause for 2 seconds on average make roughly **50 requests per second** in total. The table also has the median, the 95<sup>th</sup> and the 99<sup>th</sup> percentile of the response time. There should be no failures, because the mock API answers every request with 200.
- **Charts:** the number of users grows to 100 in the first 10 seconds. Below it are the requests per second and the response times over time.
- **Workers:** all five should be connected, and the users spread evenly over them.

## 6\. Read and keep the results

The operator writes the figures of a test with thresholds to its status, where they stay after the pods are gone:

```bash
kubectl get locusttest ecommerce-load -o jsonpath='{.status.results}'
```

Locust's own table, with one row for each `name`, is at the end of the master's log:

```bash
kubectl logs job/ecommerce-load-master
```

The log goes with the test when it is deleted. There are two ways to keep more:

- **Metrics:** Locust can export them with OpenTelemetry, or Prometheus collects them from the metrics exporter of the master. See [Metrics](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md>).
- **Report files:** add `--csv` or `--html` to the command of the master, and write to a volume that is [mounted into the master](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/mount-volumes/index.md>).

## 7\. Clean up

Deleting the test also deletes its Jobs, its pods and its Service. If it still runs, this stops the load.

```bash
kubectl delete locusttest ecommerce-load
kubectl delete configmap ecommerce-test
kubectl delete service,deployment shop-api
```

To have the Jobs and pods of finished tests deleted after some time, [set a TTL](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-ttl/index.md>). The `LocustTest` itself stays until somebody deletes it.

## Split the script into several files

Small helper files can go into the same ConfigMap. Repeat `--from-file` for each of them, and a plain `import` works.

Helpers that several tests share go into a second ConfigMap, which the test names in `libConfigMapRef`. Its files can be imported in the same way:

```bash
kubectl create configmap shared-helpers --from-file=shop_helpers.py
```

```yaml
spec:
  testFiles:
    configMapRef: ecommerce-test
    libConfigMapRef: shared-helpers  # The test script can `import shop_helpers`
```

## Where to go next

- [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>): run this test from a pipeline
- [LocustTest](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md>): all fields
