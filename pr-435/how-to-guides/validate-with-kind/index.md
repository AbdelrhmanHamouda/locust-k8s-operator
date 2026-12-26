# Validate with Kind Cluster

This guide provides quick commands to validate the Locust K8s operator deployment on a local Kind cluster. It combines the official [Helm deployment guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md) with local development best practices to help you verify the operator works correctly.

## Overview

You'll learn how to:

1. Create a local Kind cluster
1. Deploy the operator via Helm (from the published Helm repository)
1. Run a simple distributed load test
1. Verify the operator works correctly

This validation process is useful for:

- **New users**: Quickly try the operator before production deployment
- **Contributors**: Validate changes during local development
- **CI/CD**: Automated testing in ephemeral environments

## Prerequisites

Ensure you have installed:

- **Docker**: Running Docker daemon
- **kubectl**: Kubernetes CLI
- **Helm 3.x**: Package manager for Kubernetes
- **Kind**: Kubernetes in Docker

Install Prerequisites

```bash
# macOS (using Homebrew)
brew install kubectl helm kind


# Verify installations
kubectl version --client
helm version
kind version
```

## Quick Start

For experienced users, here's the complete validation flow:

```bash
# 1. Create cluster
kind create cluster --name locust-test

# 2. Install operator
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator --namespace locust-system --create-namespace

# 3. Create a target in the cluster, and the test
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m
kubectl create configmap demo-test --from-literal=demo_test.py='
from locust import HttpUser, between, task
class DemoUser(HttpUser):
    wait_time = between(1, 2)
    @task
    def get_homepage(self):
        self.client.get("/")
'

# 4. Run test
kubectl apply -f - <<EOF
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: demo-test
  master:
    command: "--locustfile /lotest/src/demo_test.py --host http://demo-target --users 10 --spawn-rate 2 --run-time 1m"
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
EOF

# 5. Watch progress
kubectl get locusttest demo -w
```

## Step-by-Step Guide

### Step 1: Create Kind Cluster

Create a dedicated Kind cluster for testing:

```bash
kind create cluster --name locust-test
```

**Validate the cluster is ready:**

```bash
# Check cluster info
kubectl cluster-info --context kind-locust-test

# Verify nodes are ready
kubectl get nodes
```

Expected output:

```text
NAME                        STATUS   ROLES           AGE   VERSION
locust-test-control-plane   Ready    control-plane   30s   v1.29.2
```

### Step 2: Install Operator via Helm

Add the Helm repository and install the operator:

```bash
# Add the Locust K8s Operator Helm repository
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update

# Install the operator into locust-system namespace
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace
```

**Validate the operator is running:**

```bash
# Check pods status (should see operator pods running)
kubectl get pods -n locust-system

# View operator logs
kubectl logs -f -n locust-system -l app.kubernetes.io/name=locust-k8s-operator
```

Expected output (the chart deploys 2 replicas by default for high availability):

```text
NAME                               READY   STATUS    RESTARTS   AGE
locust-operator-5d8b6c7f9d-abcde   1/1     Running   0          30s
locust-operator-5d8b6c7f9d-fghij   1/1     Running   0          30s
```

Verify CRD Registration

```bash
kubectl get crd locusttests.locust.io
```

You should see the `LocustTest` custom resource definition registered.

### Step 3: Create Test Script

Create a simple Locust test script as a ConfigMap:

```bash
# Create the test script
cat > demo_test.py << 'EOF'
from locust import HttpUser, between, task

class DemoUser(HttpUser):
    wait_time = between(1, 2)

    @task
    def get_homepage(self):
        # Simple test that requests the homepage
        self.client.get("/")
EOF

# Deploy the test script as a ConfigMap
kubectl create configmap demo-test --from-file=demo_test.py
```

**Validate ConfigMap creation:**

```bash
kubectl get configmap demo-test
kubectl describe configmap demo-test
```

Alternative: Inline ConfigMap

You can also create the ConfigMap inline without a separate file:

