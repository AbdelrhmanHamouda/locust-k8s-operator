#!/usr/bin/env bash
# Installs the chart with each values file in its ci directory: the default values, a Role
# for one namespace, and the webhook with a certificate from cert-manager. Runs tests with
# the last two. "make test-e2e-helm" runs them with the default values.
# Needs Go, and a cluster with cert-manager, without the chart, and with the image on its
# nodes.
# Usage: hack/chart-e2e.sh <image>:<tag>
set -euo pipefail

image=${1:?usage: hack/chart-e2e.sh <image>:<tag>}
cd "$(dirname "${BASH_SOURCE[0]}")/.."
chart=charts/locust-k8s-operator
testdata=test/e2e/testdata

for file in "$chart"/ci/*; do
  grep -q "^install .* ${file##*/}\$" hack/chart-e2e.sh || {
    echo "FAIL: hack/chart-e2e.sh does not install the chart with $file" >&2
    exit 1
  }
done

show_state() {
  [ $? -ne 0 ] || return 0
  set +e
  kubectl get locusttests -A -o yaml
  kubectl get events -A --sort-by=.lastTimestamp
  for namespace in locust-default locust-namespaced locust-webhook; do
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

# install NAMESPACE VALUES_FILE
install() {
  echo "--- $2"
  helm install locust-operator "$chart" --namespace "$1" --create-namespace \
    --values "$chart/ci/$2" --wait --timeout 3m \
    --set image.repository="${image%:*}",image.tag="${image##*:}",image.pullPolicy=Never
}

# uninstall NAMESPACE, in the order that docs/helm_deploy.md gives, because the CRD goes
# with the chart
uninstall() {
  kubectl delete locusttests --all --all-namespaces --timeout=1m
  helm uninstall locust-operator --namespace "$1" --wait --timeout 2m
}

# The charts install while this compiles
go test -c -tags e2e -o bin/e2e.test ./test/e2e &
compile=$!

install locust-default default-values.yaml
uninstall locust-default

install locust-namespaced namespaced-role-values.yaml
kubectl create namespace other
# The test in the other namespace comes first, so the operator has time to see it
for namespace in other locust-namespaced; do
  kubectl -n "$namespace" apply -f "$testdata/configmaps/thresholds.yaml" \
    -f "$testdata/v2/locusttest-thresholds-passed.yaml"
done
kubectl -n locust-namespaced wait locusttest/e2e-thresholds-passed --for=condition=TestCompleted --timeout=4m
phase=$(kubectl -n locust-namespaced get locusttest e2e-thresholds-passed -o jsonpath='{.status.phase}')
[ "$phase" = Succeeded ] || fail "e2e-thresholds-passed is $phase"
status=$(kubectl -n other get locusttest e2e-thresholds-passed -o jsonpath='{.status}')
jobs=$(kubectl -n other get jobs -o name)
[ -z "$status$jobs" ] || fail "the test in another namespace was not ignored: $status $jobs"
uninstall locust-namespaced

install locust-webhook webhook-enabled-values.yaml
wait "$compile"
# The test above had thresholds
(cd test/e2e && E2E_INSTALL=any-install ../../bin/e2e.test -ginkgo.v -ginkgo.skip=Thresholds -ginkgo.timeout=5m)
