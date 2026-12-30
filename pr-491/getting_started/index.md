# Quick start

This page installs the operator and runs a first load test, which takes about five minutes. Two Locust workers send requests to a small web server in the cluster, and the test passes if the answers were fast enough.

This needs a Kubernetes cluster of version 1.29 or newer (Kind, Minikube, GKE, EKS, AKS or any other), `kubectl` with access to it, and [Helm 3](<https://helm.sh/docs/intro/install/>).

## 1\. Install the operator

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update

# --wait returns when the operator is ready
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace \
  --wait
```

## 2\. Create a test script

A Locust test is a Python file that describes what one user does. Each user of this one requests the start page every one to two seconds:

```bash
cat > demo_test.py << 'EOF'
from locust import HttpUser, between, task

class DemoUser(HttpUser):
    wait_time = between(1, 2)  # Seconds between two requests

    @task
    def get_homepage(self):
        self.client.get("/", timeout=10)
EOF
```

## 3\. Deploy the test as ConfigMap

The operator mounts the files of this ConfigMap at `/lotest/src` in every Locust pod:

```bash
kubectl create configmap demo-test --from-file=demo_test.py
```

A script can also [consist of several files](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md#split-the-script-into-several-files>).

## 4\. Run the load test

Start a small web server as the target. Only send load to systems whose owner has agreed to it.

```bash
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m
```

Then start the test in the same namespace, because the short name `demo-target` only works there. Any namespace will do, so add `-n <namespace>` to all commands from step 3 on to use another one:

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
    # 10 users, 2 more in each second, for 1 minute
    command: >-
      --locustfile /lotest/src/demo_test.py
      --host http://demo-target
      --users 10 --spawn-rate 2 --run-time 1m
  worker:
    command: "--locustfile /lotest/src/demo_test.py"
    replicas: 2
  thresholds:
    p95: 800ms          # 95% of the answers arrive within 800 ms
    failureRatio: "1%"  # At most 1% of the requests fail
EOF
```

The thresholds need version 2.4.0 or later of the operator.

## 5\. Read the result

Watch the test until its phase is `Succeeded`, then press Ctrl+C:

```bash
kubectl get locusttest demo -w
```

```text
NAME   PHASE       WORKERS   CONNECTED   AGE
demo   Pending     2                     2s
demo   Running     2                     3s
demo   Running     2         2           15s
demo   Succeeded   2         2           2m20s
```

The load stops after one minute. Locust then waits for another minute, so that there is time to look at its web UI, and the test ends. `Succeeded` means that both limits were met. If one was exceeded, the phase is `Failed`.

While the test runs, the web UI of Locust shows live figures and charts. Run this in a second terminal, then open [http://localhost:8089](<http://localhost:8089>):

```bash
kubectl port-forward job/demo-master 8089:8089
```

The number of requests, the share that failed and the response times are in the status of the test:

```bash
kubectl get locusttest demo -o jsonpath='{.status.conditions[?(@.type=="TestCompleted")].message}{"\n"}'
```

## Cleanup

Deleting the test also deletes its Jobs, its pods and its Service:

```bash
kubectl delete locusttest demo
kubectl delete configmap demo-test
kubectl delete service,deployment demo-target
```

To remove the operator as well, see [Uninstall](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/helm_deploy/index.md#uninstalling-the-chart>).

## Where to go next

- [Change the script and run it again](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/troubleshooting/index.md#why-cant-i-update-a-running-test>): a finished test doesn't run again by itself
- [Write a realistic test](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/first-load-test/index.md>): several kinds of requests, with 100 users
- [Set pass/fail thresholds](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/configuration/set-thresholds/index.md>): all limits, and how they are measured
- [Run in CI](<https://abdelrhmanhamouda.github.io/locust-k8s-operator/tutorials/ci-cd-integration/index.md>): let a pipeline fail if a test misses its limits
