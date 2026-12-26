# Your First Load Test (10 minutes)

Learn how distributed load testing works by building a realistic test from scratch. You'll create an e-commerce scenario that simulates 100 users browsing products and viewing details.

## What you'll learn

- How Locust master and worker pods communicate and distribute load
- How to write realistic test scripts with multiple tasks and weighted behavior
- How to configure test parameters for meaningful results
- How to monitor test progress and interpret statistics

## Prerequisites

- Completed the [Quick Start](https://abdelrhmanhamouda.github.io/locust-k8s-operator/getting_started/index.md) guide
- Basic understanding of HTTP and REST APIs
- Kubernetes cluster with the operator installed

## The scenario

You're testing an e-commerce API before a big sale. You need to verify it can handle 100 simultaneous users over 5 minutes, with users primarily browsing products (75% of traffic) and occasionally viewing product details (25% of traffic).

This simulates realistic user behavior - most users browse, fewer drill into specific items.

## Step 1: Write the test script

Create a test script that simulates realistic shopping behavior:

```python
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
            name="GET /products"
        )

    @task(1)  # This task runs 1x as often (25% of requests)
    def view_product_detail(self):
        """View details for a specific product."""
        # Simulate viewing product ID 42
        self.client.get(
            "/anything/products/42",
            name="GET /products/:id"
        )
EOF
```

### What's happening here

- **`HttpUser`**: Base class for simulating HTTP clients. Each instance represents one user.
- **`wait_time = between(1, 3)`**: Adds realistic pauses between requests. Real users don't hammer APIs continuously.
- **`@task(3)` and `@task(1)`**: Task weights control distribution. Weight 3 means "run 3x as often as weight 1", giving us 75%/25% split.
- **`name` parameter**: Groups similar URLs (like `/products/42`, `/products/99`) into one statistic row. Without this, you'd see hundreds of separate rows.

The `/anything` paths belong to [go-httpbin](https://github.com/mccutchen/go-httpbin), a small mock API that accepts any request there and returns 200. You'll run it in your own cluster in the next step, so you don't need a real e-commerce backend. Only send load to systems that you own or are allowed to test.

## Step 2: Deploy the test

First, start the mock API:

```bash
kubectl create deployment shop-api --image=mccutchen/go-httpbin:2.26.0
kubectl expose deployment shop-api --port=80 --target-port=8080
kubectl rollout status deployment/shop-api --timeout=2m
```

Then, in the same namespace, create the ConfigMap:

```bash
kubectl create configmap ecommerce-test --from-file=ecommerce_test.py
```

Now create the LocustTest resource:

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
    # 100 users, spawn 10 per second, run for 5 minutes
    command: "--locustfile /lotest/src/ecommerce_test.py --host http://shop-api --users 100 --spawn-rate 10 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/ecommerce_test.py"
    replicas: 5  # Distribute 100 users across 5 workers (~20 users each)
EOF
```

### Understanding the configuration

- **`--users 100`**: Total simulated users across all workers
- **`--spawn-rate 10`**: Add 10 users per second until reaching 100 (takes 10 seconds to ramp up)
- **`--run-time 5m`**: Stop after 5 minutes
- **`replicas: 5`**: Five worker pods share the load, about 20 users each. One worker could handle this test too; five show how the load is distributed.

## Step 3: Monitor the test

Watch the test progress through its lifecycle:

```bash
kubectl get locusttest ecommerce-load -w
```

You'll see output like:

```text
NAME             PHASE      WORKERS   CONNECTED   AGE
ecommerce-load   Pending    5                      2s
ecommerce-load   Running    5          1           8s
ecommerce-load   Running    5          3           12s
ecommerce-load   Running    5          5           18s
ecommerce-load   Succeeded  5          5           6m25s
```

### What the phases mean

- **Pending**: The operator is creating the master and worker Jobs
- **Running**: The Jobs exist. The pods start, the workers connect and generate load
- **Succeeded**: Test completed successfully (ran for full 5 minutes)

You can also check individual pods:

```bash
kubectl get pods -l performance-test-name=ecommerce-load
```

Expected output:

```text
NAME                          READY   STATUS    RESTARTS   AGE
ecommerce-load-master-xxxxx   1/1     Running   0          25s
ecommerce-load-worker-xxxxx   1/1     Running   0          25s
ecommerce-load-worker-yyyyy   1/1     Running   0          25s
ecommerce-load-worker-zzzzz   1/1     Running   0          25s
ecommerce-load-worker-aaaaa   1/1     Running   0          25s
ecommerce-load-worker-bbbbb   1/1     Running   0          25s
```

You should see 6 pods total: 1 master + 5 workers.

## Step 4: Access real-time statistics

View the Locust web UI to see live statistics:

```bash
kubectl port-forward job/ecommerce-load-master 8089:8089
```

Open <http://localhost:8089> and look for:

### Key metrics to watch

- **Request statistics table**:

  - **RPS** (requests per second): Should be steady once all users spawn
  - **Response times**: Median, 95th percentile, and 99th percentile
  - **Failures**: Should be 0 for this test (the mock API answers every request with 200)

- **Charts tab**:

  - **Total Requests per Second**: Shows load distribution over time
  - **Response Times**: Visualizes latency trends
  - **Number of Users**: Shows the 10-second ramp-up to 100 users

- **Workers tab**:

  - Verify all 5 workers are connected
  - Check that users are distributed across workers

With 100 users that wait 2 seconds on average between requests, expect roughly **50 requests per second** in total.

## Step 5: Clean up

After the test completes (or if you stop it early):

```bash
kubectl delete locusttest ecommerce-load
kubectl delete configmap ecommerce-test
kubectl delete service,deployment shop-api
```

Deleting the LocustTest also removes its Jobs, pods and Service.

## What you learned

- **Distributed architecture**: Master pod coordinates, worker pods generate load
- **Realistic user simulation**: Task weights and wait times model real behavior
- **Test lifecycle**: Pending → Running → Succeeded phases
- **Resource scaling**: 5 workers shared 100 users. How many you need depends on the request rate, see [Scale worker replicas](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md)
- **Monitoring**: LocustTest status shows health, web UI shows performance metrics

## Next steps

- **[CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md)**: Run tests automatically in your pipeline (15 minutes)
- **[How-To: Configure resources](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)**: Set CPU/memory for stable tests
- **[How-To: Set up Prometheus monitoring](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md)**: Export metrics for long-term analysis
- **[API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md)**: Explore all LocustTest configuration options
