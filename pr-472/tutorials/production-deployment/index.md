# Production Deployment (20 minutes)

Run a larger load test on dedicated nodes, with resource limits and OpenTelemetry.

## Prerequisites

- Completed the [CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md) tutorial
- (Optional) An OpenTelemetry Collector, and a [Locust image with the OpenTelemetry packages](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#prerequisites)

## The scenario

You're running a 1000-user production load test against your staging environment. The test needs:

- Dedicated nodes (no interference with production workloads)
- Resource limits (predictable cluster usage)
- Metrics export to your observability stack
- 30-minute sustained test with monitoring

## Step 1: Enhanced test script

This script extends the `ecommerce_test.py` from Tutorial 1. Each user logs in once and looks at products of its own:

```python
# production_test.py
from locust import HttpUser, task, between
import logging
import os
import uuid

PASSWORD = os.environ["SHOP_PASSWORD"]  # From a Secret, see step 4

class ProductionShopperUser(HttpUser):
    """Production-grade e-commerce load test with authentication and realistic behavior."""

    wait_time = between(1, 3)  # Realistic user pacing: 1-3 seconds between actions

    def on_start(self):
        """Called once when user starts - simulate authentication."""
        self.user_id = str(uuid.uuid4())
        # Authenticate with the API
        response = self.client.post("/api/v1/auth/login", json={
            "username": "loadtest@example.com",
            "password": PASSWORD
        }, name="Login", timeout=10)

        if response.status_code == 200:
            # Store auth token for subsequent requests
            self.auth_token = response.json().get("token")
            self.client.headers.update({"Authorization": f"Bearer {self.auth_token}"})
            logging.info("User authenticated successfully")
        else:
            logging.error(f"Authentication failed: {response.status_code}")

    @task(5)  # 50% of requests - most common action
    def browse_products(self):
        """Browse product catalog - main landing page."""
        self.client.get("/api/v1/products", name="Browse Products", timeout=10)

    @task(2)  # 20% of requests
    def search_products(self):
        """Search for specific products."""
        search_terms = ["laptop", "phone", "tablet", "monitor"]
        term = search_terms[hash(str(self.user_id)) % len(search_terms)]
        self.client.get(f"/api/v1/products?q={term}", name="Search Products", timeout=10)

    @task(2)  # 20% of requests
    def view_product_detail(self):
        """View specific product details."""
        # Simulate viewing different products
        product_id = 1000 + (hash(str(self.user_id)) % 100)
        self.client.get(f"/api/v1/products/{product_id}", name="View Product Detail", timeout=10)

    @task(1)  # 10% of requests
    def add_to_cart(self):
        """Add product to shopping cart."""
        product_id = 1000 + (hash(str(self.user_id)) % 100)
        self.client.post("/api/v1/cart", json={
            "product_id": product_id,
            "quantity": 1
        }, name="Add to Cart", timeout=10)

    def on_stop(self):
        """Called when user stops - cleanup if needed."""
        logging.info("User session ended")
```

Don't write passwords into the script, because it ends up in a ConfigMap. [Inject secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md) shows all ways to pass them to a test.

## Step 2: Prepare dedicated nodes

On shared nodes, the workers compete with other pods for CPU. That slows down your services and makes the results less reliable. Label the nodes that should run the test:

```bash
kubectl label nodes worker-node-1 worker-node-2 worker-node-3 workload-type=load-testing
```

To keep other pods off these nodes, taint them as well:

```bash
kubectl taint nodes worker-node-1 worker-node-2 worker-node-3 workload-type=load-testing:NoSchedule
```

## Step 3: Write the LocustTest

Save this as `production-load-test.yaml`:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: production-load-test
  namespace: load-testing
spec:
  image: locustio/locust-otel:2.48.0  # Contains the OpenTelemetry packages. Without OpenTelemetry, use locustio/locust:2.48.0
  testFiles:
    configMapRef: production-test
  env:
    secretRefs:
      - name: shop-login  # Sets SHOP_PASSWORD
  master:
    command: |
      --locustfile /lotest/src/production_test.py
      --host https://api.staging.example.com
      --users 1000
      --spawn-rate 50
      --run-time 30m
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"
        cpu: "1000m"
  worker:
    command: "--locustfile /lotest/src/production_test.py"
    replicas: 20  # Example, size this from your own measurement
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"
        # No CPU limit, because it can throttle the load generation
  scheduling:
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: workload-type
                  operator: In
                  values:
                    - load-testing  # Only schedule on labeled nodes
    tolerations:  # Only needed if the nodes are tainted
      - key: "workload-type"
        operator: "Equal"
        value: "load-testing"
        effect: "NoSchedule"
  observability:  # Leave this out if you don't use OpenTelemetry
    openTelemetry:
      enabled: true
      endpoint: "http://otel-collector.monitoring:4317"  # http:// means no TLS, https:// means TLS
      protocol: "grpc"  # or "http/protobuf"
      extraEnvVars:
        OTEL_METRIC_EXPORT_INTERVAL: "10000"  # Every 10 seconds instead of every minute
        OTEL_RESOURCE_ATTRIBUTES: "environment=staging,team=platform"
```

The resources are [values to start with](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/#resource-sizing-guidelines). The number of workers depends on the request rate, not the user count. See [Scale worker replicas](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md).

## Step 4: Deploy the test

```bash
kubectl create namespace load-testing

# Create the Secret with the password for the login
kubectl create secret generic shop-login \
  --from-literal=SHOP_PASSWORD=test-password \
  --namespace load-testing

# Create ConfigMap from enhanced test script
kubectl create configmap production-test \
  --from-file=production_test.py \
  --namespace load-testing

# Apply the LocustTest CR
kubectl apply -f production-load-test.yaml
```

## Step 5: Monitor and verify

### Watch test progression

```bash
# Monitor test status (watch mode)
kubectl get locusttest production-load-test -n load-testing -w

# Expected progression:
# NAME                     PHASE       WORKERS   CONNECTED   AGE
# production-load-test     Pending     20                     5s
# production-load-test     Running     20         20          45s
# production-load-test     Succeeded   20         20          31m
```

### Check status conditions

```bash
kubectl get locusttest production-load-test -n load-testing \
  -o jsonpath='{.status.conditions}' | jq .
```

`PodsHealthy` should be `True`. See [Monitor test status](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/monitor-test-status/index.md) if it isn't.

### Check node placement

The NODE column should only show your labeled nodes:

```bash
kubectl get pods -l performance-test-name=production-load-test -n load-testing -o wide
```

### Verify OpenTelemetry

```bash
kubectl get pod -l performance-test-pod-name=production-load-test-master \
  -n load-testing -o yaml | grep OTEL_
```

In your tracing backend, such as Jaeger or Tempo, filter by `service.name=production-load-test`. For metrics, see the [queries for Prometheus](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/#step-4-query-traces-and-metrics).

### Access real-time Locust UI

```bash
# Port-forward to master pod
kubectl port-forward -n load-testing \
  job/production-load-test-master 8089:8089

# Open http://localhost:8089 in browser
```

## Next steps

- [Set pass/fail thresholds](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md): fail the test if it is too slow or has too many errors
- [Security best practices](https://abdelrhmanhamouda.github.io/locust-k8s-operator/security/index.md): RBAC, secrets and network policies
