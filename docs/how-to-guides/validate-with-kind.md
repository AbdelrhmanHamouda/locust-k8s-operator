---
title: Try it on a laptop with Kind
description: Create a local Kubernetes cluster with Kind, install the Locust operator, either a release or a local build, and run a small load test in it.
---

# Try it on a laptop with Kind

[Kind](https://kind.sigs.k8s.io/) runs a Kubernetes cluster in Docker, which is enough for a first test or for checking a change to the operator. This needs Docker, kubectl, Helm 3 and Kind. On macOS, this installs all of them but Docker:

```bash
brew install kubectl helm@3 kind
export PATH="$(brew --prefix helm@3)/bin:$PATH"
```

## Create the cluster

```bash
kind create cluster --name locust-test
kubectl get nodes
```

## Install the operator

```bash
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace
```

To check a change to the code, [install a local build](#testing-with-local-builds) instead.

The chart starts 2 pods of the operator. Both should become ready, and the CRD should be registered:

```bash
kubectl get pods -n locust-system
kubectl get crd locusttests.locust.io
```

If the pods don't start, look at them:

```bash
kubectl describe pods -n locust-system
kubectl logs -n locust-system -l app.kubernetes.io/name=locust-k8s-operator --previous
```

## Run a test

Start a small web server in the cluster as the target, and create the test script and the test in the same namespace:

```bash
kubectl create deployment demo-target --image=nginx:1.30
kubectl expose deployment demo-target --port=80
kubectl rollout status deployment/demo-target --timeout=2m

kubectl create configmap demo-test --from-literal=demo_test.py='
from locust import HttpUser, between, task
class DemoUser(HttpUser):
    wait_time = between(1, 2)
    @task
    def get_homepage(self):
        self.client.get("/", timeout=10)
'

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

## Check the result

```bash
kubectl get locusttest demo -w
```

The test goes from `Pending` to `Running` and, after a little more than 2 minutes, to `Succeeded`. `CONNECTED` reaches 2, the number of workers:

```text
NAME   PHASE       WORKERS   CONNECTED   AGE
demo   Pending     2                     2s
demo   Running     2         2           15s
demo   Succeeded   2         2           2m20s
```

The results are in the logs of the master:

```bash
kubectl logs job/demo-master
```

To see the web UI, forward its port and open <http://localhost:8089>. It is only available while the master runs: for the run time of 1 minute, and 60 seconds of autoquit after that.

```bash
kubectl port-forward job/demo-master 8089:8089
```

If the test doesn't get this far, see [Troubleshooting](../troubleshooting.md).

## Install a local build { #testing-with-local-builds }

Build the image of the operator, load it into the cluster and install the chart from the working copy:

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

Then [run the test](#run-a-test) as above.

## Clean up

This deletes the cluster and everything in it:

```bash
kind delete cluster --name locust-test
```
