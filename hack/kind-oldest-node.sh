#!/usr/bin/env bash
# Prints the Kind node image for the oldest Kubernetes version that the chart allows
# (kubeVersion in Chart.yaml). The release notes of Kind list images for the latest
# versions only, so this takes the last one that was published for the older version.
# Usage: hack/kind-oldest-node.sh
set -euo pipefail

chart="$(dirname "${BASH_SOURCE[0]}")/../charts/locust-k8s-operator/Chart.yaml"
minor="v$(sed -nE 's/^kubeVersion: ">= ([0-9]+\.[0-9]+)\..*/\1/p' "$chart")"
curl -fsSL --retry 5 --retry-all-errors \
  "https://hub.docker.com/v2/repositories/kindest/node/tags?page_size=100&name=$minor." |
  jq -er --arg minor "$minor" '
    [.results[] | select(.name | test("^" + $minor + "\\.[0-9]+$"))]
    | max_by(.name | split(".")[2] | tonumber)
      // error("Docker Hub has no image kindest/node:\($minor).x")
    | "kindest/node:\(.name)@\(.digest)"'
