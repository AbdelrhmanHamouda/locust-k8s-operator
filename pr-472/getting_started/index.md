# Quick Start (5 minutes)

Get your first distributed load test running on Kubernetes.

## Prerequisites

- Kubernetes cluster (any: Minikube, Kind, GKE, EKS, AKS)
- kubectl configured
- Helm 3 installed

## 1. Install the operator

If your cluster manages its operators with OLM, [install the bundle](https://abdelrhmanhamouda.github.io/locust-k8s-operator/olm/index.md) instead.

```bash
# Add the Helm repository
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update

# Install the operator into a dedicated namespace
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace
```

## 2. Create a test script

```bash
cat > demo_test.py << 'EOF'
from locust import HttpUser, between, task

class DemoUser(HttpUser):
    wait_time = between(1, 2)  # Pause 1-2 seconds between requests

    @task  # Define a task that users will execute
    def get_homepage(self):
        # Simple test that requests the homepage repeatedly
        self.client.get("/", timeout=10)
EOF
```

## 3. Deploy the test as ConfigMap

```bash
# Make your test script available to Kubernetes pods
kubectl create configmap demo-test --from-file=demo_test.py
```

## 4. Run the load test

Start a small web server in the cluster as the target. Only send load to systems that you own or are allowed to test.

```bash
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m
```

Then start the test in the same namespace:

```bash
kubectl apply -f - <<EOF
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3  # Use a specific version
  testFiles:
    configMapRef: demo-test  # Reference the test script ConfigMap
  master:
    # Run with 10 users, spawning 2 per second, for 1 minute
    command: "--locustfile /lotest/src/demo_test.py --host http://demo-target --users 10 --spawn-rate 2 --run-time 1m"
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2  # Distribute load across 2 worker pods
EOF
```

## 5. Watch the results

```bash
# Monitor test progress
kubectl get locusttest demo -w
```

You'll see output like this:

```text
NAME   PHASE     WORKERS   CONNECTED   AGE
demo   Pending   2                      2s
demo   Running   2          2           15s
demo   Succeeded 2          2           2m20s
```

The load stops after 1 minute. The master stays for another minute, so that you can look at the web UI.

To access the Locust web UI and view real-time statistics:

```bash
# Forward the master pod's port to your local machine
kubectl port-forward job/demo-master 8089:8089
```

Then open <http://localhost:8089> in your browser to see request statistics, response times, and charts.

## Cleanup

```bash
kubectl delete locusttest demo
kubectl delete configmap demo-test
kubectl delete service,deployment demo-target
```

To remove the operator as well, see [Uninstalling the Chart](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#uninstalling-the-chart).

## What's Next?

- **[Locust on Kubernetes guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/locust-on-kubernetes/index.md)** - How distributed Locust maps onto Kubernetes, the deployment options, CI usage and scaling
- **[Your First Load Test](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md)** - Build a realistic test with multiple scenarios (10 minutes)
- **[CI/CD Integration](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md)** - Automate tests in your pipeline (15 minutes)
- **[Helm values](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/#configuration)** - All settings of the operator, such as default resources and metrics
- **[API Reference](https://abdelrhmanhamouda.github.io/locust-k8s-operator/api_reference/index.md)** - Complete LocustTest CR specification
