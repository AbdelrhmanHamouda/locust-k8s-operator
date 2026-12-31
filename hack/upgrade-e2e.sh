#!/usr/bin/env bash
# Upgrades the operator with Helm from the latest stable release to this checkout, back
# and forward again, while load tests exist. Needs kubectl, helm and jq. The current
# kubectl context has to be an empty cluster whose nodes have the image. Don't give the
# image the name of a released one, or the rollback runs it too.
# Usage: hack/upgrade-e2e.sh <image>:<tag>
set -euo pipefail

image=${1:?usage: hack/upgrade-e2e.sh <image>:<tag>}
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# The Locust version of the quickstart
locust_image=$(awk '$1 == "image:" { print $2 }' config/samples/locust_v2_locusttest_quickstart.yaml)

step() { echo "--- $*"; }

fail() {
  echo "::error::$*"
  exit 1
}

# start NAME [master flags]
start() {
  kubectl apply -f - <<EOF
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: $1
spec:
  image: $locust_image
  testFiles:
    configMapRef: upgrade-e2e
  master:
    command: "--locustfile /lotest/src/locustfile.py --users 1 ${2:-}"
    autoquit: {enabled: true, timeout: 1}
  worker:
    command: "--locustfile /lotest/src/locustfile.py"
    replicas: 1
EOF
}

# wait_for NAME PHASE. The limit leaves time to pull the Locust image.
wait_for() {
  kubectl wait "locusttest/$1" --for=jsonpath='{.status.phase}'="$2" --timeout=4m
}

jobs_of() {
  kubectl get "job/$1-master" "job/$1-worker" --ignore-not-found -o jsonpath='{.items[*].metadata.uid}'
}

# As in docs/helm_deploy.md, with a value of the 1.x chart
upgrade() {
  helm upgrade locust-operator charts/locust-k8s-operator \
    --namespace locust-system \
    --set image.repository="${image%:*}",image.tag="${image##*:}",image.pullPolicy=Never \
    --wait --timeout 3m \
    -f - <<'EOF'
config:
  loadGenerationPods:
    resource:
      memLimit: 512Mi
EOF
}

# check NAME: a new test runs, so the operator has a leader again. The test that was
# already running must not have changed.
check() {
  start "$1" "--run-time 5s"
  wait_for "$1" Succeeded
  wait_for long Running
  local jobs
  jobs=$(jobs_of long)
  [ "$jobs" = "$long_jobs" ] || fail "The running test has other Jobs: '$jobs' instead of '$long_jobs'"
}

# Without --version, Helm takes the latest stable one
step "Install the latest release as in docs/getting_started"
helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator/
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  --create-namespace --wait --timeout 3m
from=$(helm list --namespace locust-system --output json | jq -r '.[0].chart')

step "Start the tests on $from"
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: upgrade-e2e
data:
  locustfile.py: |
    import urllib3
    from locust import HttpUser, constant, task

    urllib3.disable_warnings()


    class ApiServerUser(HttpUser):
        host = "https://kubernetes.default.svc"
        wait_time = constant(1)

        def on_start(self):
            self.client.verify = False

        @task
        def readyz(self):
            self.client.get("/readyz")
EOF
start finished "--run-time 5s"
start long # runs until it is told to quit

wait_for finished Succeeded
# As a TTL would
kubectl delete job finished-master finished-worker
wait_for long Running
kubectl wait job/long-master job/long-worker --for=jsonpath='{.status.ready}'=1 --timeout=2m
long_jobs=$(jobs_of long)

step "Upgrade to this checkout"
upgrade
diff <(kubectl get crd locusttests.locust.io -o json | jq -S .spec.versions) \
  <(kubectl replace --dry-run=server -f config/crd/bases/locust.io_locusttests.yaml -o json | jq -S .spec.versions) ||
  fail "helm upgrade did not update the CRD"
check upgraded

step "docs/migration.md: config.* values of the 1.x chart have an effect"
limits=$(kubectl get pods -l performance-test-name=upgraded \
  -o jsonpath='{.items[*].spec.containers[0].resources.limits.memory}')
[ "$limits" = "512Mi 512Mi" ] || fail "Memory limits of the new test: '$limits' instead of 512Mi for both pods"

step "Roll back to $from"
helm rollback locust-operator 1 --namespace locust-system --wait --timeout 3m
check rolled-back

step "Upgrade again"
upgrade
check upgraded-again

step "End the running test as in docs/troubleshooting.md"
kubectl exec job/long-master -- sh -c 'kill 1'
wait_for long Succeeded

step "The finished test has not run again"
wait_for finished Succeeded
jobs=$(jobs_of finished)
[ -z "$jobs" ] || fail "The finished test has new Jobs"

kubectl get locusttests

step "Delete the tests of $from"
# Releases up to 2.4.0 add this finalizer, and it must not block the deletion. $from can be
# a later one, which doesn't add it.
kubectl patch locusttest long --type=merge -p '{"metadata":{"finalizers":["locust.io/cleanup"]}}'
kubectl delete locusttest finished long --timeout=1m