```bash
kubectl create configmap demo-test --from-literal=demo_test.py='
from locust import HttpUser, between, task
class DemoUser(HttpUser):
    wait_time = between(1, 2)
    @task
    def get_homepage(self):
        self.client.get("/")
'
```

### Step 4: Deploy LocustTest CR

Start a small web server in the cluster as the target. Only send load to systems that you own or are allowed to test.

```bash
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m
```

In the same namespace, create a `LocustTest` custom resource to run the load test:

```bash
kubectl apply -f - <<EOF
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: demo
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: demo-test
  master:
    command: "--locustfile /lotest/src/demo_test.py --host http://demo-target --users 10 --spawn-rate 2 --run-time 1m"
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
EOF
```

This creates a distributed load test with:

- **Target**: `http://demo-target` (the web server in the cluster)
- **Users**: 10 concurrent users
- **Spawn rate**: 2 users per second
- **Duration**: 1 minute
- **Workers**: 2 worker replicas

### Step 5: Watch Test Execution

Monitor the test as it progresses through its phases:

```bash
# Watch the LocustTest status
kubectl get locusttest demo -w
```

**Expected progression:**

```text
NAME   PHASE       WORKERS   CONNECTED   AGE
demo   Pending     2                     2s
demo   Running     2         2           15s
demo   Succeeded   2         2           2m20s
```

**View detailed status:**

```bash
# View all resources created by the operator
kubectl get locusttests,jobs,pods

# Check master job logs
kubectl logs job/demo-master

# Check worker job logs
kubectl logs -l performance-test-pod-name=demo-worker --prefix=true
```

Understanding Test Phases

The `LocustTest` CR transitions through these phases:

- **Pending**: Operator is creating resources (master Job, worker Job, Service)
- **Running**: The Jobs exist. Their pods start and execute the test
- **Succeeded**: Test completed successfully (master job finished)
- **Failed**: Test encountered errors (check conditions and logs for details)

### Step 6: Access Locust Web UI (Optional)

While the test is running, you can access the Locust web UI:

```bash
# Port-forward to access the web UI
kubectl port-forward job/demo-master 8089:8089
```

Then open http://localhost:8089 in your browser to see:

- Request statistics (RPS, response times, failures)
- Response time charts
- Real-time test progress
- Worker status

Web UI Availability

The web UI is only available while the master pod is running. After the test completes (1 minute runtime, then 60 seconds of autoquit), the master pod moves to `Completed` state and port-forwarding no longer works — use `kubectl logs job/demo-master` to view the final results instead.

### Step 7: Cleanup

Remove test resources and optionally the cluster:

```bash
# Delete the test (also removes the master Job, worker Job, and Service)
kubectl delete locusttest demo

# Delete the ConfigMap and the target
kubectl delete configmap demo-test
kubectl delete service,deployment demo-target

# Uninstall the operator (optional)
helm uninstall locust-operator -n locust-system

# Delete the Kind cluster when done
kind delete cluster --name locust-test
```

## Verification Checklist

Use this checklist to ensure everything is working correctly:

### ✅ Operator Installation

- Operator pods are running in `locust-system` namespace
- Operator logs show successful startup (no errors)
- CRD `locusttests.locust.io` is registered

```bash
kubectl get crd locusttests.locust.io
```

### ✅ Test Execution

- LocustTest CR transitions from `Pending` → `Running` → `Succeeded`
- Master job is created and completes successfully
- Worker Job creates 2 worker pods
- Worker pods become ready (CONNECTED count matches WORKERS count)

### ✅ Validation Commands

```bash
# Check LocustTest status
kubectl get locusttest demo -o jsonpath='{.status.phase}'

# Verify that the worker pods became ready
kubectl get locusttest demo -o jsonpath='{.status.connectedWorkers}'

# Check master job succeeded
kubectl get job demo-master -o jsonpath='{.status.succeeded}'
```

## Troubleshooting

### Operator Pods Not Starting

**Symptoms**: Operator pods stuck in `Pending`, `CrashLoopBackOff`, or `ImagePullBackOff`

