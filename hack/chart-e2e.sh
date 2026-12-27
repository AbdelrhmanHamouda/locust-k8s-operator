#!/usr/bin/env bash
# Runs tests with the chart installed in two ways: with a Role for one namespace, and
# with the webhook and a certificate from cert-manager. "make test-e2e-helm" covers the
# default values.
# Needs a cluster with cert-manager, without the chart, and with the operator image on
# its nodes. Arguments go to helm install.
# Usage: hack/chart-e2e.sh [helm install arguments]
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
chart=charts/locust-k8s-operator
testdata=test/e2e/testdata
helm_args=("$@")

show_state() {
  [ $? -ne 0 ] || return 0
  set +e
  kubectl get locusttests -A -o yaml
  kubectl get events -A --sort-by=.lastTimestamp
  for namespace in locust-namespaced locust-webhook; do
    kubectl -n "$namespace" describe pods
    kubectl -n "$namespace" logs -l app.kubernetes.io/instance=locust-operator --prefix --tail=-1
    kubectl -n "$namespace" logs -l managed-by=locust-k8s-operator --all-containers --prefix --tail=100
  done
} >&2
trap show_state EXIT

fail() {
  echo "FAIL: $1" >&2
  return 1
}

# retry COMMAND...: until it succeeds, for about 4 minutes. A worker can connect 2 minutes
# late, see docs/faq.md.
retry() {
  for _ in $(seq 120); do
    if "$@"; then return; fi
    sleep 2
  done
  fail "gave up: $*"
}

# install NAMESPACE VALUES_FILE
install() {
  echo "--- $2"
  helm install locust-operator "$chart" --namespace "$1" --create-namespace \
    --values "$chart/ci/$2" --wait --timeout 3m ${helm_args[@]+"${helm_args[@]}"}
}

# expect_success NAMESPACE NAME
expect_success() {
  kubectl -n "$1" wait "locusttests.v2.locust.io/$2" --for=condition=TestCompleted --timeout=4m
  local phase
  phase=$(kubectl -n "$1" get locusttests.v2.locust.io "$2" -o jsonpath='{.status.phase}')
  [ "$phase" = Succeeded ] || fail "$2 is $phase"
}

install locust-namespaced namespaced-role-values.yaml
kubectl create namespace other
# The test in the other namespace comes first, so the operator has time to see it
for namespace in other locust-namespaced; do
  kubectl -n "$namespace" apply -f "$testdata/configmaps/thresholds.yaml" \
    -f "$testdata/v2/locusttest-thresholds-passed.yaml"
done
expect_success locust-namespaced e2e-thresholds-passed
status=$(kubectl -n other get locusttest e2e-thresholds-passed -o jsonpath='{.status}')
jobs=$(kubectl -n other get jobs -o name)
[ -z "$status$jobs" ] || fail "the test in another namespace was not ignored: $status $jobs"

# In the order that docs/helm_deploy.md gives, because the CRD goes with the chart
kubectl delete locusttests --all --all-namespaces --timeout=1m
helm uninstall locust-operator --namespace locust-namespaced --wait --timeout 2m

install locust-webhook webhook-enabled-values.yaml
# The API server may need a moment to reach the webhook
refuses_invalid_test() {
  local out
  if out=$(kubectl -n locust-webhook create --dry-run=server \
    -f "$testdata/v2/locusttest-invalid-thresholds.yaml" 2>&1); then
    echo "accepted: $out"
    return 1
  fi
  echo "$out"
  [[ "$out" == *"denied the request"*"thresholds need the test script"* ]]
}
retry refuses_invalid_test

kubectl -n locust-webhook apply -f "$testdata/configmaps/thresholds.yaml"
retry kubectl -n locust-webhook apply -f "$testdata/v1/locusttest-finishes.yaml"
command=$(kubectl -n locust-webhook get locusttests.v2.locust.io e2e-v1-finishes -o jsonpath='{.spec.master.command}')
[[ "$command" == "-f /lotest/src/locustfile.py "* ]] || fail "the master command of the v1 test is '$command'"
# A v1 test has an autoquit of 60 seconds. Quit it once it is over, to save time.
load_is_over() {
  [[ "$(kubectl -n locust-webhook logs job/e2e-v1-finishes-master 2>&1)" == *"--run-time limit reached"* ]]
}
retry load_is_over
kubectl -n locust-webhook exec job/e2e-v1-finishes-master -- sh -c 'kill -INT 1'
expect_success locust-webhook e2e-v1-finishes