```bash
# Check pod details
kubectl describe pods -n locust-system

# View previous logs if pod restarted
kubectl logs -n locust-system -l app.kubernetes.io/name=locust-k8s-operator --previous
```

**Common causes**:

- Insufficient cluster resources (CPU/memory)
- Image pull issues (check Docker Hub rate limits)
- RBAC permissions (check ServiceAccount and Roles)

### LocustTest Stays in Pending

**Symptoms**: LocustTest CR remains in `Pending` phase, Jobs missing

```bash
# Check LocustTest details and events
kubectl describe locusttest demo

# View recent cluster events
kubectl get events --sort-by='.lastTimestamp'
```

**Common causes**:

- A quota on Jobs or Services, an admission policy or a missing permission blocks a resource (`Ready` condition with the reason `ResourceForbidden`)
- An admission webhook is unreachable (reason `ResourceCreateFailed`)
- Resources of an earlier test with the same name are still being deleted (reason `WaitingForDeletion`)
- Operator not reconciling (check operator logs)

### Workers Don't Connect

**Symptoms**: The load does not start. The `CONNECTED` count is below `WORKERS` if worker pods have not become ready. If it is not, the pods run but cannot reach the master

```bash
# Check worker pods
kubectl get pods -l performance-test-pod-name=demo-worker

# See how many workers the master is waiting for
kubectl logs job/demo-master

# Check worker pod logs
kubectl logs -l performance-test-pod-name=demo-worker

# Verify service exists
kubectl get svc demo-master

# Check service endpoints
kubectl get endpoints demo-master
```

**Common causes**:

- Service not created or misconfigured
- Network policy blocking traffic
- Workers using wrong master address
- Locust version mismatch between master and workers

### Test Fails or Times Out

**Symptoms**: Test transitions to `Failed` phase or hangs indefinitely

```bash
# Check master logs for errors
kubectl logs job/demo-master

# Check worker logs for errors
kubectl logs -l performance-test-pod-name=demo-worker --tail=50
```

**Common causes**:

- Target host unreachable (DNS, firewall, internet access)
- Locust script errors (Python syntax, import errors)
- Insufficient resources (CPU/memory limits too low)
- Timeout too short for test workload

## Advanced Testing

### Testing with Local Builds

To test local changes to the operator code:

```bash
# Build and load local image
make docker-build IMG=locust-k8s-operator:dev
kind load docker-image locust-k8s-operator:dev --name locust-test

# Install with local image
helm install locust-operator ./charts/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace \
  --set image.repository=locust-k8s-operator \
  --set image.tag=dev \
  --set image.pullPolicy=IfNotPresent
```

### Testing Production Configuration

Test resource limits, node affinity, and other production features:

```bash
kubectl apply -f config/samples/locusttest_v2_production.yaml
```

This sample includes:

- Resource requests and limits
- Pod anti-affinity to spread workers across nodes (with nodeSelector, tolerations, and runtimeClassName shown as commented options)
- Autostart/autoquit for automated testing

## Next Steps

After validating the operator with Kind:

- **Production Deployment**: Follow the [Production Deployment tutorial](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/production-deployment/index.md)
- **Configure Resources**: Set up [resource limits and requests](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/configure-resources/index.md)
- **Set up Monitoring**: Configure [OpenTelemetry](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/observability/configure-opentelemetry/index.md) or [Prometheus](https://abdelrhmanhamouda.github.io/locust-k8s-operator/metrics_and_dashboards/index.md)
- **CI/CD Integration**: Integrate with your [CI/CD pipeline](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md)

## Related Documentation

- [Helm Deployment Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md) — Official Helm installation instructions
- [Local Development Guide](https://abdelrhmanhamouda.github.io/locust-k8s-operator/local-development/index.md) — Development workflow for contributors
- [Integration Testing](https://abdelrhmanhamouda.github.io/locust-k8s-operator/integration-testing/index.md) — Automated testing with envtest
- [First Load Test Tutorial](https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md) — Complete beginner walkthrough
